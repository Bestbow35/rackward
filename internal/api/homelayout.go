// Home's info strip, bookmarks, layout and appearance, background image, and
// Homepage import and export (M36, decisions 0065, 0072).
package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/icons"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// HomeLayoutData is the slice of the store M36 adds to the start page.
type HomeLayoutData interface {
	HomeBookmarks(ctx context.Context) ([]store.HomeBookmark, error)
	AddHomeBookmark(ctx context.Context, b store.HomeBookmark) (int64, error)
	UpdateHomeBookmark(ctx context.Context, b store.HomeBookmark) error
	DeleteHomeBookmark(ctx context.Context, id int64) error
	SetHomeBookmarkOrder(ctx context.Context, ids []int64) error
	HomeInfos(ctx context.Context) ([]store.HomeInfo, error)
	AddHomeInfo(ctx context.Context, h store.HomeInfo) (int64, error)
	UpdateHomeInfo(ctx context.Context, id int64, settings map[string]string) error
	DeleteHomeInfo(ctx context.Context, id int64) (int64, error)
	DeleteHomeInfoWidget(ctx context.Context, widgetID int64) error
	SetHomeInfoOrder(ctx context.Context, ids []int64) error
	SetHomeBackground(ctx context.Context, data []byte) error
	HomeBackgroundImage(ctx context.Context) (store.HomeBackground, error)
	HomeBackgroundHash(ctx context.Context) (string, error)
}

// HomeInfoDTO is one item of the info strip: its settings (page kinds) or its
// widget's values (never the widget's settings).
type HomeInfoDTO struct {
	ID       int64             `json:"id"`
	Kind     string            `json:"kind"`
	Settings map[string]string `json:"settings"`
	Widget   *widgets.Rendered `json:"widget,omitempty"`
}

// HomeBookmarkDTO is a bookmark with its icon's addresses.
type HomeBookmarkDTO struct {
	store.HomeBookmark
	IconURL  string `json:"icon_url,omitempty"`
	IconDark string `json:"icon_dark,omitempty"`
}

func (s *server) layoutData(w http.ResponseWriter) (HomeLayoutData, bool) {
	h, ok := s.data.(HomeLayoutData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store has no start page")
	}
	return h, ok
}

// bundledURLs are a bundled icon's addresses for light and dark backgrounds.
func bundledURLs(app string) (string, string) {
	ic, ok := icons.ForApp(app)
	if !ok {
		return "", ""
	}
	u := "/api/home/icons/bundled/" + ic.App + "?v=" + icons.Ref
	d := u
	if ic.OnDark {
		d += "&dark=1"
	}
	return u, d
}

// homeLayout fills the M36 parts of GET /api/home.
func (s *server) homeLayout(ctx context.Context, hd HomeData, out *HomeDTO, rendered map[int64]widgets.Rendered) error {
	ld, ok := s.data.(HomeLayoutData)
	if !ok {
		return nil
	}
	look, err := hd.UISetting(ctx, home.SettingLook)
	if err != nil {
		return err
	}
	out.Look = home.ParseLook(look)
	if h, err := ld.HomeBackgroundHash(ctx); err != nil {
		return err
	} else if h != "" {
		out.Background = "/api/home/background?v=" + h
	}
	infos, err := ld.HomeInfos(ctx)
	if err != nil {
		return err
	}
	for _, h := range infos {
		d := HomeInfoDTO{ID: h.ID, Kind: h.Kind, Settings: h.Settings}
		if h.Kind == "widget" {
			r, ok := rendered[h.WidgetID]
			if !ok {
				continue // its widget is gone
			}
			d.Widget = &r
		}
		out.Info = append(out.Info, d)
	}
	bms, err := ld.HomeBookmarks(ctx)
	if err != nil {
		return err
	}
	for _, b := range bms {
		d := HomeBookmarkDTO{HomeBookmark: b}
		d.IconURL, d.IconDark = bundledURLs(b.Icon)
		out.Bookmarks = append(out.Bookmarks, d)
	}
	return nil
}

