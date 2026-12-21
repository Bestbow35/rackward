package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
)

// Layouts per screen (decision 0109). Every /api/home request takes
// ?layout=<slug> (default: the main layout), carried in its context
// (store.WithHomeLayout), so the store's Home reads and writes, Home as YAML
// and Arrange Home work on that layout. Homepage's import and export use the
// main layout only: Homepage has one.

// HomeLayoutStore is the slice of the store the layouts use.
type HomeLayoutStore interface {
	HomeLayouts(ctx context.Context) ([]store.HomeLayout, error)
	MainLayoutName(ctx context.Context) (string, error)
	AddHomeLayout(ctx context.Context, name string, keys []string) (store.HomeLayout, error)
	UpdateHomeLayout(ctx context.Context, l store.HomeLayout) error
	DeleteHomeLayout(ctx context.Context, id int64) error
	SetHomeLayoutOrder(ctx context.Context, ids []int64) error
}

// HomeLayoutDTO is a layout as Home lists it; the main one is first.
type HomeLayoutDTO struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	NewCards string `json:"new_cards,omitempty"` // "" for the main layout
}

// mainOnly are the Home routes that use the main layout whatever the request
// says: Homepage's files (one layout).
var mainOnly = []string{"/api/home/import", "/api/home/import/preview", "/api/home/export"}

// inLayout puts the request's layout in its context. An unknown layout is
// the main one for a read (a browser's choice may be gone) and an error for a
// change (it must not land on another layout).
func (s *server) inLayout(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.URL.Query().Get("layout")
		ls, ok := s.data.(HomeLayoutStore)
		if slug == "" || slug == store.MainLayoutSlug || !ok || strings.HasPrefix(r.URL.Path, "/api/home/layouts") {
			h(w, r)
			return
		}
		for _, p := range mainOnly {
			if r.URL.Path == p {
				h(w, r)
				return
			}
		}
		l, err := s.findLayout(r.Context(), ls, slug)
		switch {
		case err == nil:
			h(w, r.WithContext(store.WithHomeLayout(r.Context(), l.ID)))
		case errors.Is(err, store.ErrNotFound) && r.Method == http.MethodGet:
			h(w, r)
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "this layout was removed: open Home again")
		default:
			s.log.Error("api: home layout", "err", err)
			writeError(w, http.StatusInternalServerError, "could not read Home's layouts")
		}
	}
}

func (s *server) findLayout(ctx context.Context, ls HomeLayoutStore, slug string) (store.HomeLayout, error) {
	all, err := ls.HomeLayouts(ctx)
	if err != nil {
		return store.HomeLayout{}, err
	}
	for _, l := range all {
		if l.Slug == slug {
			return l, nil
		}
	}
	return store.HomeLayout{}, store.ErrNotFound
}

// homeLayouts fills Home's list of layouts and the one shown.
func (s *server) homeLayouts(ctx context.Context, out *HomeDTO) error {
	ls, ok := s.data.(HomeLayoutStore)
	if !ok {
		return nil
	}
	main, err := ls.MainLayoutName(ctx)
	if err != nil {
		return err
	}
	all, err := ls.HomeLayouts(ctx)
	if err != nil {
		return err
	}
	out.Layout = store.MainLayoutSlug
	out.Layouts = []HomeLayoutDTO{{Slug: store.MainLayoutSlug, Name: main}}
	for _, l := range all {
		out.Layouts = append(out.Layouts, HomeLayoutDTO{Slug: l.Slug, Name: l.Name, NewCards: l.NewCards})
		if l.ID == store.HomeLayoutOf(ctx) {
			out.Layout = l.Slug
		}
	}
	return nil
}

// layoutName is the name of the layout ctx is on, "" for the main one.
func (s *server) layoutName(ctx context.Context) (string, error) {
	id := store.HomeLayoutOf(ctx)
	ls, ok := s.data.(HomeLayoutStore)
	if id == 0 || !ok {
		return "", nil
	}
	all, err := ls.HomeLayouts(ctx)
	if err != nil {
		return "", err
	}
	for _, l := range all {
		if l.ID == id {
			return l.Name, nil
		}
	}
	return "", store.ErrNotFound
}

