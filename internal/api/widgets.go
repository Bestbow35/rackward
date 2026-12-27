package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/icons"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// WidgetSetup links Home's widgets (M32, decision 0065); a nil Manager = no
// widgets (the routes answer 503).
type WidgetSetup struct {
	Manager *widgets.Manager
	Loop    *widgets.Loop
	// Lendables lists the sources and media apps a widget can use.
	Lendables func(ctx context.Context) ([]widgets.Lendable, error)
}

const (
	settingOwnIconFirst = "home_own_icon_first"
	maxIconUpload       = 512 << 10
	iconCSP             = "default-src 'none'; style-src 'unsafe-inline'; sandbox"
)

// homeCards adds to each tile its description, icons, guest line and widgets.
func (s *server) homeCards(ctx context.Context, hd HomeData, tiles []home.Tile, st *diff.State, ownFirst bool) ([]HomeTileDTO, error) {
	stored, err := hd.HomeTiles(ctx)
	if err != nil {
		return nil, err
	}
	byKey := map[string]store.HomeTile{}
	for _, t := range stored {
		byKey[t.Key] = t
	}
	uploads, err := hd.HomeIconHashes(ctx)
	if err != nil {
		return nil, err
	}
	devs := map[string]diff.Device{}
	if st != nil {
		for _, d := range st.Devices {
			devs[d.ID] = d
		}
	}
	// Widgets go to the card holding their tile key (a card folds members).
	var rendered []widgets.Rendered
	if m := s.widgets.Manager; m != nil {
		cfgs, err := m.List(ctx)
		if err != nil {
			return nil, err
		}
		rendered = s.render(cfgs)
	}
	out := make([]HomeTileDTO, 0, len(tiles))
	for _, t := range tiles {
		c := HomeTileDTO{Tile: t, Widgets: []widgets.Rendered{}}
		keys := append([]string{t.Key}, t.Members...)
		for _, k := range keys {
			if st, ok := byKey[k]; ok && c.Description == "" && c.IconChoice == "" {
				c.Description, c.IconChoice = st.Description, st.Icon
			}
			if st, ok := byKey[k]; ok && c.Span == 0 {
				c.Span = st.Span
			}
			if st, ok := byKey[k]; ok && c.Color == "" {
				c.Color, c.ColorStyle = st.Color, st.ColorStyle
			}
			if st, ok := byKey[k]; ok && c.Show == nil {
				c.Show = showDTO(st.Show)
			}
		}
		for _, r := range rendered {
			if slices.Contains(keys, r.Tile) {
				r.Tile = t.Key
				c.Widgets = append(c.Widgets, r)
			}
		}
		up := uploads[t.Key]
		for _, v := range []string{"main", "other"} {
			if up[v] != "" {
				c.Uploaded = append(c.Uploaded, v)
			}
		}
		c.Icon, c.IconDark = cardIcon(t, c.IconChoice, up, ownFirst)
		if d, ok := devs[t.DeviceID]; ok && d.IsGuest() && d.GuestKind != "app" {
			g := &GuestLine{Kind: string(d.GuestKind), Status: "stopped"}
			if d.Status == "up" {
				g.Status = "running"
			} else if d.Status == "unknown" || !d.Present {
				g.Status = "unknown"
			}
			if p, ok := devs[d.ParentID]; ok {
				g.Host = p.Name
			}
			c.Guest = g
		}
		out = append(out, c)
	}
	return out, nil
}

// render is every widget's current values, in the order given.
func (s *server) render(cfgs []widgets.Config) []widgets.Rendered {
	var vals map[int64]widgets.Entry
	if s.widgets.Loop != nil {
		vals = s.widgets.Loop.Values()
	}
	out := make([]widgets.Rendered, 0, len(cfgs))
	for _, c := range cfgs {
		var e *widgets.Entry
		if v, ok := vals[c.ID]; ok {
			e = &v
		}
		out = append(out, widgets.Render(c, e))
	}
	return out
}

