package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/icons"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/sources"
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
	HomeNewCardsHidden(ctx context.Context) (bool, error) // decision 0109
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
	// Trigger asks the home loop to read what is due now (a link was added or
	// its address changed); nil = nothing.
	Trigger func()
	// LinkReader reads a pasted address's page for "Add a link" (a local-only
	// reader, decision 0077); nil = guessed from the address alone.
	LinkReader home.Reader
	// Identify: pages are read (services.identify).
	Identify bool
	// Gateway is this host's default gateway, for "Find my router" on Get
	// started (decision 0107); nil = unknown.
	Gateway func() (string, error)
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
	// ArrangeOffer: offer "Arrange Home for me", once, after a new install's
	// first scan found something (decision 0106).
	ArrangeOffer bool `json:"arrange_offer,omitempty"`
	// Layouts are Home's layouts, the main one first; Layout is the one
	// shown (decision 0109).
	Layouts []HomeLayoutDTO `json:"layouts"`
	Layout  string          `json:"layout"`
	// M36: the page's layout and appearance, its background image's address
	// ("" = none), the info strip and the bookmarks.
	Look       home.Look         `json:"look"`
	Background string            `json:"background,omitempty"`
	Info       []HomeInfoDTO     `json:"info"`
	Bookmarks  []HomeBookmarkDTO `json:"bookmarks"`
	// Attention is everything that needs looking at, also what is about no
	// card, worst first (decision 0101).
	Attention []home.Problem `json:"attention"`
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
	// Show is the card's own choice of its lines; left out = the page's (decision 0104).
	Show *CardShowDTO `json:"show,omitempty"`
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
	// Facts are live figures Rackward already holds about it, Problems what
	// needs looking at, alert rule or not (decision 0101).
	Facts    []home.Fact    `json:"facts,omitempty"`
	Problems []home.Problem `json:"problems,omitempty"`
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
	// Decision 0082: the group it sits inside ("" = the page) and its width in
	// twelfths of its row (0 = automatic).
	Parent string `json:"parent"`
	Width  int    `json:"width"`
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
	tiles := home.Build(in)
	if out.Tiles, err = s.homeCards(ctx, hd, tiles, st, out.OwnIconFirst); err != nil {
		s.log.Error("api: start page", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the start page")
		return
	}
	out.Attention = s.homeLive(ctx, tiles, out.Tiles, st)
	if off, _ := hd.UISetting(ctx, settingArrangeOffered); off != "1" {
		out.ArrangeOffer = slices.ContainsFunc(out.Tiles, func(t HomeTileDTO) bool { return t.Kind == "service" || t.Kind == "source" })
	}
	if err := s.homeLayouts(ctx, &out); err != nil {
		s.log.Error("api: start page layouts", "err", err)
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
	sourceName := map[string]string{}
	for _, d := range st.Devices {
		guest[d.ID], sourceName[d.ID] = d.IsGuest(), d.SourceName()
		if d.PortNote == model.PortNoteCluster { // "media/jellyfin"
			sourceName[d.ID] = path.Base(d.SourceName())
		}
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
	// A name that is kept with its proxy, because what it leads to isn't known: the proxy's name says nothing about the app.
	atProxy := map[int64]bool{}
	for _, rt := range routes {
		if rt.ServiceID != 0 && !(&model.Route{Proxy: rt.Proxy}).OfCluster() && !rt.Resolved {
			atProxy[rt.ServiceID] = true
		}
	}
	for _, v := range svcs {
		if v.Check.Kind != "http" {
			continue
		}
		hs := home.Service{ID: v.ID, DeviceID: v.DeviceID, DeviceName: v.DeviceName, SourceName: sourceName[v.DeviceID], IsGuest: guest[v.DeviceID],
			Port: v.Port, Target: v.Check.Target, Insecure: v.Check.Insecure, Status: v.Check.Status,
			LatencyMS: v.Check.LastLatencyMS, Domain: domains[v.ID]}
		if !v.Check.Enabled {
			hs.Status = "paused"
		}
		switch v.Source {
		case store.ServiceManual:
			hs.Name = v.Name
		case store.ServiceName:
			hs.Host, hs.Domain = v.Name, ""
			hs.IsGuest = hs.IsGuest && !atProxy[v.ID]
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
	if in.NewHidden, err = hd.HomeNewCardsHidden(ctx); err != nil {
		return in, st, err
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

// CardShowDTO is a card's own choice for each line under its name: true
// shown, false hidden, left out (null) as the page says (decision 0104).
type CardShowDTO struct {
	Address     *bool `json:"address,omitempty"`
	Device      *bool `json:"device,omitempty"`
	Guest       *bool `json:"guest,omitempty"`
	Description *bool `json:"description,omitempty"`
}

func showDTO(c store.CardShow) *CardShowDTO {
	if c == (store.CardShow{}) {
		return nil
	}
	return &CardShowDTO{Address: c.Address, Device: c.Device, Guest: c.Guest, Description: c.Description}
}

func (d CardShowDTO) store() store.CardShow {
	return store.CardShow{Address: d.Address, Device: d.Device, Guest: d.Guest, Description: d.Description}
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
	// Card: a new card without an address, for widgets (decision 0101).
	Card bool `json:"card"`
	// Show replaces the card's four line choices (decision 0104); nil = keep.
	Show *CardShowDTO `json:"show"`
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
	if b.Show != nil {
		t.Show = b.Show.store()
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
	if !t.Manual {
		t.URL = "" // a service card's click target belongs to the wall YAML; UI edits leave it alone
	}
	if !t.Manual && !strings.HasPrefix(key, "service:") && !strings.HasPrefix(key, "source:") {
		writeError(w, http.StatusBadRequest, "not a tile")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if b.Description == nil || b.Icon == nil || b.Span == nil || b.Color == nil || b.ColorStyle == nil || b.Show == nil ||
		(t.Manual && t.URL == "") {
		cur, err := hd.HomeTiles(ctx)
		if err != nil {
			s.manualError(w, "save the tile", err)
			return
		}
		for _, c := range cur {
			if c.Key == key {
				if t.Manual && t.URL == "" && c.URL != "" {
					writeError(w, http.StatusBadRequest, "a link needs its address")
					return
				}
				t.Description, t.Icon, t.Span, t.Color, t.ColorStyle, t.Show = c.Description, c.Icon, c.Span, c.Color, c.ColorStyle, c.Show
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
	if t.Manual {
		s.triggerHome() // its address may have changed: read its page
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
	if strings.HasPrefix(key, "link:") {
		s.dropTileExtras(ctx, hd, key)
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// dropTileExtras removes a removed card's widgets (so they stop reading the
// app and their keys go) and its uploaded icons. Failures are logged: the
// card itself is already gone.
func (s *server) dropTileExtras(ctx context.Context, hd HomeData, key string) {
	if m := s.widgets.Manager; m != nil {
		cfgs, err := m.List(ctx)
		if err != nil {
			s.log.Warn("api: a removed card's widgets", "err", err)
		}
		for _, c := range cfgs {
			if c.Tile != key {
				continue
			}
			if err := m.Remove(ctx, c.ID); err != nil {
				s.log.Warn("api: remove a removed card's widget", "widget", c.ID, "err", err)
				continue
			}
			if ld, ok := s.data.(HomeLayoutData); ok {
				if err := ld.DeleteHomeInfoWidget(ctx, c.ID); err != nil {
					s.log.Warn("api: remove an info item", "widget", c.ID, "err", err)
				}
			}
		}
	}
	if err := hd.DeleteHomeIcon(ctx, key, ""); err != nil {
		s.log.Warn("api: a removed card's icons", "err", err)
	}
}

// triggerHome asks the home loop for a round now, if there is one.
func (s *server) triggerHome() {
	if s.homeSet.Trigger != nil {
		s.homeSet.Trigger()
	}
}

// POST /api/home/links {name, url, category, pinned}; {card: true} without a
// url is a card that only holds widgets (decision 0101).
func (s *server) addHomeLink(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	var b tileBody
	if !decodeStrict(w, r, &b) {
		return
	}
	if strings.TrimSpace(b.URL) == "" && !b.Card {
		writeError(w, http.StatusBadRequest, "a link needs its address")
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
	s.triggerHome() // read its page: its app and icon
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

// LinkGuess is what a pasted address is, with the app's icon and the widget
// that reads it.
type LinkGuess struct {
	home.Guess
	Icon     string       `json:"icon,omitempty"`
	IconDark string       `json:"icon_dark,omitempty"`
	Widget   *LinkWidget  `json:"widget,omitempty"`
	Source   *SourceOffer `json:"source,omitempty"`
	// Existing is a card already on Home at that address (decision 0077):
	// "Add a link" offers to open it instead of making a second one.
	Existing *ExistingCard `json:"existing,omitempty"`
}

// ExistingCard names a card on Home.
type ExistingCard struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Hidden bool   `json:"hidden,omitempty"`
}

// cardAt is the card on Home that opens addr (its address or another it's
// reached at, like a proxy's name or a forward), skipping except (the link
// being edited); nil if none.
func (s *server) cardAt(ctx context.Context, addr, except string) *ExistingCard {
	hd, ok := s.data.(HomeData)
	if !ok || addr == "" {
		return nil
	}
	in, _, err := s.homeInput(ctx, hd)
	if err != nil {
		s.log.Warn("api: cards for a pasted address", "err", err)
		return nil
	}
	for _, t := range home.Build(in) {
		if t.Key == except {
			continue
		}
		hit := sameAddress(t.URL, addr)
		for _, a := range t.Also {
			hit = hit || sameAddress(a.URL, addr)
		}
		if hit {
			return &ExistingCard{Key: t.Key, Name: t.Name, Hidden: t.Hidden}
		}
	}
	return nil
}

// SourceOffer: the app at a card's address is something Rackward can read as
// a source or a media app (decision 0079). Already names the source or media
// app that reads that address now; "" = none yet, so the card offers to add one.
type SourceOffer struct {
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	Media   bool   `json:"media,omitempty"`
	URL     string `json:"url"`
	Already string `json:"already,omitempty"`
}

// sourceOffer is what reads app at addr, nil if nothing can or setup isn't
// available here (the demo).
func (s *server) sourceOffer(ctx context.Context, app, addr string) *SourceOffer {
	if app == "" || addr == "" {
		return nil
	}
	if kind, ok := home.AppMedia[app]; ok && s.mediaSet != nil {
		o := &SourceOffer{Kind: kind, Label: app, Media: true, URL: addr}
		if a := home.AppBySlug(app); a != nil {
			o.Label = a.Name
		}
		list, err := s.mediaSet.List(ctx)
		if err != nil {
			s.log.Warn("api: media apps for a card", "err", err)
			return nil
		}
		for _, m := range list {
			if sameAddress(m.URL, addr) {
				o.Already = m.Name
			}
		}
		// Another address an app is reached at (a router's port forward), as
		// the Media page learnt it: the same app, not a new one.
		if md, ok := s.data.(interface {
			LoadMedia(ctx context.Context) (*store.MediaState, error)
		}); ok && o.Already == "" {
			if st, err := md.LoadMedia(ctx); err == nil && st != nil {
				for _, a := range st.Apps {
					for _, al := range a.Aliases {
						if sameAddress(al, addr) {
							o.Already = a.Name
						}
					}
				}
			}
		}
		return o
	}
	kind, ok := home.AppSources[app]
	if !ok || s.sources == nil {
		return nil
	}
	var o *SourceOffer
	for _, k := range sources.Kinds() {
		if k.Kind == kind {
			o = &SourceOffer{Kind: kind, Label: k.Label, URL: addr}
		}
	}
	if o == nil {
		return nil // no collector for it in this build
	}
	list, err := s.sources.List(ctx)
	if err != nil {
		s.log.Warn("api: sources for a card", "err", err)
		return nil
	}
	for _, src := range list {
		if u, _ := src.Fields["url"].(string); sameAddress(u, addr) {
			o.Already = src.Name
		}
	}
	return o
}

// sameAddress: a and b reach the same host and port, whatever their paths
// (a missing port is the scheme's own).
func sameAddress(a, b string) bool {
	hp := func(raw string) string {
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Hostname() == "" {
			return ""
		}
		port := u.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[strings.ToLower(u.Scheme)]
		}
		return strings.ToLower(u.Hostname()) + ":" + port
	}
	x := hp(a)
	return x != "" && x == hp(b)
}

// LinkWidget is the widget a recognised app gets, and the credentials it
// needs (decision 0078).
type LinkWidget struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Credentials string   `json:"credentials"` // required | optional | none
	What        []string `json:"what,omitempty"`
	Needs       string   `json:"needs,omitempty"`
}

// appWidget is the first widget that reads app (as the card's editor suggests
// it), nil if none: never an internet one.
func appWidget(app string) *LinkWidget {
	if app == "" {
		return nil
	}
	for _, d := range widgets.All() {
		if d.Internet || !slices.Contains(d.Apps, app) {
			continue
		}
		c, what := d.Credentials()
		return &LinkWidget{Slug: d.Slug, Name: d.Name, Credentials: c, What: what, Needs: d.Guide.Needs}
	}
	return nil
}

// POST /api/home/links/identify {address}: what a pasted address is, for "Add
// a link" (decision 0077). Its page is read only on a local address; nothing
// is saved.
func (s *server) identifyHomeLink(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Address string `json:"address"`
		Except  string `json:"except,omitempty"` // the link being edited: not a card "already there"
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	var rd home.Reader
	if s.homeSet.Identify {
		rd = s.homeSet.LinkReader
	}
	ctx, cancel := context.WithTimeout(r.Context(), 13*time.Second)
	defer cancel()
	g, ok := home.GuessAddress(ctx, rd, b.Address)
	if !ok {
		writeError(w, http.StatusBadRequest, "not a web address: an IP or a name, with a port if it has one")
		return
	}
	out := LinkGuess{Guess: g, Widget: appWidget(g.App)}
	if g.Answered {
		out.Source = s.sourceOffer(ctx, g.App, g.URL)
	}
	out.Existing = s.cardAt(ctx, g.URL, b.Except)
	out.Icon, out.IconDark = cardIcon(home.Tile{App: g.App}, "", nil, false)
	writeJSON(w, http.StatusOK, out)
}

// GET /api/home/tiles/{key}/source: whether the card's app can be read as a
// source or a media app, and whether one reads its address already
// (decision 0079). null = it can't.
func (s *server) homeTileSource(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	in, _, err := s.homeInput(r.Context(), hd)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	key := r.PathValue("key")
	for _, t := range home.Build(in) {
		if t.Key == key {
			writeJSON(w, http.StatusOK, s.sourceOffer(r.Context(), t.App, t.URL))
			return
		}
	}
	writeError(w, http.StatusNotFound, "no such card")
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
