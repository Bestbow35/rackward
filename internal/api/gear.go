package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"

	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/store"
)

// GearData is the store slice for the user's own gear (decision 0119).
type GearData interface {
	CustomGearList(ctx context.Context) ([]store.CustomGear, error)
	SaveCustomGear(ctx context.Context, g store.CustomGear) error
	DeleteCustomGear(ctx context.Context, id string) error
}

// LoadOwnGear puts the user's own gear into the library: at the start, and
// after every change. One that no longer reads is left out, not fatal.
func LoadOwnGear(ctx context.Context, d GearData, lib *gear.Library) error {
	list, err := d.CustomGearList(ctx)
	if err != nil {
		return err
	}
	own := map[string]*gear.Gear{}
	for _, c := range list {
		if g, err := lib.ParseOwn(c.ID, c.Data); err == nil {
			own[c.ID] = g
		}
	}
	lib.SetOwn(own)
	return nil
}

// itemGear is a rack item's exact model and its parts: one device, one model, so
// a linked device's chosen model goes first (decision 0119). nil = it has none.
func (s *server) itemGear(ctx context.Context, it store.RackItem) (*gear.Gear, map[string]string) {
	if s.gear == nil || it.Gear == "" {
		return nil, nil
	}
	if fd, ok := s.data.(FaceplateData); ok && it.DeviceID != "" {
		if o, err := fd.FaceplateOverride(ctx, it.DeviceID); err == nil && o != nil && o.Model != "" {
			if g := s.gear.Get(o.Model); g != nil {
				return g, o.Parts
			}
		}
	}
	return s.gear.Get(it.Gear), it.Parts
}

// socketText names a port of a rack item's exact model as it is printed; "" =
// it has none, or it is a patch panel, whose ports have a front and a back.
func (s *server) socketText(ctx context.Context, it store.RackItem, port string) string {
	if it.Kind == "patch" {
		return ""
	}
	g, parts := s.itemGear(ctx, it)
	if g == nil {
		return ""
	}
	return s.gear.SocketText(g.ID, parts, port)
}

// GearRow is a model with its sockets placed, usual parts fitted.
type GearRow struct {
	*gear.Gear
	Faces gear.Faces `json:"faces"`
	Own   bool       `json:"own,omitempty"`
}

// PartRow is a part with its sockets placed.
type PartRow struct {
	*gear.Part
	Block *gear.Block `json:"block,omitempty"`
}

func (s *server) gearRow(g *gear.Gear, own bool) GearRow {
	c := *g
	c.Front, c.Rear, c.Side = nil, nil, nil // faces has them, placed
	if own {
		c.Front, c.Rear, c.Side = g.Front, g.Rear, g.Side // the form edits these
	}
	return GearRow{Gear: &c, Faces: s.gear.Place(g, nil), Own: own}
}

func (s *server) gearReady(w http.ResponseWriter) bool {
	if s.gear == nil {
		writeError(w, http.StatusServiceUnavailable, "the gear library is not available")
		return false
	}
	return true
}

// GET /api/gear → {gear: [GearRow], parts: [PartRow], categories}: the whole
// library, most common first. The browser keeps it and asks again with its ETag.
func (s *server) gearList(w http.ResponseWriter, r *http.Request) {
	if !s.gearReady(w) {
		return
	}
	rows := []GearRow{}
	for _, g := range s.gear.Own() {
		rows = append(rows, s.gearRow(g, true))
	}
	for _, g := range s.gear.Gear {
		rows = append(rows, s.gearRow(g, false))
	}
	last := func(n int) int { return cmp.Or(n, 1<<30) } // no rank: after the ranked ones
	slices.SortFunc(rows, func(a, b GearRow) int {
		return cmp.Or(cmp.Compare(last(a.Rank), last(b.Rank)), cmp.Compare(a.ID, b.ID))
	})
	parts := []PartRow{}
	for _, p := range s.gear.Parts {
		parts = append(parts, PartRow{Part: p, Block: s.gear.PartBlock(p.ID)})
	}
	slices.SortFunc(parts, func(a, b PartRow) int { return cmp.Compare(a.ID, b.ID) })
	b, err := json.Marshal(map[string]any{"gear": rows, "parts": parts, "categories": gear.Categories})
	if err != nil {
		s.log.Error("api: gear", "err", err)
		writeError(w, http.StatusInternalServerError, "could not list the gear library")
		return
	}
	sum := sha256.Sum256(b)
	tag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// GET /api/gear/nb/{slug}: a NetBox type as gear, its places not checked.
func (s *server) gearNetBox(w http.ResponseWriter, r *http.Request) {
	if !s.gearReady(w) || !s.faceplates(w) {
		return
	}
	g, err := gear.FromCatalog(s.fp.Catalog.BySlug(r.PathValue("slug")))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.gearRow(g, false))
}

// GET /api/gear/copy?id=: a model with its groups, to start the user's own from.
// The list leaves the groups of built-in models out.
func (s *server) gearCopy(w http.ResponseWriter, r *http.Request) {
	if !s.gearReady(w) {
		return
	}
	g := s.gear.Get(r.URL.Query().Get("id"))
	if g == nil {
		writeError(w, http.StatusNotFound, "no such model")
		return
	}
	writeJSON(w, http.StatusOK, s.gearRow(g, true))
}

// POST /api/gear/preview: the user's form, placed; 400 says what is wrong.
func (s *server) gearPreview(w http.ResponseWriter, r *http.Request) {
	if !s.gearReady(w) {
		return
	}
	b, err := readBody(w, r, 64<<10)
	if err == nil {
		var g *gear.Gear
		if g, err = s.gear.ParseOwn("my/preview", b); err == nil {
			writeJSON(w, http.StatusOK, s.gearRow(g, true))
			return
		}
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

var gearSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,59}$`)

func (s *server) ownGear(w http.ResponseWriter, r *http.Request) (GearData, string, bool) {
	d, ok := s.data.(GearData)
	if !s.gearReady(w) {
		return nil, "", false
	}
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't save gear")
		return nil, "", false
	}
	slug := r.PathValue("slug")
	if !gearSlug.MatchString(slug) {
		writeError(w, http.StatusBadRequest, "the id is lowercase letters, digits and dashes")
		return nil, "", false
	}
	return d, "my/" + slug, true
}

// PUT /api/gear/my/{slug}: add or change one of the user's own.
func (s *server) putGear(w http.ResponseWriter, r *http.Request) {
	d, id, ok := s.ownGear(w, r)
	if !ok {
		return
	}
	b, err := readBody(w, r, 64<<10)
	var g *gear.Gear
	if err == nil {
		g, err = s.gear.ParseOwn(id, b)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	data, err := json.Marshal(g)
	if err == nil {
		err = d.SaveCustomGear(ctx, store.CustomGear{ID: id, Data: data})
	}
	if err == nil {
		err = LoadOwnGear(ctx, d, s.gear)
	}
	if err != nil {
		s.manualError(w, "save your gear", err)
		return
	}
	writeJSON(w, http.StatusOK, s.gearRow(s.gear.Get(id), true))
}

// DELETE /api/gear/my/{slug}: 409 while a device still is this model.
func (s *server) deleteGear(w http.ResponseWriter, r *http.Request) {
	d, id, ok := s.ownGear(w, r)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	err := d.DeleteCustomGear(ctx, id)
	if err == nil {
		err = LoadOwnGear(ctx, d, s.gear)
	}
	if err != nil {
		s.manualError(w, "remove your gear", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