// renderedWidgets is every widget's values by ID (the info strip's, M36).
func (s *server) renderedWidgets(ctx context.Context) map[int64]widgets.Rendered {
	out := map[int64]widgets.Rendered{}
	m := s.widgets.Manager
	if m == nil {
		return out
	}
	cfgs, err := m.List(ctx)
	if err != nil {
		s.log.Warn("api: widgets", "err", err)
		return out
	}
	for _, r := range s.render(cfgs) {
		out[r.ID] = r
	}
	return out
}

// cardIcon picks a card's icon (decision 0065): uploaded (its second one for
// dark backgrounds) → bundled (picked, else the app's) → the app's own →
// a letter (""). ownFirst puts the app's own before the bundled one.
func cardIcon(t home.Tile, choice string, up map[string]string, ownFirst bool) (string, string) {
	key := url.PathEscape(t.Key)
	if h := up["main"]; h != "" {
		light := "/api/home/icons/upload/" + key + "/main?v=" + h
		dark := light
		if o := up["other"]; o != "" {
			dark = "/api/home/icons/upload/" + key + "/other?v=" + o
		}
		return light, dark
	}
	own := ""
	if t.IconKey != "" {
		own = "/api/home/icon/" + url.PathEscape(t.IconKey) + "?v=" + t.IconHash
	}
	app := choice
	if app == "" {
		app = t.App
	}
	bundled, bundledDark := "", ""
	if ic, ok := icons.ForApp(app); ok {
		bundled = "/api/home/icons/bundled/" + ic.App + "?v=" + icons.Ref
		bundledDark = bundled
		if ic.OnDark {
			bundledDark += "&dark=1"
		}
	}
	switch {
	case choice != "" && bundled != "":
		return bundled, bundledDark // picked by hand
	case ownFirst && own != "":
		return own, own
	case bundled != "":
		return bundled, bundledDark
	}
	return own, own
}

func (s *server) widgetManager(w http.ResponseWriter) (*widgets.Manager, bool) {
	if s.widgets.Manager == nil {
		writeError(w, http.StatusServiceUnavailable, "widgets aren't available on this server")
		return nil, false
	}
	return s.widgets.Manager, true
}

// WidgetDefDTO is one widget kind as the edit mode sees it.
type WidgetDefDTO struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	// Credentials: "required", "optional" (only when the app's login is on) or
	// "none"; CredentialsWhat names them (decision 0078).
	Credentials     string           `json:"credentials"`
	CredentialsWhat []string         `json:"credentials_what"`
	Apps            []string         `json:"apps"`
	Inputs          []widgets.Input  `json:"inputs"`
	URLHelp         string           `json:"url_help,omitempty"`
	NoURL           bool             `json:"no_url,omitempty"`
	Fields          []WidgetFieldDTO `json:"fields"`
	Docs            []string         `json:"docs"` // what custom fields can point into
	Borrow          []WidgetBorrow   `json:"borrow"`
	Internet        bool             `json:"internet,omitempty"`
	Custom          bool             `json:"custom,omitempty"`
	Guide           WidgetGuideDTO   `json:"guide"`
	// ListLen is how many rows a list field shows unless the widget says.
	ListLen int `json:"list_len"`
	// MinInterval: the widget isn't read more often (a feed, M35); 0 = the usual minimum.
	MinInterval int `json:"min_interval,omitempty"`
	// Local: the widget makes no request (an embedded page).
	Local bool `json:"local,omitempty"`
	// Scheme: the address is scheme://host:port ("tcp", "udp|tcp"…), not http(s).
	Scheme string `json:"scheme,omitempty"`
	// Info: it can sit in the info strip (M36).
	Info bool `json:"info,omitempty"`
}

// WidgetFieldDTO is one field a widget offers.
type WidgetFieldDTO struct {
	Key     string         `json:"key"`
	Label   string         `json:"label"`
	Format  widgets.Format `json:"format"`
	Default bool           `json:"default"`
}

// WidgetBorrow is a source or media kind a widget can use, and the inputs
// it fills.
type WidgetBorrow struct {
	From   string   `json:"from"`
	Kind   string   `json:"kind"`
	Inputs []string `json:"inputs"`
}