// labelSuggestions adds to each card what its container's homepage.* labels
// suggest (the docker collector keeps those labels without credentials).
func labelSuggestions(cards []HomeTileDTO, st *diff.State, ex homeimport.Existing) {
	if st == nil {
		return
	}
	labels := map[string]map[string]string{}
	for _, d := range st.Devices {
		if len(d.HomeLabels) > 0 {
			labels[d.ID] = d.HomeLabels
		}
	}
	if len(labels) == 0 {
		return
	}
	for i := range cards {
		if l, ok := labels[cards[i].DeviceID]; ok {
			cards[i].Suggest = pending(homeimport.Suggest(l, ex), cards[i])
		}
	}
}

// pending leaves out of a suggestion what the card already has; nil when
// nothing is left.
func pending(s *homeimport.Suggestion, c HomeTileDTO) *homeimport.Suggestion {
	if s == nil {
		return nil
	}
	if s.Name == c.Name {
		s.Name = ""
	}
	if s.Group == c.Category {
		s.Group = ""
	}
	if s.Description == c.Description {
		s.Description = ""
	}
	if s.Icon == c.IconChoice || (c.IconChoice == "" && s.Icon == c.App) {
		s.Icon = ""
	}
	s.Widgets = slices.DeleteFunc(s.Widgets, func(w homeimport.SuggestedWidget) bool {
		return w.Slug != "" && slices.ContainsFunc(c.Widgets, func(r widgets.Rendered) bool { return r.Slug == w.Slug })
	})
	if s.Name == "" && s.Group == "" && s.Description == "" && s.Icon == "" && len(s.Widgets) == 0 {
		return nil
	}
	return s
}

