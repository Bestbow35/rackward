package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/showcase"
	"github.com/Bestbow35/rackward/internal/store"
)

// Showcase (M25, decision 0041): scrubbed images of the map, a rack or a
// stats card, and public share links that serve a frozen snapshot of them.

// ShowcaseData is the store's side of the showcase.
type ShowcaseData interface {
	Setting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
	Racks(ctx context.Context) ([]store.Rack, error)
	Assets(ctx context.Context) ([]store.Asset, error)
	AddShare(ctx context.Context, sh store.Share) (int64, error)
	Shares(ctx context.Context) ([]store.Share, error)
	ShareByID(ctx context.Context, id int64) (store.Share, error)
	ShareByToken(ctx context.Context, token string) (store.Share, error)
	SetShareParts(ctx context.Context, id int64, parts []store.SharePart, now time.Time) error
	DeleteShare(ctx context.Context, id int64) error
	ShareViewed(ctx context.Context, id int64, at time.Time) error
}

const sharingKey = "showcase.sharing"

func (s *server) showcaseData(w http.ResponseWriter) (ShowcaseData, bool) {
	m, ok := s.data.(ShowcaseData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't make showcase images")
	}
	return m, ok
}

// ShowSpec is what to draw and how: one image for a download, any number for
// a share link.
type ShowSpec struct {
	Items     []string `json:"items"` // map | card | rack:<id>
	Scrub     *bool    `json:"scrub,omitempty"`
	HideNames bool     `json:"hide_names,omitempty"`
	Models    *bool    `json:"models,omitempty"`
	Addresses bool     `json:"addresses,omitempty"`
	Dark      bool     `json:"dark,omitempty"`
	Title     string   `json:"title,omitempty"`
}

func (sp ShowSpec) options() showcase.Options {
	return showcase.Options{Scrub: sp.Scrub == nil || *sp.Scrub, HideNames: sp.HideNames, Models: sp.Models == nil || *sp.Models,
		Addresses: sp.Addresses, Dark: sp.Dark, Title: sp.Title}
}

func (sp ShowSpec) check() error {
	if len(sp.Items) == 0 {
		return errors.New("choose at least one image")
	}
	if len(sp.Items) > 12 {
		return errors.New("at most 12 images")
	}
	if utf8.RuneCountInString(sp.Title) > 80 {
		return errors.New("title: at most 80 characters")
	}
	for _, it := range sp.Items {
		if it == "map" || it == "card" {
			continue
		}
		if id, ok := strings.CutPrefix(it, "rack:"); ok {
			if n, err := strconv.ParseInt(id, 10, 64); err == nil && n > 0 {
				continue
			}
		}
		return fmt.Errorf("unknown image %q (map, card or rack:<id>)", it)
	}
	return nil
}

// showLab is everything an image may draw, read once per request.
type showLab struct {
	all     []showcase.Device // every device an image may name
	m       showcase.Map
	racks   []store.Rack
	stats   showcase.Stats
	secrets showcase.Secrets
}

func (s *server) loadShowLab(ctx context.Context, sd ShowcaseData) (*showLab, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	ix := newIndex(st)
	topo, err := s.buildTopology(ctx, ix, false)
	if err != nil {
		return nil, err
	}
	racks, err := sd.Racks(ctx)
	if err != nil {
		return nil, err
	}
	assets, err := sd.Assets(ctx)
	if err != nil {
		return nil, err
	}
	lab := &showLab{racks: racks}
	onMap := map[string]bool{}
	for _, n := range topo.Nodes {
		d := showcase.Device{ID: n.ID, Name: n.Name, Kind: string(n.Kind), Vendor: n.Vendor, Model: cmp.Or(n.ModelName, n.Model),
			IP: n.MgmtIP, Status: string(n.Status)}
		if n.Guests != nil {
			d.Guests, d.Running = n.Guests.Total, n.Guests.Running
		}
		if n.Position != nil {
			d.X, d.Y, d.Placed = n.Position.X, n.Position.Y, true
		}
		onMap[n.ID] = true
		lab.m.Devices = append(lab.m.Devices, d)
	}
	lab.all = append(lab.all, lab.m.Devices...)
	for _, rk := range racks {
		for _, it := range rk.Items {
			if d := ix.devices[it.DeviceID]; d != nil && !onMap[d.ID] {
				onMap[d.ID] = true
				dto := deviceDTO(d)
				lab.all = append(lab.all, showcase.Device{ID: d.ID, Name: dto.Name, Kind: string(d.Kind), Vendor: d.Vendor,
					Model: cmp.Or(s.modelName(ctx, d), d.Model), IP: d.MgmtIP, Status: string(dto.Status)})
			}
		}
	}
	for _, l := range topo.Links {
		lab.m.Links = append(lab.m.Links, showcase.Link{A: l.A.DeviceID, B: l.B.DeviceID, SpeedMbps: l.SpeedMbps,
			Source: string(l.Source), Down: l.Status == "down"})
	}
	lab.stats = s.showStats(ctx, st, lab.m)
	lab.secrets = labSecrets(st, racks, assets)
	return lab, nil
}

