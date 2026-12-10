package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/icons"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// HomeData is the slice of the store the start page uses (M10, decision 0024).
type HomeData interface {
	Services(ctx context.Context) ([]store.Service, error)
	Rollups(ctx context.Context, since time.Time) (map[int64][]store.Rollup, error)
	WebIdents(ctx context.Context) (map[string]store.WebIdent, error)
	WebIcon(ctx context.Context, key string) ([]byte, string, error)
	HomeTiles(ctx context.Context) ([]store.HomeTile, error)
	SetHomeTile(ctx context.Context, t store.HomeTile) error
	AddHomeLink(ctx context.Context, t store.HomeTile) (string, error)
	DeleteHomeTile(ctx context.Context, key string) error
	SetHomeOrder(ctx context.Context, keys []string) error
	UISetting(ctx context.Context, key string) (string, error)
	SetUISetting(ctx context.Context, key, value string) error
	// M32: groups and uploaded icons.
	HomeGroups(ctx context.Context) ([]store.HomeGroup, error)
	SetHomeGroup(ctx context.Context, g store.HomeGroup) error
	SetHomeGroupOrder(ctx context.Context, names []string) error
	DeleteHomeGroup(ctx context.Context, name string) error
	SetHomeIcon(ctx context.Context, ic store.HomeIcon) error
	HomeIconData(ctx context.Context, tileKey, variant string) (store.HomeIcon, error)
	HomeIconHashes(ctx context.Context) (map[string]map[string]string, error)
	DeleteHomeIcon(ctx context.Context, tileKey, variant string) error
}

// HomeSetup is the start page's link to the rest of the server.
type HomeSetup struct {
	// Sources lists the sources whose web UI is a tile; nil = none.
	Sources func(ctx context.Context) ([]home.SourceRef, error)
	// Refresh asks the home loop to read every page again; nil = 503.
	Refresh func()
	// Identify: pages are read (services.identify).
	Identify bool
}

// HomeSummary counts tiles shown by status.
type HomeSummary struct {
	Up      int `json:"up"`
	Down    int `json:"down"`
	Unknown int `json:"unknown"`
	Hidden  int `json:"hidden"`
}

// HomeDTO is GET /api/home.
type HomeDTO struct {
	Tiles       []HomeTileDTO `json:"tiles"`
	Categories  []string      `json:"categories"`
	Groups      []HomeGroup   `json:"groups"`
	DefaultPage string        `json:"default_page"`
	Identify    bool          `json:"identify"`
	Summary     HomeSummary   `json:"summary"`
	// Widgets: the widget catalog is there (the edit mode offers them).
	Widgets bool `json:"widgets"`
	// OwnIconFirst: a card shows the app's own icon before the bundled one.
	OwnIconFirst bool `json:"own_icon_first"`
	// M36: the page's layout and appearance, its background image's address
	// ("" = none), the info strip and the bookmarks.
	Look       home.Look         `json:"look"`
	Background string            `json:"background,omitempty"`
	Info       []HomeInfoDTO     `json:"info"`
	Bookmarks  []HomeBookmarkDTO `json:"bookmarks"`
}

// HomeTileDTO is a card: the tile, its description and icons, its guest's
// status line and its widgets' values (never their settings; M32).
type HomeTileDTO struct {
	home.Tile
	Description string `json:"description,omitempty"`
	IconChoice  string `json:"icon_choice,omitempty"` // a bundled icon picked by hand ("" = automatic)
	Span        int    `json:"span,omitempty"`        // grid columns the card takes, 0 = one (decision 0073)
	Color       string `json:"color,omitempty"`       // the card's own colour, #rrggbb ("" = the page's; decision 0074)
	ColorStyle  string `json:"color_style,omitempty"` // "" a tint, gradient or solid
	// Icon is the card's icon URL for light backgrounds, IconDark for dark
	// ones (the same when there's one); "" = a letter.
	Icon     string             `json:"icon,omitempty"`
	IconDark string             `json:"icon_dark,omitempty"`
	Uploaded []string           `json:"uploaded,omitempty"` // uploaded variants: main, other
	Guest    *GuestLine         `json:"guest,omitempty"`
	Widgets  []widgets.Rendered `json:"widgets"`
	// Suggest: what the container's homepage.* labels say (M36), applied
	// only when asked.
	Suggest *homeimport.Suggestion `json:"suggest,omitempty"`
}