// WidgetGuideDTO is a widget's setup guide.
type WidgetGuideDTO struct {
	Needs    string   `json:"needs"`
	Steps    []string `json:"steps"`
	ReadOnly string   `json:"read_only"`
	Failures []string `json:"failures"`
}

// GET /api/home/widget-defs: every widget kind, and what could lend to them.
func (s *server) widgetDefs(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.widgetManager(w); !ok {
		return
	}
	internet := false
	if m := s.widgets.Manager; m != nil && m.Internet != nil {
		internet = m.Internet(r.Context())
	}
	var defs []WidgetDefDTO
	for _, d := range widgets.All() {
		if d.Internet && !internet && !canBorrowSource(d) {
			continue // hidden until Settings → Home allows internet widgets (M34)
		}
		dto := WidgetDefDTO{Slug: d.Slug, Name: d.Name, Apps: d.Apps, Inputs: d.Inputs, URLHelp: d.URLHelp, NoURL: d.NoURL,
			Docs: d.DocNames(), Internet: d.Internet, Custom: d.Custom, Borrow: []WidgetBorrow{}, ListLen: d.DefaultListLen(),
			MinInterval: d.MinInterval, Local: d.Local, Scheme: d.Scheme, Info: d.Info, Fields: []WidgetFieldDTO{},
			Guide: WidgetGuideDTO{Needs: d.Guide.Needs, Steps: d.Guide.Steps, ReadOnly: d.Guide.ReadOnly, Failures: d.Guide.Failures}}
		// The page reads every list as one: null would stop it ("Any JSON API" has no fields of its own).
		for _, l := range []*[]string{&dto.Apps, &dto.Docs, &dto.Guide.Steps, &dto.Guide.Failures} {
			if *l == nil {
				*l = []string{}
			}
		}
		dto.Credentials, dto.CredentialsWhat = d.Credentials()
		if dto.CredentialsWhat == nil {
			dto.CredentialsWhat = []string{}
		}
		if dto.Inputs == nil {
			dto.Inputs = []widgets.Input{}
		}
		for _, f := range d.Fields {
			dto.Fields = append(dto.Fields, WidgetFieldDTO{Key: f.Key, Label: f.Label, Format: f.Format, Default: f.Default})
		}
		for _, b := range d.Borrow {
			in := []string{}
			for k := range b.Inputs {
				in = append(in, k)
			}
			slices.Sort(in)
			dto.Borrow = append(dto.Borrow, WidgetBorrow{From: b.From, Kind: b.Kind, Inputs: in})
		}
		defs = append(defs, dto)
	}
	lend := []widgets.Lendable{}
	if s.widgets.Lendables != nil {
		ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
		defer cancel()
		l, err := s.widgets.Lendables(ctx)
		if err != nil {
			s.log.Warn("api: widget lenders", "err", err)
		}
		if l != nil {
			lend = l
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"defs": defs, "lendables": lend, "min_interval": store.MinWidgetInterval,
		"default_interval": widgets.DefaultInterval, "internet": internet})
}

// canBorrowSource: a widget that can use a source (an internet widget can
// then be added with the switch off, through a source that already calls
// the service).
func canBorrowSource(d *widgets.Def) bool {
	for _, b := range d.Borrow {
		if b.From == "source" {
			return true
		}
	}
	return false
}

// GET /api/home/places?q=: places by name, for a weather card (decision
// 0101). It asks Open-Meteo, so only while internet widgets are on.
func (s *server) findPlaces(w http.ResponseWriter, r *http.Request) {
	m, ok := s.widgetManager(w)
	if !ok {
		return
	}
	ps, err := m.Places(r.Context(), r.URL.Query().Get("q"))
	if errors.Is(err, widgets.ErrInternet) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not search: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ps)
}