// showStats are the stats card's numbers.
func (s *server) showStats(ctx context.Context, st *diff.State, m showcase.Map) showcase.Stats {
	var out showcase.Stats
	for i := range st.Devices {
		d := &st.Devices[i]
		switch {
		case !d.Present:
		case d.IsGuest():
			out.Guests++
		case d.Kind != model.KindClient:
			out.Devices++
		}
	}
	out.Links, out.FastLinks = showcase.Cables(m)
	if sd, ok := s.data.(ServiceData); ok {
		if svcs, err := sd.Services(ctx); err == nil {
			now := time.Now()
			rolls, rerr := sd.Rollups(ctx, now.Add(-30*24*time.Hour))
			ok, fail := 0, 0
			for _, v := range svcs {
				if !v.Check.Enabled {
					continue
				}
				out.Services++
				if rerr == nil {
					for _, r := range rolls[v.Check.ID] {
						ok, fail = ok+r.OK, fail+r.Fail
					}
				}
			}
			if ok+fail > 0 {
				p := 100 * float64(ok) / float64(ok+fail)
				out.Uptime = &p
			}
		}
	}
	if pd, ok := s.data.(PowerData); ok {
		if rep, err := s.buildPower(ctx, pd, time.Now()); err == nil && rep.Lab.Meters > 0 {
			w := rep.Lab.Watts
			out.Watts = &w
		}
	}
	return out
}

// labSecrets are every identifier the store holds (decision 0041).
func labSecrets(st *diff.State, racks []store.Rack, assets []store.Asset) showcase.Secrets {
	var sec showcase.Secrets
	word := func(xs ...string) {
		for _, x := range xs {
			if strings.TrimSpace(x) != "" {
				sec.Words = append(sec.Words, x)
			}
		}
	}
	ip := func(x string) {
		if _, err := netip.ParseAddr(x); err == nil {
			sec.IPs = append(sec.IPs, x)
		}
	}
	mac := func(x string) {
		if model.MustMAC(x) != "" {
			sec.MACs = append(sec.MACs, x)
		}
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		word(d.Name, d.Hostname, displayName(d))
		ip(d.MgmtIP)
		for _, m := range d.MACs {
			mac(m)
		}
		if model.MustMAC(d.ChassisID) != "" {
			mac(d.ChassisID)
		} else if d.ChassisID != "" {
			sec.Serials = append(sec.Serials, d.ChassisID)
		}
		if d.Serial != "" {
			sec.Serials = append(sec.Serials, d.Serial)
		}
	}
	for _, x := range st.Interfaces {
		mac(x.MAC)
	}
	for _, a := range st.Addresses {
		ip(a.IP)
	}
	for _, r := range st.Routes {
		sec.Domains = append(sec.Domains, r.Host)
		if u, err := url.Parse(r.Backend); err == nil {
			ip(u.Hostname())
			if strings.Contains(u.Hostname(), ".") {
				sec.Domains = append(sec.Domains, u.Hostname())
			}
		}
	}
	for _, d := range st.DNS {
		for _, r := range d.Records {
			sec.Domains = append(sec.Domains, r.Name)
			ip(r.Value)
			if r.Type == "CNAME" {
				sec.Domains = append(sec.Domains, r.Value)
			}
		}
	}
	for _, h := range st.Health {
		if h.Kind == model.HealthCert {
			sec.Domains = append(sec.Domains, h.Name)
		}
	}
	for _, rk := range racks {
		word(rk.Name)
		for _, it := range rk.Items {
			word(it.Label)
		}
	}
	for _, a := range assets {
		word(a.Name, a.Location)
		if a.Serial != "" {
			sec.Serials = append(sec.Serials, a.Serial)
		}
	}
	return sec
}