func (s *server) layoutStore(w http.ResponseWriter) (HomeLayoutStore, HomeData, bool) {
	ls, ok := s.data.(HomeLayoutStore)
	hd, ok2 := s.data.(HomeData)
	if !ok || !ok2 {
		writeError(w, http.StatusServiceUnavailable, "this store has no layouts")
	}
	return ls, hd, ok && ok2
}

type layoutBody struct {
	Name     string `json:"name"`
	NewCards string `json:"new_cards"`
	From     string `json:"from"` // the layout to copy: "" or "main" = the main one
}

func layoutError(s *server, w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": "))
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such layout")
	default:
		s.log.Error("api: "+what, "err", err)
		writeError(w, http.StatusInternalServerError, "could not "+what)
	}
}

// POST /api/home/layouts {name, from}: a new layout, a copy of `from`.
func (s *server) addHomeLayout(w http.ResponseWriter, r *http.Request) {
	ls, hd, ok := s.layoutStore(w)
	if !ok {
		return
	}
	var b layoutBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if b.From != "" && b.From != store.MainLayoutSlug {
		from, err := s.findLayout(ctx, ls, b.From)
		if err != nil {
			layoutError(s, w, err, "add the layout")
			return
		}
		ctx = store.WithHomeLayout(ctx, from.ID)
	}
	// Every card the layout shows now has a row in the copy, so a card
	// found later is told apart.
	in, _, err := s.homeInput(ctx, hd)
	if err != nil {
		layoutError(s, w, err, "add the layout")
		return
	}
	var keys []string
	for _, t := range home.Build(in) {
		keys = append(keys, t.Key)
	}
	l, err := ls.AddHomeLayout(ctx, b.Name, keys)
	if err != nil {
		layoutError(s, w, err, "add the layout")
		return
	}
	writeJSON(w, http.StatusCreated, HomeLayoutDTO{Slug: l.Slug, Name: l.Name, NewCards: l.NewCards})
}

// PUT /api/home/layouts/{slug} {name, new_cards}: rename it, or change what
// new cards do in it (the main layout: its name only).
func (s *server) putHomeLayout(w http.ResponseWriter, r *http.Request) {
	ls, _, ok := s.layoutStore(w)
	if !ok {
		return
	}
	var b layoutBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	l := store.HomeLayout{Name: b.Name, NewCards: b.NewCards}
	if slug := r.PathValue("slug"); slug != store.MainLayoutSlug {
		found, err := s.findLayout(ctx, ls, slug)
		if err != nil {
			layoutError(s, w, err, "change the layout")
			return
		}
		l.ID = found.ID
	}
	if err := ls.UpdateHomeLayout(ctx, l); err != nil {
		layoutError(s, w, err, "change the layout")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/home/layouts/{slug}: remove a layout, after saving a version
// (decision 0105), so it can come back.
func (s *server) deleteHomeLayout(w http.ResponseWriter, r *http.Request) {
	ls, _, ok := s.layoutStore(w)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	if slug == store.MainLayoutSlug {
		writeError(w, http.StatusBadRequest, "the main layout can't be removed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	l, err := s.findLayout(ctx, ls, slug)
	if err != nil {
		layoutError(s, w, err, "remove the layout")
		return
	}
	if !s.versionFirst(ctx, w, "layout") {
		return
	}
	if err := ls.DeleteHomeLayout(ctx, l.ID); err != nil {
		layoutError(s, w, err, "remove the layout")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/home/layouts-order {slugs}: the layouts' order (the main one stays first).
func (s *server) putHomeLayoutOrder(w http.ResponseWriter, r *http.Request) {
	ls, _, ok := s.layoutStore(w)
	if !ok {
		return
	}
	var b struct {
		Slugs []string `json:"slugs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	all, err := ls.HomeLayouts(ctx)
	if err != nil {
		layoutError(s, w, err, "order the layouts")
		return
	}
	var ids []int64
	for _, slug := range b.Slugs {
		for _, l := range all {
			if l.Slug == slug {
				ids = append(ids, l.ID)
			}
		}
	}
	if err := ls.SetHomeLayoutOrder(ctx, ids); err != nil {
		layoutError(s, w, err, "order the layouts")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
