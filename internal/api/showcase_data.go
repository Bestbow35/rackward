package api

import (
	"cmp"
	"context"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/showcase"
	"github.com/Bestbow35/rackward/internal/sources"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// The showcase shows the real pages (decision 0132). Its frame runs the same
// UI, but reads through GET /api/showcase/data/…: the answer of the route
// itself, read in-process, with every name and address replaced
// (showcase.Names). The browser never gets a real one, so no page can show it.

// showRoutes are the routes the showcase reads, and what rules.go calls them.
// Anything else isn't in the showcase: notes, logs, config backups, the
// recovery plan and floor plans hold what people wrote and how they live.
var showRoutes = map[string]string{
	"GET /api/topology":           "topology",
	"GET /api/devices":            "devices",
	"GET /api/devices/{id}/ports": "devices/{id}/ports",
	"GET /api/events":             "events",
	"GET /api/racks":              "racks",
	"GET /api/bmcs":               "bmcs",
	"GET /api/faceplates":         "faceplates",
	"GET /api/gear":               "gear",
	"GET /api/gear/nb/{slug}":     "gear",
	"GET /api/home":               "home",
	"GET /api/home/backdrop":      "home",
	"GET /api/media":              "media",
	"GET /api/media/library":      "media/library",
	"GET /api/media/folders":      "media/folders",
	"GET /api/services":           "services",
	"GET /api/health":             "health",
	"GET /api/power":              "power",
	"GET /api/backups":            "backups",
	"GET /api/updates":            "updates",
	"GET /api/ipam":               "ipam",
	"GET /api/exposure":           "exposure",
	"GET /api/routes":             "routes",
	"GET /api/routers":            "routers",
	"GET /api/private-nets":       "privatenets",
	"GET /api/dns":                "dns",
	"GET /api/alerts":             "alerts",
	"GET /api/assets":             "assets",
	"GET /api/settings":           "settings",
}

// showFixed answer what every page asks for and a picture doesn't need.
var showFixed = map[string]string{
	"GET /api/session":     `{"authenticated":true,"mode":"none"}`,
	"GET /api/sources":     `{"sources":[],"kinds":[],"categories":[]}`,
	"GET /api/media/apps":  `{"apps":[],"kinds":[]}`,
	"GET /api/suggestions": `{"suggestions":[]}`,
	"GET /api/notes":       `{"notes":[]}`,
}

// labLearnt is how long the names learnt from the store count as current.
const labLearnt = 10 * time.Second

// show keeps the made-up names, the same on every page until a restart.
type show struct {
	mu    sync.Mutex
	names *showcase.Names
	at    time.Time
}

// showNames are the made-up names, with everything the store holds now.
func (s *server) showNames(ctx context.Context) (*showcase.Names, error) {
	s.show.mu.Lock()
	defer s.show.mu.Unlock()
	if s.show.names != nil && time.Since(s.show.at) < labLearnt {
		return s.show.names, nil
	}
	lab, err := s.showLab(ctx)
	if err != nil {
		return nil, err
	}
	if s.show.names == nil {
		s.show.names = showcase.NewNames(uiWords(s.web))
		lab.Words, lab.Labels = s.modelWords(), fieldLabels()
	}
	s.show.names.Learn(lab)
	s.show.at = time.Now()
	return s.show.names, nil
}

var reUIWord = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]{2,}`)

// uiWords are the words in the UI's own code: what it may say on any page.
func uiWords(web fs.FS) map[string]bool {
	out := map[string]bool{}
	if web == nil {
		return out
	}
	files, _ := fs.Glob(web, "assets/*.js")
	for _, f := range files {
		b, err := fs.ReadFile(web, f)
		if err != nil {
			continue
		}
		for _, w := range reUIWord.FindAll(b, -1) {
			out[strings.ToLower(string(w))] = true
		}
	}
	return out
}

// showLab is every identifier the store holds.
func (s *server) showLab(ctx context.Context) (showcase.Lab, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return showcase.Lab{}, err
	}
	ix := newIndex(st)
	topo, err := s.buildTopology(ctx, ix, false)
	if err != nil {
		return showcase.Lab{}, err
	}
	var racks []store.Rack
	var rooms []store.HomeRoom
	var assets []store.Asset
	if sd, ok := s.data.(ShowcaseData); ok {
		if racks, rooms, err = racksAndRooms(ctx, sd); err != nil {
			return showcase.Lab{}, err
		}
		if assets, err = sd.Assets(ctx); err != nil {
			return showcase.Lab{}, err
		}
	}
	lab := labIdentifiers(st, racks, rooms, assets)
	at := map[string]Point{}
	for _, n := range topo.Nodes {
		if n.Position != nil {
			at[n.ID] = *n.Position
		}
	}
	_, ctls := s.bmcIndex(ctx, ix)
	for i := range lab.Devices {
		d := &lab.Devices[i]
		d.BMC = ctls[d.ID] != nil
		if p, ok := at[d.ID]; ok {
			d.X, d.Y, d.Placed = p.X, p.Y, true
		}
		if x := ix.devices[d.ID]; x != nil {
			d.Model = cmp.Or(s.modelName(ctx, x), d.Model)
		}
	}
	if infos, err := s.enabledCollectors(ctx); err == nil {
		for _, x := range infos {
			lab.Sources = append(lab.Sources, [2]string{x.Name, x.Kind})
		}
	}
	if md, ok := s.data.(MediaData); ok {
		if ms, err := md.LoadMedia(ctx); err == nil && ms != nil {
			for _, x := range ms.Requests {
				lab.Titles = append(lab.Titles, [2]string{titleNoun(x.Type), x.Title})
			}
		}
	}
	return lab, nil
}

func titleNoun(kind string) string {
	switch kind {
	case "movie":
		return "Movie"
	case "music", "album", "artist":
		return "Album"
	case "book", "audiobook", "ebook":
		return "Book"
	}
	return "Series"
}

// modelWords are the names of the hardware models Rackward knows.
func (s *server) modelWords() []string {
	var out []string
	if s.fp != nil && s.fp.Catalog != nil {
		out = s.fp.Catalog.Models()
	}
	if s.gear != nil {
		for _, g := range s.gear.Gear {
			out = append(out, g.Model, g.Name)
		}
	}
	return out
}

// productNames say what something is: apps, widgets, kinds of source.
var productNames = sync.OnceValue(func() []string {
	var out []string
	for _, a := range home.Apps {
		out = append(out, a.Slug, a.Name)
	}
	for _, w := range widgets.All() {
		out = append(out, w.Slug, w.Name)
	}
	for _, k := range sources.Kinds() {
		out = append(out, k.Kind, k.Label)
	}
	return append(out, collector.Kinds()...)
})

// fieldLabels are what the built-in widgets call their figures.
var fieldLabels = sync.OnceValue(func() []string {
	var out []string
	for _, w := range widgets.All() {
		for _, f := range w.Fields {
			out = append(out, f.Label)
		}
	}
	return out
})

// appOf is the known app a guest is named after ("nginxproxymanager" → Nginx Proxy Manager).
func appOf(name string) string {
	flat := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, strings.ToLower(s))
	}
	n := flat(name)
	if n == "" {
		return ""
	}
	for _, a := range home.Apps {
		if n == flat(a.Slug) || n == flat(a.Name) || slices.ContainsFunc(a.Names, func(x string) bool { return n == flat(x) }) {
			return a.Name
		}
	}
	return ""
}

// labIdentifiers lists what in the store identifies the lab.
func labIdentifiers(st *diff.State, racks []store.Rack, rooms []store.HomeRoom, assets []store.Asset) showcase.Lab {
	lab := showcase.Lab{Products: slices.Clone(productNames())}
	own := map[string][]string{}
	add := func(noun string, xs ...string) {
		for _, x := range xs {
			if x = strings.TrimSpace(x); x != "" {
				own[noun] = append(own[noun], x)
			}
		}
	}
	ip := func(x string) {
		if _, err := netip.ParseAddr(x); err == nil {
			lab.IPs = append(lab.IPs, x)
		}
	}
	mac := func(x string) {
		if model.MustMAC(x) != "" {
			lab.MACs = append(lab.MACs, x)
		}
	}
	domain := func(x string) {
		if _, err := netip.ParseAddr(x); err != nil && strings.Contains(x, ".") {
			lab.Domains = append(lab.Domains, x)
		}
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		x := showcase.LabDevice{ID: d.ID, Kind: string(d.Kind), Vendor: d.Vendor, Model: d.Model}
		if d.IsGuest() {
			x.Guest = cmp.Or(string(d.GuestKind), "vm")
			x.App = cmp.Or(appOf(d.SourceName()), appOf(d.Name), appOf(d.Hostname))
		}
		for _, s := range append(d.Names(), displayName(d)) {
			if s != "" && !slices.Contains(x.Names, s) {
				x.Names = append(x.Names, s)
			}
		}
		lab.Devices = append(lab.Devices, x)
		ip(d.MgmtIP)
		for _, m := range d.MACs {
			mac(m)
		}
		if model.MustMAC(d.ChassisID) != "" {
			mac(d.ChassisID)
		} else if d.ChassisID != "" {
			lab.Serials = append(lab.Serials, d.ChassisID)
		}
		if d.Serial != "" {
			lab.Serials = append(lab.Serials, d.Serial)
		}
	}
	for _, x := range st.Interfaces {
		mac(x.MAC)
		add("port", x.Label)
	}
	for _, a := range st.Addresses {
		ip(a.IP)
	}
	for _, r := range st.Routes {
		if r.Host != "" {
			domain(r.Host)
		}
		if r.Tunnel() {
			add("Tunnel", r.Name)
		}
		if u, err := model.ParseBackend(r.Backend); err == nil {
			ip(u.Hostname())
			domain(u.Hostname())
		}
	}
	for _, d := range st.DNS {
		for _, r := range d.Records {
			domain(r.Name)
			ip(r.Value)
			if r.Type == "CNAME" {
				domain(r.Value)
			}
		}
	}
	for _, r := range st.Routers {
		for _, n := range r.Networks {
			add("Network", n.Name)
			ip(n.Address)
		}
	}
	for _, p := range st.PrivateNets {
		for _, m := range p.Machines {
			for _, a := range m.Addresses {
				ip(a)
			}
		}
	}
	for _, h := range st.Health {
		switch h.Kind {
		case model.HealthCert:
			domain(h.Name)
		case model.HealthPool:
			add("pool", h.Name)
		case model.HealthStorage:
			add("storage", h.Name)
		}
	}
	for _, rk := range racks {
		add("Rack", rk.Name)
		for _, it := range rk.Items {
			add("Item", it.Label)
		}
	}
	for _, rm := range rooms {
		add("Room", rm.Name)
		add("Group", rm.Group)
		for _, it := range rm.Items {
			add("Item", it.Label)
		}
	}
	for _, a := range assets {
		add("Item", a.Name)
		add("Place", a.Location)
		if a.Serial != "" {
			lab.Serials = append(lab.Serials, a.Serial)
		}
	}
	for _, noun := range []string{"Rack", "Room", "Group", "pool", "storage", "Network", "port", "Item", "Place"} {
		names := own[noun]
		if noun != "Rack" { // racks keep the order they are listed in
			slices.Sort(names)
		}
		lab.Own = append(lab.Own, showcase.OwnNames{Noun: noun, Names: slices.Compact(names)})
	}
	return lab
}

// showOptions are how the frame asked to be drawn: names=kinds, addresses=1, models=0, titles=1.
func showOptions(h string) showcase.Options {
	q, _ := url.ParseQuery(h)
	return showcase.Options{HideNames: q.Get("names") == "kinds", Models: q.Get("models") != "0", Addresses: q.Get("addresses") == "1",
		Titles: q.Get("titles") == "1"}
}

const showHeader = "Rackward-Showcase"

// GET /api/showcase/data/{path...}: another route's answer, safe to show.
func (s *server) showcaseDataRoute(mux *http.ServeMux) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		names, err := s.showNames(r.Context())
		if err != nil {
			s.log.Error("api: showcase", "err", err)
			writeError(w, http.StatusInternalServerError, "could not read the lab")
			return
		}
		p := r.PathValue("path")
		if parts := strings.Split(p, "/"); len(parts) == 3 && parts[0] == "devices" {
			parts[1] = cmp.Or(names.RealID(parts[1]), "unknown") // the frame only knows made-up IDs
			p = strings.Join(parts, "/")
		}
		u := url.URL{Path: "/api/" + p, RawQuery: r.URL.RawQuery}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
		if err != nil {
			writeError(w, http.StatusBadRequest, "not an address")
			return
		}
		req.RemoteAddr = r.RemoteAddr
		_, pattern := mux.Handler(req)
		w.Header().Set("Cache-Control", "no-store")
		if body, ok := showFixed[pattern]; ok {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
			return
		}
		route, ok := showRoutes[pattern]
		if !ok {
			writeError(w, http.StatusNotFound, "not part of the showcase")
			return
		}
		rec := &memWriter{header: http.Header{}, status: http.StatusOK}
		mux.ServeHTTP(rec, req)
		if rec.over || rec.status != http.StatusOK {
			// Never the answer itself: an error can name things too.
			writeError(w, cmp.Or(rec.status, http.StatusBadGateway), "could not be read for the showcase")
			return
		}
		out, err := names.Clean(route, rec.body.Bytes(), showOptions(r.Header.Get(showHeader)))
		if err != nil {
			s.log.Error("api: showcase", "route", route, "err", err)
			writeError(w, http.StatusInternalServerError, "could not be read for the showcase")
			return
		}
		if len(out.Undecided) > 0 {
			s.log.Debug("showcase: fields left out, no rule says how to show them", "fields", strconv.Quote(strings.Join(out.Undecided, ", ")))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(out.Body) //nolint:gosec // G705: JSON, sent as application/json with nosniff
	}
}