// draw renders a spec. Scrubbed images are searched by the guard; leaks
// lists what it found (nothing is returned then).
func (lab *showLab) draw(sp ShowSpec) (parts []store.SharePart, leaks []string, err error) {
	o := sp.options()
	sc := showcase.NewScrubber(o.Scrub, o.HideNames, lab.all)
	for _, it := range sp.Items {
		var p store.SharePart
		switch it {
		case "map":
			p = store.SharePart{Name: "map", Title: "Network map", SVG: string(showcase.MapSVG(lab.m, sc, o))}
		case "card":
			p = store.SharePart{Name: "card", Title: "Stats", SVG: string(showcase.CardSVG(lab.stats, o))}
		default:
			id, _ := strconv.ParseInt(strings.TrimPrefix(it, "rack:"), 10, 64)
			found := false
			for i, rk := range lab.racks {
				if rk.ID != id {
					continue
				}
				r := showcase.Rack{Index: i + 1, Name: rk.Name, Units: rk.Units, Width: rk.Width}
				on := map[int64]int{} // shelf → how many things stand on it
				for _, x := range rk.Items {
					if x.ShelfID != 0 {
						on[x.ShelfID]++
					}
				}
				for _, x := range rk.Items {
					r.Items = append(r.Items, showcase.RackItem{Kind: x.Kind, Label: x.Label, Model: x.Model, DeviceID: x.DeviceID,
						Position: x.Position, Height: x.Height, Slot: x.Slot, Slots: on[x.ShelfID], Rear: x.Side == "rear"})
				}
				p = store.SharePart{Name: "rack:" + strconv.Itoa(i+1), Title: sc.RackName(&r), SVG: string(showcase.RackSVG(r, sc, o))}
				found = true
			}
			if !found {
				return nil, nil, errNoRack
			}
		}
		parts = append(parts, p)
	}
	if o.Scrub {
		g := lab.guard(sc)
		for _, p := range parts {
			leaks = append(leaks, g.Check([]byte(p.Title+"\n"+p.SVG))...)
		}
		leaks = append(leaks, g.Check([]byte(o.Title))...)
		if len(leaks) > 0 {
			return nil, dedupe(leaks), nil
		}
	}
	return parts, nil, nil
}

func (lab *showLab) guard(sc *showcase.Scrubber) *showcase.Guard {
	return showcase.NewGuard(lab.secrets, showcase.Allowed(lab.all), sc.FakeIPs())
}

var errNoRack = errors.New("no such rack")

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func leakError(w http.ResponseWriter, leaks []string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
		"error": "The image would still show something that identifies your lab: " + strings.Join(leaks, ", ") +
			". Change the title, hide names or addresses, or turn models off.",
		"leaks": leaks,
	})
}

// --- GET /api/showcase ---

// ShareDTO is a share link in the list.
type ShareDTO struct {
	store.Share
	Path    string   `json:"path"`
	Items   []string `json:"items"`
	Expired bool     `json:"expired"`
}

// ShowcaseReport is GET /api/showcase.
type ShowcaseReport struct {
	Sharing bool            `json:"sharing"`
	Racks   []ShowRack      `json:"racks"`
	Stats   showcase.Stats  `json:"stats"`
	Summary string          `json:"summary"`
	Shares  []ShareDTO      `json:"shares"`
	BaseURL string          `json:"base_url,omitempty"`
	Devices int             `json:"map_devices"`
	Default ShowSpecDefault `json:"defaults"`
}

// ShowRack is a rack that can be drawn.
type ShowRack struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Units int    `json:"units"`
}

// ShowSpecDefault are the options a fresh page starts with.
type ShowSpecDefault struct {
	Scrub  bool   `json:"scrub"`
	Models bool   `json:"models"`
	Title  string `json:"title"`
}