// PUT /api/home/look {…}: Home's layout and appearance, all of it.
func (s *server) putHomeLook(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	l := home.DefaultLook()
	if !decodeStrict(w, r, &l) {
		return
	}
	if err := l.Clean(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := json.Marshal(l)
	if err != nil {
		s.manualError(w, "save the look", err)
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := hd.SetUISetting(ctx, home.SettingLook, string(b)); err != nil {
		s.manualError(w, "save the look", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// BackdropDTO is GET /api/home/backdrop: what the app frame needs to draw
// Home's background behind every page (decision 0074).
type BackdropDTO struct {
	Background string    `json:"background,omitempty"` // "" = none
	Look       home.Look `json:"look"`
}

// GET /api/home/backdrop
func (s *server) homeBackdrop(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	look, err := hd.UISetting(ctx, home.SettingLook)
	if err != nil {
		s.manualError(w, "read the look", err)
		return
	}
	out := BackdropDTO{Look: home.ParseLook(look)}
	if ld, ok := s.data.(HomeLayoutData); ok {
		h, err := ld.HomeBackgroundHash(ctx)
		if err != nil {
			s.manualError(w, "read the background", err)
			return
		}
		if h != "" {
			out.Background = "/api/home/background?v=" + h
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/home/background: the background image, sandboxed.
func (s *server) homeBackground(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	bg, err := ld.HomeBackgroundImage(ctx)
	if err != nil {
		writeError(w, http.StatusNotFound, "no background")
		return
	}
	writeIcon(w, bg.Data, bg.Type, "private, max-age=86400")
}

// PUT /api/home/background: the image itself as the body (PNG, JPEG, GIF or WebP, 10 MB).
func (s *server) putHomeBackground(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	data, err := readBody(w, r, store.MaxHomeBgImage)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "a background is 10 MB at most")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := ld.SetHomeBackground(ctx, data); err != nil {
		s.manualError(w, "save the background", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/background
func (s *server) deleteHomeBackground(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := ld.SetHomeBackground(ctx, nil); err != nil {
		s.manualError(w, "remove the background", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

func homeItemID(w http.ResponseWriter, r *http.Request, what string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "not "+what)
		return 0, false
	}
	return id, true
}

// checkInfoSettings checks a page-drawn info item's options.
func checkInfoSettings(kind string, set map[string]string) error {
	allowed := map[string][]string{
		"greeting": {"text", "size"},
		"datetime": {"locale", "size", "format"},
		"logo":     {"icon"},
		"search":   {"provider", "url", "target", "focus"},
	}[kind]
	for k, v := range set {
		if !slices.Contains(allowed, k) {
			return errors.New(kind + ": unknown setting " + k)
		}
		if len(v) > 1000 {
			return errors.New(kind + ": " + k + " is too long")
		}
	}
	if u := set["url"]; u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return errors.New("search: the address starts with http:// or https://")
	}
	if f := set["format"]; f != "" && !json.Valid([]byte(f)) {
		return errors.New("datetime: the format isn't JSON")
	}
	if ic := set["icon"]; ic != "" {
		if _, ok := icons.ForApp(ic); !ok {
			return errors.New("logo: not a bundled icon")
		}
	}
	return nil
}

// POST /api/home/info {kind, settings}: a greeting, clock, logo or search
// (an info widget is added through POST /api/home/widgets with tile "info").
func (s *server) addHomeInfo(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	var b struct {
		Kind     string            `json:"kind"`
		Settings map[string]string `json:"settings"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	if !slices.Contains(store.InfoKinds, b.Kind) {
		writeError(w, http.StatusBadRequest, "kind: greeting, datetime, logo or search (widgets: POST /api/home/widgets)")
		return
	}
	if err := checkInfoSettings(b.Kind, b.Settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := ld.AddHomeInfo(ctx, store.HomeInfo{Kind: b.Kind, Settings: b.Settings})
	if err != nil {
		s.manualError(w, "add to the info strip", err)
		return
	}
	s.broker.PublishHome()
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/home/info/{id} {settings}
func (s *server) putHomeInfo(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	id, ok := homeItemID(w, r, "an info item")
	if !ok {
		return
	}
	var b struct {
		Settings map[string]string `json:"settings"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	infos, err := ld.HomeInfos(ctx)
	if err != nil {
		s.manualError(w, "save the info item", err)
		return
	}
	i := slices.IndexFunc(infos, func(h store.HomeInfo) bool { return h.ID == id })
	if i < 0 {
		writeError(w, http.StatusNotFound, "no such info item")
		return
	}
	if infos[i].Kind == "widget" {
		for k, v := range b.Settings {
			if k != "label" || len([]rune(v)) > 60 {
				writeError(w, http.StatusBadRequest, "an info widget takes a label of up to 60 characters; edit the rest in its widget")
				return
			}
		}
	} else if err := checkInfoSettings(infos[i].Kind, b.Settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := ld.UpdateHomeInfo(ctx, id, b.Settings); err != nil {
		s.manualError(w, "save the info item", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/info/{id}: an info widget's widget goes too.
func (s *server) deleteHomeInfo(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	id, ok := homeItemID(w, r, "an info item")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	wid, err := ld.DeleteHomeInfo(ctx, id)
	if err != nil {
		s.manualError(w, "remove the info item", err)
		return
	}
	if wid > 0 && s.widgets.Manager != nil {
		if err := s.widgets.Manager.Remove(ctx, wid); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.log.Warn("api: remove an info widget", "id", wid, "err", err)
		}
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/home/info-order {ids}
func (s *server) putHomeInfoOrder(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	var b struct {
		IDs []int64 `json:"ids"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := ld.SetHomeInfoOrder(ctx, b.IDs); err != nil {
		s.manualError(w, "order the info strip", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

func checkBookmarkIcon(w http.ResponseWriter, b store.HomeBookmark) bool {
	if b.Icon != "" {
		if _, ok := icons.ForApp(b.Icon); !ok {
			writeError(w, http.StatusBadRequest, "icon: not a bundled icon")
			return false
		}
	}
	return true
}

// POST /api/home/bookmarks {group, name, abbr, icon, url, description}
func (s *server) addHomeBookmark(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	var b store.HomeBookmark
	if !decodeStrict(w, r, &b) || !checkBookmarkIcon(w, b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := ld.AddHomeBookmark(ctx, b)
	if err != nil {
		s.manualError(w, "add the bookmark", err)
		return
	}
	s.broker.PublishHome()
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/home/bookmarks/{id}
func (s *server) putHomeBookmark(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	id, ok := homeItemID(w, r, "a bookmark")
	if !ok {
		return
	}
	var b store.HomeBookmark
	if !decodeStrict(w, r, &b) || !checkBookmarkIcon(w, b) {
		return
	}
	b.ID = id
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := ld.UpdateHomeBookmark(ctx, b); err != nil {
		s.manualError(w, "save the bookmark", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/bookmarks/{id}
func (s *server) deleteHomeBookmark(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	id, ok := homeItemID(w, r, "a bookmark")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := ld.DeleteHomeBookmark(ctx, id); err != nil {
		s.manualError(w, "remove the bookmark", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/home/bookmarks-order {ids}
func (s *server) putHomeBookmarkOrder(w http.ResponseWriter, r *http.Request) {
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	var b struct {
		IDs []int64 `json:"ids"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := ld.SetHomeBookmarkOrder(ctx, b.IDs); err != nil {
		s.manualError(w, "order the bookmarks", err)
		return
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}

// importBody is what the import's preview and apply take.
type importBody struct {
	Files homeimport.Files `json:"files"`
	homeimport.Options
}

// maxImport caps the import's request: four files of 1 MiB and their values.
const maxImport = 5 << 20

func readImport(w http.ResponseWriter, r *http.Request) (importBody, bool) {
	var b importBody
	data, err := readBody(w, r, maxImport)
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		err = dec.Decode(&b)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return b, false
	}
	return b, true
}

// homeExisting is what Home holds now, for the import.
func (s *server) homeExisting(ctx context.Context, hd HomeData) (homeimport.Existing, error) {
	ex := homeimport.Existing{}
	var err error
	if ex.Layout, err = s.layoutName(ctx); err != nil {
		return ex, err
	}
	in, _, err := s.homeInput(ctx, hd)
	if err != nil {
		return ex, err
	}
	stored, err := hd.HomeTiles(ctx)
	if err != nil {
		return ex, err
	}
	byKey := map[string]store.HomeTile{}
	for _, t := range stored {
		byKey[t.Key] = t
	}
	for _, t := range home.Build(in) {
		et := homeimport.Tile{Tile: t}
		if st, ok := byKey[t.Key]; ok {
			et.Stored = &st
		}
		ex.Tiles = append(ex.Tiles, et)
	}
	if ex.Groups, err = hd.HomeGroups(ctx); err != nil {
		return ex, err
	}
	look, err := hd.UISetting(ctx, home.SettingLook)
	if err != nil {
		return ex, err
	}
	ex.Look, ex.LookSet = home.ParseLook(look), look != ""
	if ld, ok := s.data.(HomeLayoutData); ok {
		if ex.Bookmarks, err = ld.HomeBookmarks(ctx); err != nil {
			return ex, err
		}
		if ex.Info, err = ld.HomeInfos(ctx); err != nil {
			return ex, err
		}
	}
	if m := s.widgets.Manager; m != nil {
		if ex.Widgets, err = m.List(ctx); err != nil {
			return ex, err
		}
		if m.Internet != nil {
			ex.Internet = m.Internet(ctx)
		}
	}
	if s.widgets.Lendables != nil {
		ex.Lendables, _ = s.widgets.Lendables(ctx)
	}
	return ex, nil
}

// POST /api/home/import/preview {files, vars}: what an import would do.
func (s *server) previewHomeImport(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	b, ok := readImport(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	ex, err := s.homeExisting(ctx, hd)
	if err != nil {
		s.manualError(w, "read Home", err)
		return
	}
	writeJSON(w, http.StatusOK, homeimport.Make(b.Files, b.Vars, ex))
}

// importTarget writes an import: the store and the widget manager.
type importTarget struct {
	HomeData
	HomeLayoutData
	m *widgets.Manager
}

func (t importTarget) AddWidget(ctx context.Context, c widgets.Config) (int64, error) {
	if t.m == nil {
		return 0, errors.New("widgets aren't available on this server")
	}
	return t.m.Add(ctx, c)
}

func (t importTarget) RemoveWidget(ctx context.Context, id int64) error {
	if t.m == nil {
		return nil
	}
	return t.m.Remove(ctx, id)
}

// POST /api/home/import {files, vars, overwrite, hide_others}: import.
func (s *server) applyHomeImport(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ld, ok := s.layoutData(w)
	if !ok {
		return
	}
	b, ok := readImport(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	ex, err := s.homeExisting(ctx, hd)
	if err != nil {
		s.manualError(w, "read Home", err)
		return
	}
	p := homeimport.Make(b.Files, b.Vars, ex)
	if len(p.Problems) > 0 && p.Counts == (homeimport.Counts{}) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "nothing could be read", "problems": p.Problems})
		return
	}
	if !s.versionFirst(ctx, w, "import") {
		return
	}
	res := homeimport.Apply(ctx, p, ex, b.Options, importTarget{HomeData: hd, HomeLayoutData: ld, m: s.widgets.Manager})
	s.log.Info("api: home imported from Homepage", "cards", res.Cards, "links", res.Links, "widgets", res.Widgets,
		"bookmarks", res.Bookmarks, "info", res.Info, "kept", res.Kept, "problems", len(res.Problems))
	s.broker.PublishHome()
	writeJSON(w, http.StatusOK, res)
}

// GET /api/home/export: Home as Homepage's four files (a zip), no secrets.
func (s *server) exportHome(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	in, st, err := s.homeInput(ctx, hd)
	if err != nil {
		s.manualError(w, "export Home", err)
		return
	}
	cards, err := s.homeCards(ctx, hd, home.Build(in), st, false)
	if err != nil {
		s.manualError(w, "export Home", err)
		return
	}
	ex := homeimport.ExportInput{}
	if ex.Groups, err = hd.HomeGroups(ctx); err != nil {
		s.manualError(w, "export Home", err)
		return
	}
	look, _ := hd.UISetting(ctx, home.SettingLook)
	ex.Look = home.ParseLook(look)
	if ld, ok := s.data.(HomeLayoutData); ok {
		ex.Bookmarks, _ = ld.HomeBookmarks(ctx)
		ex.Info, _ = ld.HomeInfos(ctx)
	}
	if m := s.widgets.Manager; m != nil {
		ex.Widgets, _ = m.List(ctx)
	}
	slices.SortStableFunc(cards, func(a, b HomeTileDTO) int { return a.Position - b.Position })
	groupPos := map[string]int{}
	for _, g := range ex.Groups {
		groupPos[g.Name] = g.Position
	}
	for _, c := range cards {
		if c.Hidden {
			continue
		}
		ex.Cards = append(ex.Cards, homeimport.ExportCard{Key: c.Key, Name: c.Name, Group: c.Category, URL: c.URL,
			Description: c.Description, Icon: bundledOf(c.IconChoice, c.App), Members: c.Members})
		if !slices.Contains(ex.Order, c.Category) {
			ex.Order = append(ex.Order, c.Category)
		}
	}
	for _, b := range ex.Bookmarks {
		if !slices.Contains(ex.Order, b.Group) {
			ex.Order = append(ex.Order, b.Group)
		}
	}
	// A section (decision 0082) is written when a group inside it is, even with no cards of its own.
	for _, g := range ex.Groups {
		if g.Parent != "" && slices.Contains(ex.Order, g.Name) && !slices.Contains(ex.Order, g.Parent) {
			ex.Order = append(ex.Order, g.Parent)
		}
	}
	slices.SortStableFunc(ex.Order, func(a, b string) int { return orderOf(groupPos, a) - orderOf(groupPos, b) })
	files, err := homeimport.Export(ex)
	if err != nil {
		s.manualError(w, "export Home", err)
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"services.yaml", "bookmarks.yaml", "widgets.yaml", "settings.yaml"} {
		f, err := zw.Create(name)
		if err == nil {
			_, err = f.Write(files[name])
		}
		if err != nil {
			s.manualError(w, "export Home", err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		s.manualError(w, "export Home", err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="rackward-home-homepage.zip"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func bundledOf(s ...string) string {
	for _, v := range s {
		if v != "" {
			if _, ok := icons.ForApp(v); ok {
				return v
			}
		}
	}
	return ""
}

func orderOf(pos map[string]int, name string) int {
	if p := pos[name]; p > 0 {
		return p
	}
	return 1_000_000
}