// GuestLine is a card's guest or container status line.
type GuestLine struct {
	Kind   string `json:"kind"` // vm | lxc | container
	Status string `json:"status"`
	Host   string `json:"host,omitempty"`
}

// HomeGroup is a section on Home: its order, columns and whether it's folded;
// M36: its style, icon, tab and whether its heading shows.
type HomeGroup struct {
	Name       string `json:"name"`
	Position   int    `json:"position"`
	Columns    int    `json:"columns"`
	Collapsed  bool   `json:"collapsed"`
	Own        bool   `json:"own"`
	Style      string `json:"style"`
	Icon       string `json:"icon"`
	Tab        string `json:"tab"`
	HideHeader bool   `json:"hide_header"`
}

func (s *server) homeData(w http.ResponseWriter) (HomeData, bool) {
	h, ok := s.data.(HomeData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store has no start page")
	}
	return h, ok
}

// GET /api/home
func (s *server) home(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	in, st, err := s.homeInput(ctx, hd)
	if err != nil {
		s.log.Error("api: start page", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the start page")
		return
	}
	def, err := hd.UISetting(ctx, settingDefaultPage)
	if err != nil {
		s.log.Error("api: start page", "err", err)
	}
	if def == "" {
		def = "map"
	}
	out := HomeDTO{Categories: home.Categories, DefaultPage: def, Identify: s.homeSet.Identify, Widgets: s.widgets.Manager != nil,
		Look: home.DefaultLook(), Info: []HomeInfoDTO{}, Bookmarks: []HomeBookmarkDTO{}}
	own, _ := hd.UISetting(ctx, settingOwnIconFirst)
	out.OwnIconFirst = own == "1"
	if out.Tiles, err = s.homeCards(ctx, hd, home.Build(in), st, out.OwnIconFirst); err != nil {
		s.log.Error("api: start page", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the start page")
		return
	}
	if err := s.homeLayout(ctx, hd, &out, s.renderedWidgets(ctx)); err != nil {
		s.log.Error("api: start page layout", "err", err)
	}
	labelSuggestions(out.Tiles, st, homeimport.Existing{})
	groups, err := hd.HomeGroups(ctx)
	if err != nil {
		s.log.Error("api: start page groups", "err", err)
	}
	out.Groups = []HomeGroup{}
	for _, g := range groups {
		out.Groups = append(out.Groups, HomeGroup(g))
	}
	if s.widgets.Loop != nil {
		s.widgets.Loop.Watching()
	}
	for _, t := range out.Tiles {
		switch {
		case t.Hidden:
			out.Summary.Hidden++
		case t.Status == "up":
			out.Summary.Up++
		case t.Status == "down":
			out.Summary.Down++
		case t.Kind != "link":
			out.Summary.Unknown++
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) homeInput(ctx context.Context, hd HomeData) (in home.Input, st *diff.State, err error) {
	svcs, err := hd.Services(ctx)
	if err != nil {
		return in, nil, err
	}
	st, err = s.data.LoadState(ctx)
	if err != nil {
		return in, nil, err
	}
	guest := map[string]bool{}
	for _, d := range st.Devices {
		guest[d.ID] = d.IsGuest()
	}
	now := time.Now().UTC()
	rolls, err := hd.Rollups(ctx, now.Truncate(time.Hour).Add(-23*time.Hour))
	if err != nil {
		return in, st, err
	}
	// The best proxied name of each service (M11): enabled, HTTPS first, no path.
	domains := map[int64]string{}
	rank := map[int64]int{}
	routes := buildRoutes(st, svcs, now)
	var names []string
	for _, rt := range routes {
		names = append(names, rt.Host)
	}
	resolves := s.resolver.check(ctx, names)
	for _, rt := range routes {
		// Only a name that resolves: a tile must open (decision 0025).
		if rt.ServiceID == 0 || !rt.Enabled || strings.HasPrefix(rt.Host, "*.") || !resolves[rt.Host] {
			continue
		}
		r := 0
		if rt.TLS {
			r += 2
		}
		if rt.Path == "" {
			r++
		}
		if cur, ok := rank[rt.ServiceID]; !ok || r > cur {
			domains[rt.ServiceID], rank[rt.ServiceID] = rt.URL, r
		}
	}
	for _, v := range svcs {
		if v.Check.Kind != "http" {
			continue
		}
		hs := home.Service{ID: v.ID, DeviceID: v.DeviceID, DeviceName: v.DeviceName, IsGuest: guest[v.DeviceID],
			Port: v.Port, Target: v.Check.Target, Insecure: v.Check.Insecure, Status: v.Check.Status,
			LatencyMS: v.Check.LastLatencyMS, Domain: domains[v.ID]}
		if !v.Check.Enabled {
			hs.Status = "paused"
		}
		if v.Source == store.ServiceManual {
			hs.Name = v.Name
		}
		okN, failN := 0, 0
		for _, ru := range rolls[v.Check.ID] {
			okN, failN = okN+ru.OK, failN+ru.Fail
		}
		hs.Uptime24h = pct(okN, failN)
		in.Services = append(in.Services, hs)
	}
	if s.homeSet.Sources != nil {
		refs, err := s.homeSet.Sources(ctx)
		if err != nil {
			s.log.Warn("api: start page sources", "err", err)
		}
		runs, err := s.data.LastRuns(ctx)
		if err != nil {
			return in, st, err
		}
		last := map[string]bool{}
		seen := map[string]bool{}
		for _, ru := range runs {
			last[ru.Collector], seen[ru.Collector] = ru.OK, true
		}
		for _, ref := range refs {
			if _, ok := home.SourceApps[ref.Kind]; !ok {
				continue
			}
			status := "unknown"
			if seen[ref.Name] {
				status = map[bool]string{true: "up", false: "down"}[last[ref.Name]]
			}
			in.Sources = append(in.Sources, home.Source{Name: ref.Name, Kind: ref.Kind, URL: ref.URL,
				Insecure: ref.Insecure, Status: status})
		}
	}
	idents, err := hd.WebIdents(ctx)
	if err != nil {
		return in, st, err
	}
	in.Reads = map[string]home.Read{}
	for k, v := range idents {
		in.Reads[k] = home.Read{OK: v.OK, App: v.App, Title: v.Title, IconHash: v.IconHash}
	}
	tiles, err := hd.HomeTiles(ctx)
	if err != nil {
		return in, st, err
	}
	for _, t := range tiles {
		in.Choices = append(in.Choices, home.Choice{Key: t.Key, Name: t.Name, Category: t.Category, URL: t.URL,
			Hidden: t.Hidden, Pinned: t.Pinned, Position: t.Position, Manual: t.Manual})
	}
	return in, st, nil
}

// GET /api/home/icon/{key}: an app's own icon, sandboxed (an SVG can't run
// scripts in Rackward's origin).
func (s *server) homeIcon(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	data, typ, err := hd.WebIcon(ctx, r.PathValue("key"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no icon")
		return
	}
	if err != nil {
		s.log.Error("api: icon", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the icon")
		return
	}
	if home.ImageType(data) != typ {
		writeError(w, http.StatusNotFound, "no icon")
		return
	}
	h := w.Header()
	h.Set("Content-Type", typ)
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

type tileBody struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	URL      string `json:"url"`
	Hidden   *bool  `json:"hidden"`
	Pinned   bool   `json:"pinned"`
	// M32: nil = keep the stored one.
	Description *string `json:"description"`
	Icon        *string `json:"icon"`
	// Span: how many grid columns the card takes (decision 0073); nil = keep.
	Span *int `json:"span"`
	// Color and ColorStyle: the card's own colour (decision 0074); nil = keep.
	Color      *string `json:"color"`
	ColorStyle *string `json:"color_style"`
}

// apply puts what the body sets on t.
func (b tileBody) apply(t *store.HomeTile) {
	if b.Span != nil {
		t.Span = *b.Span
	}
	if b.Description != nil {
		t.Description = *b.Description
	}
	if b.Color != nil {
		t.Color = *b.Color
	}
	if b.ColorStyle != nil {
		t.ColorStyle = *b.ColorStyle
	}
}

// PUT /api/home/tiles/{key} {name, category, hidden, pinned, url (links)}
func (s *server) putHomeTile(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	var b tileBody
	if !decodeStrict(w, r, &b) {
		return
	}
	key := r.PathValue("key")
	t := store.HomeTile{Key: key, Name: b.Name, Category: b.Category, URL: b.URL, Hidden: b.Hidden, Pinned: b.Pinned,
		Manual: strings.HasPrefix(key, "link:")}
	if !t.Manual && !strings.HasPrefix(key, "service:") && !strings.HasPrefix(key, "source:") {
		writeError(w, http.StatusBadRequest, "not a tile")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if b.Description == nil || b.Icon == nil || b.Span == nil || b.Color == nil || b.ColorStyle == nil {
		cur, err := hd.HomeTiles(ctx)
		if err != nil {
			s.manualError(w, "save the tile", err)
			return
		}
		for _, c := range cur {
			if c.Key == key {
				t.Description, t.Icon, t.Span, t.Color, t.ColorStyle = c.Description, c.Icon, c.Span, c.Color, c.ColorStyle
			}
		}
	}
	b.apply(&t)
	if b.Icon != nil {
		if *b.Icon != "" {
			if _, ok := icons.ForApp(*b.Icon); !ok {
				writeError(w, http.StatusBadRequest, "icon: not a bundled icon")
				return
			}
		}
		t.Icon = *b.Icon
	}
	if err := hd.SetHomeTile(ctx, t); err != nil {
		s.manualError(w, "save the tile", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/tiles/{key}: removes a link, or resets a tile.
func (s *server) deleteHomeTile(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	key := r.PathValue("key")
	ctx, cancel := manualCtx(r)
	defer cancel()
	err := hd.DeleteHomeTile(ctx, key)
	if errors.Is(err, store.ErrNotFound) && !strings.HasPrefix(key, "link:") {
		err = nil // nothing to reset
	}
	if err != nil {
		s.manualError(w, "remove the tile", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/home/links {name, url, category, pinned}
func (s *server) addHomeLink(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	var b tileBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	t := store.HomeTile{Name: b.Name, Category: b.Category, URL: b.URL, Pinned: b.Pinned}
	b.apply(&t)
	if b.Icon != nil {
		if _, ok := icons.ForApp(*b.Icon); *b.Icon != "" && !ok {
			writeError(w, http.StatusBadRequest, "icon: not a bundled icon")
			return
		}
		t.Icon = *b.Icon
	}
	key, err := hd.AddHomeLink(ctx, t)
	if err != nil {
		s.manualError(w, "add the link", err)
		return
	}
	s.broker.PublishHome()
	writeJSON(w, http.StatusCreated, map[string]string{"key": key})
}

// PUT /api/home/order {keys: [...]}: every tile in its new order.
func (s *server) putHomeOrder(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	var b struct {
		Keys []string `json:"keys"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := hd.SetHomeOrder(ctx, b.Keys); err != nil {
		s.manualError(w, "order the tiles", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/home/refresh: read every page again now.
func (s *server) refreshHome(w http.ResponseWriter, _ *http.Request) {
	if s.homeSet.Refresh == nil || !s.homeSet.Identify {
		writeError(w, http.StatusServiceUnavailable, "pages aren't read (services.identify is off)")
		return
	}
	s.homeSet.Refresh()
	w.WriteHeader(http.StatusAccepted)
}