func (s *server) showcasePage(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	lab, err := s.loadShowLab(ctx, sd)
	if err != nil {
		s.log.Error("api: showcase", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the lab")
		return
	}
	sharing, err := s.sharingOn(ctx, sd)
	if err != nil {
		s.log.Error("api: showcase", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the settings")
		return
	}
	shares, err := sd.Shares(ctx)
	if err != nil {
		s.log.Error("api: showcase", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the share links")
		return
	}
	out := ShowcaseReport{Sharing: sharing, Racks: []ShowRack{}, Stats: lab.stats, Summary: showcase.Summary(lab.stats),
		Shares: []ShareDTO{}, BaseURL: s.baseURL, Devices: len(lab.m.Devices),
		Default: ShowSpecDefault{Scrub: true, Models: true, Title: showcase.DefaultTitle}}
	for _, rk := range lab.racks {
		out.Racks = append(out.Racks, ShowRack{ID: rk.ID, Name: rk.Name, Units: rk.Units})
	}
	now := time.Now()
	for _, sh := range shares {
		var sp ShowSpec
		_ = json.Unmarshal([]byte(sh.Spec), &sp)
		out.Shares = append(out.Shares, ShareDTO{Share: sh, Path: "/share/" + sh.Token, Items: nonNil(sp.Items),
			Expired: sh.Expires != nil && !now.Before(*sh.Expires)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) sharingOn(ctx context.Context, sd ShowcaseData) (bool, error) {
	v, _, err := sd.Setting(ctx, sharingKey)
	return v == "on", err
}

// --- GET /api/showcase/image ---

func specFromQuery(q url.Values) ShowSpec {
	flag := func(k string, def bool) bool {
		switch q.Get(k) {
		case "1", "true", "on":
			return true
		case "0", "false", "off":
			return false
		}
		return def
	}
	scrub, models := flag("scrub", true), flag("models", true)
	return ShowSpec{Items: []string{q.Get("what")}, Scrub: &scrub, HideNames: q.Get("names") == "hidden", Models: &models,
		Addresses: flag("addresses", false), Dark: q.Get("theme") == "dark", Title: q.Get("title")}
}

// GET /api/showcase/image?what=map|card|rack:<id>&scrub=&names=hidden&models=&addresses=&theme=dark&title=[&download=1]
func (s *server) showcaseImage(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	sp := specFromQuery(r.URL.Query())
	if err := sp.check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	lab, err := s.loadShowLab(ctx, sd)
	if err != nil {
		s.log.Error("api: showcase image", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the lab")
		return
	}
	parts, leaks, err := lab.draw(sp)
	if errors.Is(err, errNoRack) {
		writeError(w, http.StatusNotFound, "no such rack")
		return
	}
	if len(leaks) > 0 {
		leakError(w, leaks)
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="rackward-%s-%s.svg"`,
			strings.ReplaceAll(parts[0].Name, ":", "-"), time.Now().Format(time.DateOnly)))
	}
	serveSVG(w, parts[0].SVG)
}

func serveSVG(w http.ResponseWriter, svg string) {
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg)) //nolint:gosec // G705: our own drawing, every text escaped; image/svg+xml with a sandbox CSP
}

// --- settings and share links ---

// PUT /api/showcase/settings {sharing}
func (s *server) putShowcaseSettings(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	var b struct {
		Sharing *bool `json:"sharing"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	if b.Sharing == nil {
		writeError(w, http.StatusBadRequest, "sharing: true or false")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	v := "off"
	if *b.Sharing {
		v = "on"
	}
	if err := sd.SetSetting(ctx, sharingKey, v); err != nil {
		s.log.Error("api: showcase settings", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type shareBody struct {
	ShowSpec
	ExpiresDays int `json:"expires_days"` // 0 = never; 1, 7 or 30
}

// POST /api/shares {items, title, hide_names, models, addresses, dark, expires_days}
func (s *server) addShare(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	var b shareBody
	if !decodeStrict(w, r, &b) {
		return
	}
	if b.Scrub != nil && !*b.Scrub {
		writeError(w, http.StatusBadRequest, "a share link is always scrubbed")
		return
	}
	b.Scrub = nil
	b.Title = strings.TrimSpace(b.Title)
	if err := b.check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch b.ExpiresDays {
	case 0, 1, 7, 30:
	default:
		writeError(w, http.StatusBadRequest, "expires_days: 0 (never), 1, 7 or 30")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if on, err := s.sharingOn(ctx, sd); err != nil || !on {
		writeError(w, http.StatusConflict, "Public links are off. Turn them on first.")
		return
	}
	parts, ok := s.drawShare(ctx, w, sd, b.ShowSpec)
	if !ok {
		return
	}
	spec, _ := json.Marshal(b.ShowSpec)
	now := time.Now()
	sh := store.Share{Token: newShareToken(), Title: cmp.Or(b.Title, showcase.DefaultTitle), Spec: string(spec),
		Parts: parts, Created: now, CreatedBy: requestUser(r)}
	if b.ExpiresDays > 0 {
		e := now.AddDate(0, 0, b.ExpiresDays)
		sh.Expires = &e
	}
	id, err := sd.AddShare(ctx, sh)
	if err != nil {
		s.log.Error("api: add share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the share link")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "token": sh.Token, "path": "/share/" + sh.Token})
}

// drawShare draws a share's images, scrubbed, and refuses on a leak (the
// title included: the page shows it).
func (s *server) drawShare(ctx context.Context, w http.ResponseWriter, sd ShowcaseData, sp ShowSpec) ([]store.SharePart, bool) {
	sp.Scrub = nil
	lab, err := s.loadShowLab(ctx, sd)
	if err != nil {
		s.log.Error("api: share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the lab")
		return nil, false
	}
	parts, leaks, err := lab.draw(sp)
	if errors.Is(err, errNoRack) {
		writeError(w, http.StatusNotFound, "no such rack")
		return nil, false
	}
	if len(leaks) > 0 {
		leakError(w, leaks)
		return nil, false
	}
	return parts, true
}

func newShareToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// POST /api/shares/{id}/refresh: redraw the same choice under the same link.
func (s *server) refreshShare(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	sh, err := sd.ShareByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such share link")
		return
	}
	if err != nil {
		s.log.Error("api: share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the share link")
		return
	}
	var sp ShowSpec
	if err := json.Unmarshal([]byte(sh.Spec), &sp); err != nil {
		writeError(w, http.StatusConflict, "this link's choice can't be read; make a new one")
		return
	}
	parts, ok := s.drawShare(ctx, w, sd, sp)
	if !ok {
		return
	}
	if err := sd.SetShareParts(ctx, id, parts, time.Now()); err != nil {
		s.log.Error("api: refresh share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the share link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/shares/{id}: revoke.
func (s *server) deleteShare(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := sd.DeleteShare(ctx, id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such share link")
		return
	} else if err != nil {
		s.log.Error("api: revoke share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not revoke the share link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- the public page: GET /share/{token}[/{n}.svg], no login ---

// publicShare finds a live share; anything else is the same plain 404, so the
// page tells a visitor nothing about links that were or weren't.
func (s *server) publicShare(w http.ResponseWriter, r *http.Request) (ShowcaseData, store.Share, bool) {
	notFound := func() {
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "This link doesn't exist or has been turned off.", http.StatusNotFound)
	}
	sd, ok := s.data.(ShowcaseData)
	token := r.PathValue("token")
	if !ok || len(token) < 32 || len(token) > 64 {
		notFound()
		return nil, store.Share{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if on, err := s.sharingOn(ctx, sd); err != nil || !on {
		notFound()
		return nil, store.Share{}, false
	}
	sh, err := sd.ShareByToken(ctx, token)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.log.Error("api: share page", "err", err)
		}
		notFound()
		return nil, store.Share{}, false
	}
	if sh.Expires != nil && !time.Now().Before(*sh.Expires) {
		notFound()
		return nil, store.Share{}, false
	}
	return sd, sh, true
}

func (s *server) sharePage(w http.ResponseWriter, r *http.Request) {
	sd, sh, ok := s.publicShare(w, r)
	if !ok {
		return
	}
	parts := make([]showcase.Part, 0, len(sh.Parts))
	for _, p := range sh.Parts {
		parts = append(parts, showcase.Part{Name: p.Name, Title: p.Title, SVG: p.SVG})
	}
	page := showcase.Page(sh.Title, parts, sh.Updated, "/share/"+sh.Token)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", showcase.PageCSP())
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	_, _ = w.Write(page)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	if err := sd.ShareViewed(ctx, sh.ID, time.Now()); err != nil {
		s.log.Warn("api: share view", "err", err)
	}
}

func (s *server) shareFile(w http.ResponseWriter, r *http.Request) {
	_, sh, ok := s.publicShare(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(strings.TrimSuffix(r.PathValue("file"), ".svg"))
	if err != nil || !strings.HasSuffix(r.PathValue("file"), ".svg") || n < 1 || n > len(sh.Parts) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		http.NotFound(w, r)
		return
	}
	p := sh.Parts[n-1]
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="rackward-%s.svg"`, strings.ReplaceAll(p.Name, ":", "-")))
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	serveSVG(w, p.SVG)
}