// GET /api/home/widgets: every widget's settings, no secret values.
func (s *server) listWidgets(w http.ResponseWriter, r *http.Request) {
	m, ok := s.widgetManager(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	cfgs, err := m.List(ctx)
	if err != nil {
		s.manualError(w, "load the widgets", err)
		return
	}
	if cfgs == nil {
		cfgs = []widgets.Config{}
	}
	writeJSON(w, http.StatusOK, cfgs)
}

func (s *server) widgetError(w http.ResponseWriter, what string, err error) {
	var inv *widgets.ErrInvalid
	switch {
	case errors.As(err, &inv):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": inv.Error(), "problems": inv.Problems})
	case errors.Is(err, widgets.ErrUnknown), errors.Is(err, widgets.ErrInternet), errors.Is(err, widgets.ErrNoBox),
		errors.Is(err, widgets.ErrNotLender):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		s.manualError(w, what, err)
	}
}

func readWidget(w http.ResponseWriter, r *http.Request) (widgets.Config, bool) {
	var c widgets.Config
	return c, decodeStrict(w, r, &c)
}

func widgetID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "not a widget")
		return 0, false
	}
	return id, true
}

// POST /api/home/widgets {tile, slug, url, settings, secrets, fields, custom, interval, borrow}
func (s *server) addWidget(w http.ResponseWriter, r *http.Request) {
	m, ok := s.widgetManager(w)
	if !ok {
		return
	}
	c, ok := readWidget(w, r)
	if !ok {
		return
	}
	info := c.Tile == store.InfoWidgetTile
	if !info && !strings.HasPrefix(c.Tile, "service:") && !strings.HasPrefix(c.Tile, "source:") && !strings.HasPrefix(c.Tile, "link:") {
		writeError(w, http.StatusBadRequest, "tile: not a card")
		return
	}
	if d, ok := widgets.Get(c.Slug); ok && info && !d.Info {
		writeError(w, http.StatusBadRequest, d.Name+" sits on a card, not in the info strip")
		return
	}
	ld, hasLayout := s.data.(HomeLayoutData)
	if info && !hasLayout {
		writeError(w, http.StatusServiceUnavailable, "this store has no info strip")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := m.Add(ctx, c)
	if err != nil {
		s.widgetError(w, "add the widget", err)
		return
	}
	if info { // an info widget is an item of the strip (M36)
		if _, err := ld.AddHomeInfo(ctx, store.HomeInfo{Kind: "widget", WidgetID: id}); err != nil {
			_ = m.Remove(ctx, id)
			s.manualError(w, "add to the info strip", err)
			return
		}
	}
	s.broker.PublishHome()
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/home/widgets/{id}
func (s *server) putWidget(w http.ResponseWriter, r *http.Request) {
	m, ok := s.widgetManager(w)
	if !ok {
		return
	}
	id, ok := widgetID(w, r)
	if !ok {
		return
	}
	c, ok := readWidget(w, r)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.Update(ctx, id, c); err != nil {
		s.widgetError(w, "save the widget", err)
		return
	}
	if c.Position > 0 {
		if err := m.Move(ctx, id, c.Position); err != nil {
			s.widgetError(w, "move the widget", err)
			return
		}
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/widgets/{id}
func (s *server) deleteWidget(w http.ResponseWriter, r *http.Request) {
	m, ok := s.widgetManager(w)
	if !ok {
		return
	}
	id, ok := widgetID(w, r)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.Remove(ctx, id); err != nil {
		s.widgetError(w, "remove the widget", err)
		return
	}
	if ld, ok := s.data.(HomeLayoutData); ok {
		if err := ld.DeleteHomeInfoWidget(ctx, id); err != nil {
			s.log.Warn("api: remove an info item", "widget", id, "err", err)
		}
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/home/widgets/test {id?, ...settings}: one read, every field.
func (s *server) testWidget(w http.ResponseWriter, r *http.Request) {
	m, ok := s.widgetManager(w)
	if !ok {
		return
	}
	c, ok := readWidget(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), widgets.ReadTimeout+dbTimeout)
	defer cancel()
	writeJSON(w, http.StatusOK, m.Test(ctx, c.ID, c))
}

// PUT /api/home/watch: a page has Home open (widgets are read at their own
// pace, not every 5 minutes).
func (s *server) watchHome(w http.ResponseWriter, _ *http.Request) {
	if s.widgets.Loop != nil {
		s.widgets.Loop.Watching()
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/home/groups/{name} {columns, collapsed, own, style, icon, tab, hide_header, parent, width}
func (s *server) putHomeGroup(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	var b struct {
		Columns   int  `json:"columns"`
		Collapsed bool `json:"collapsed"`
		Own       bool `json:"own"`
		// M36: nil = keep the stored one.
		Style      *string `json:"style"`
		Icon       *string `json:"icon"`
		Tab        *string `json:"tab"`
		HideHeader *bool   `json:"hide_header"`
		// Decision 0082: nil = keep the stored one.
		Parent *string `json:"parent"`
		Width  *int    `json:"width"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	g := store.HomeGroup{Name: r.PathValue("name"), Columns: b.Columns, Collapsed: b.Collapsed, Own: b.Own}
	if b.Style == nil || b.Icon == nil || b.Tab == nil || b.HideHeader == nil || b.Parent == nil || b.Width == nil {
		cur, err := hd.HomeGroups(ctx)
		if err != nil {
			s.manualError(w, "save the group", err)
			return
		}
		for _, c := range cur {
			if c.Name == strings.TrimSpace(g.Name) {
				g.Style, g.Icon, g.Tab, g.HideHeader, g.Parent, g.Width = c.Style, c.Icon, c.Tab, c.HideHeader, c.Parent, c.Width
			}
		}
	}
	if b.Style != nil {
		g.Style = *b.Style
	}
	if b.Icon != nil {
		if *b.Icon != "" {
			if _, ok := icons.ForApp(*b.Icon); !ok {
				writeError(w, http.StatusBadRequest, "icon: not a bundled icon")
				return
			}
		}
		g.Icon = *b.Icon
	}
	if b.Tab != nil {
		g.Tab = *b.Tab
	}
	if b.HideHeader != nil {
		g.HideHeader = *b.HideHeader
	}
	if b.Parent != nil {
		g.Parent = *b.Parent
	}
	if b.Width != nil {
		g.Width = *b.Width
	}
	if err := hd.SetHomeGroup(ctx, g); err != nil {
		s.manualError(w, "save the group", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/groups/{name}
func (s *server) deleteHomeGroup(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := hd.DeleteHomeGroup(ctx, r.PathValue("name")); err != nil {
		s.manualError(w, "remove the group", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/home/groups-order {names: [...]}
func (s *server) putHomeGroupOrder(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	var b struct {
		Names []string `json:"names"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := hd.SetHomeGroupOrder(ctx, b.Names); err != nil {
		s.manualError(w, "order the groups", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

func writeIcon(w http.ResponseWriter, data []byte, typ, cache string) {
	h := w.Header()
	h.Set("Content-Type", typ)
	h.Set("Content-Security-Policy", iconCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", cache)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) //nolint:gosec // an image under a sandbox CSP and nosniff; SVGs pass icons.CheckSVG
}

// GET /api/home/icons/bundled/{app}[?dark=1]: a bundled icon, sandboxed.
func (s *server) bundledIcon(w http.ResponseWriter, r *http.Request) {
	data, typ, err := icons.Data(r.PathValue("app"), r.URL.Query().Get("dark") == "1")
	if err != nil {
		writeError(w, http.StatusNotFound, "no icon")
		return
	}
	writeIcon(w, data, typ, "private, max-age=604800")
}

// GET /api/home/icons/search?q=: the picker (bundled icons only).
func (s *server) searchIcons(w http.ResponseWriter, r *http.Request) {
	type hit struct {
		App     string   `json:"app"`
		Name    string   `json:"name"`
		Aliases []string `json:"aliases,omitempty"`
		URL     string   `json:"url"`
		Dark    string   `json:"url_dark"`
	}
	out := []hit{}
	for _, ic := range icons.Search(r.URL.Query().Get("q"), 60) {
		u := "/api/home/icons/bundled/" + ic.App + "?v=" + icons.Ref
		d := u
		if ic.OnDark {
			d += "&dark=1"
		}
		out = append(out, hit{App: ic.App, Name: ic.Name, Aliases: ic.Aliases, URL: u, Dark: d})
	}
	writeJSON(w, http.StatusOK, out)
}

func iconVariant(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	key, v := r.PathValue("key"), r.PathValue("variant")
	if v != "main" && v != "other" {
		writeError(w, http.StatusBadRequest, "variant: main or other")
		return "", "", false
	}
	return key, v, true
}

// GET /api/home/icons/upload/{key}/{variant}
func (s *server) uploadedIcon(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	key, v, ok := iconVariant(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	ic, err := hd.HomeIconData(ctx, key, v)
	if err != nil {
		writeError(w, http.StatusNotFound, "no icon")
		return
	}
	writeIcon(w, ic.Data, ic.Type, "private, max-age=86400")
}

// readIcon reads an uploaded icon from the request's body and checks it; ok = false means the answer is written.
func readIcon(w http.ResponseWriter, r *http.Request) (data []byte, typ, hash string, ok bool) {
	data, err := readBody(w, r, maxIconUpload)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "an icon is 512 KiB at most")
		return nil, "", "", false
	}
	typ = home.ImageType(data)
	switch typ {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "image/x-icon":
	case "image/svg+xml":
		if err := icons.CheckSVG(data); err != nil {
			writeError(w, http.StatusBadRequest, "this SVG can't be used: "+err.Error())
			return nil, "", "", false
		}
	default:
		writeError(w, http.StatusBadRequest, "not an image: PNG, JPEG, WebP, GIF, ICO or SVG")
		return nil, "", "", false
	}
	sum := sha256.Sum256(data)
	return data, typ, hex.EncodeToString(sum[:8]), true
}

// PUT /api/home/icons/upload/{key}/{variant}: the image itself as the body
// (PNG, JPEG, WebP, GIF, ICO, or an SVG CheckSVG accepts).
func (s *server) putUploadedIcon(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	key, v, ok := iconVariant(w, r)
	if !ok {
		return
	}
	data, typ, hash, ok := readIcon(w, r)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if v == "other" {
		if _, err := hd.HomeIconData(ctx, key, "main"); err != nil {
			writeError(w, http.StatusBadRequest, "upload the main icon first")
			return
		}
	}
	if err := hd.SetHomeIcon(ctx, store.HomeIcon{TileKey: key, Variant: v, Data: data, Type: typ, Hash: hash}); err != nil {
		s.manualError(w, "save the icon", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/icons/upload/{key}/{variant}: main removes both.
func (s *server) deleteUploadedIcon(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	key, v, ok := iconVariant(w, r)
	if !ok {
		return
	}
	if v == "main" {
		v = ""
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := hd.DeleteHomeIcon(ctx, key, v); err != nil {
		s.manualError(w, "remove the icon", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// PublishWidgets sends changed widget values to open pages.
func (b *Broker) PublishWidgets(rs []widgets.Rendered) {
	data, err := json.Marshal(rs)
	if err != nil {
		return
	}
	b.send(message{kind: msgWidgets, data: data})
}

// GET /api/home/widgets/{id}/stream: a camera widget's stream, read through
// Rackward so the camera stays on the LAN (M35). Capped by the widget
// manager (MaxStreams, StreamFor, MaxStreamSize); it ends when the page
// closes (the request's context). Sessions only: tokens can't open it.
func (s *server) widgetStream(w http.ResponseWriter, r *http.Request) {
	m, ok := s.widgetManager(w)
	if !ok {
		return
	}
	id, ok := widgetID(w, r)
	if !ok {
		return
	}
	st, err := m.Stream(r.Context(), id)
	switch {
	case errors.Is(err, widgets.ErrTooManyStreams):
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such widget")
		return
	case errors.Is(err, widgets.ErrUnknown):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusBadGateway, "the camera: "+err.Error())
		return
	}
	defer func() { _ = st.Close() }()
	h := w.Header()
	h.Set("Content-Type", st.ContentType)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	checked := time.Now()
	for {
		n, rerr := st.Body.Read(buf)
		if time.Since(checked) > pingEvery { // logged out or switched off meanwhile, like the live stream
			if !s.auth.stillValid(r) {
				return
			}
			checked = time.Now()
		}
		if n > 0 {
			_ = rc.SetWriteDeadline(time.Now().Add(writeWait))
			if _, err := w.Write(buf[:n]); err != nil {
				return // the page went away
			}
			_ = rc.Flush()
		}
		if rerr != nil {
			return
		}
	}
}
