package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/Bestbow35/rackward/internal/floorplan"
	"github.com/Bestbow35/rackward/internal/store"
)

// Floor plans, wall jacks and Wi-Fi coverage (M23, decision 0038).

// FloorData is what the floor plan endpoints need from the store.
type FloorData interface {
	Floors(ctx context.Context) ([]store.Floor, error)
	AddFloor(ctx context.Context, name string, w, h float64) (int64, error)
	UpdateFloor(ctx context.Context, id int64, e store.FloorEdit) error
	ScaleFloor(ctx context.Context, id int64, factor float64) error
	DeleteFloor(ctx context.Context, id int64) error
	SetFloorImage(ctx context.Context, id int64, data []byte) error
	FloorImage(ctx context.Context, id int64) ([]byte, string, string, error)
	AddFloorItem(ctx context.Context, it store.FloorItem) (int64, error)
	UpdateFloorItem(ctx context.Context, id int64, it store.FloorItem) error
	DeleteFloorItem(ctx context.Context, id int64) error
	SetJackPort(ctx context.Context, item int64, port int, w store.JackWire) error
}

func (s *server) floors(w http.ResponseWriter) (FloorData, bool) {
	f, ok := s.data.(FloorData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't save floor plans")
	}
	return f, ok
}

// floorInput gathers what the floor plans are read against.
func (s *server) floorInput(ctx context.Context, fd FloorData) (floorplan.Input, error) {
	var in floorplan.Input
	var err error
	if in.Floors, err = fd.Floors(ctx); err != nil {
		return in, fmt.Errorf("load floors: %w", err)
	}
	if rd, ok := s.data.(RackData); ok {
		if in.Racks, in.Rooms, err = racksAndRooms(ctx, rd); err != nil {
			return in, fmt.Errorf("load racks: %w", err)
		}
		if in.Cables, err = rd.RackCables(ctx); err != nil {
			return in, fmt.Errorf("load rack cables: %w", err)
		}
	}
	if bd, ok := s.data.(BMCData); ok {
		if in.BMCs, err = bd.BMCs(ctx); err != nil {
			return in, fmt.Errorf("load controllers: %w", err)
		}
	}
	if in.State, err = s.data.LoadState(ctx); err != nil {
		return in, fmt.Errorf("load state: %w", err)
	}
	in.Socket = func(it store.RackItem, port string) string { return s.socketText(ctx, it, port) }
	return in, nil
}

// GET /api/floors → {floors, traces, coverage, …the vocabulary}
func (s *server) floorList(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	in, err := s.floorInput(ctx, fd)
	if err != nil {
		s.manualError(w, "load the floor plans", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"floors":        in.Floors,
		"traces":        floorplan.Traces(in),
		"coverage":      floorplan.Coverages(in),
		"kinds":         store.FloorItemKinds,
		"icons":         store.FloorIcons,
		"materials":     store.WallMaterials,
		"wall_loss_db":  floorplan.WallLossDB,
		"band_mhz":      floorplan.BandMHz,
		"levels":        floorplan.Levels,
		"client_tx_dbm": floorplan.ClientTxDBm,
		"max_image":     store.MaxFloorImage,
		"max_m":         store.MaxFloorM,
		"max_ports":     store.MaxJackPorts,
	})
}

type floorBody struct {
	Name    string  `json:"name"`
	WidthM  float64 `json:"width_m"`
	HeightM float64 `json:"height_m"`
}

// POST /api/floors {name, width_m, height_m}
func (s *server) addFloor(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	var b floorBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := fd.AddFloor(ctx, b.Name, b.WidthM, b.HeightM)
	if err != nil {
		s.manualError(w, "add the floor", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/floors/{id} {name, width_m, height_m, drawing?}: a drawing of up
// to 2000 walls needs more than the usual 64 KB body.
func (s *server) putFloor(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	body, err := readBody(w, r, 2<<20)
	var e store.FloorEdit
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		err = dec.Decode(&e)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.UpdateFloor(ctx, id, e); err != nil {
		s.manualError(w, "save the floor", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/floors/{id}/scale {factor}: the plan is at the wrong scale.
func (s *server) scaleFloor(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		Factor float64 `json:"factor"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.ScaleFloor(ctx, id, b.Factor); err != nil {
		s.manualError(w, "rescale the floor", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/floors/{id}
func (s *server) deleteFloor(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.DeleteFloor(ctx, id); err != nil {
		s.manualError(w, "remove the floor", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/floors/{id}/image (the image's bytes: PNG, JPEG, GIF or WebP)
func (s *server) putFloorImage(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	data, err := readBody(w, r, store.MaxFloorImage+1)
	if err != nil || len(data) > store.MaxFloorImage {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("a floor plan image can be up to %d MB", store.MaxFloorImage>>20))
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.SetFloorImage(ctx, id, data); err != nil {
		s.manualError(w, "keep the image", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/floors/{id}/image
func (s *server) deleteFloorImage(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.SetFloorImage(ctx, id, nil); err != nil {
		s.manualError(w, "remove the image", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/floors/{id}/image: only a raster type its bytes confirm, never
// HTML or SVG on Rackward's origin.
func (s *server) floorImage(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	data, typ, sha, err := fd.FloorImage(ctx, id)
	if err != nil {
		s.manualError(w, "load the image", err)
		return
	}
	if t, err := store.FloorImageType(data); err != nil || t != typ {
		writeError(w, http.StatusInternalServerError, "the stored image isn't a picture")
		return
	}
	h := w.Header()
	etag := `"` + sha + `"`
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", typ)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

type floorItemBody struct {
	FloorID    int64   `json:"floor_id"`
	Kind       string  `json:"kind"`
	DeviceID   string  `json:"device_id"`
	RackID     int64   `json:"rack_id"`
	RackItemID int64   `json:"rack_item_id"`
	Label      string  `json:"label"`
	Icon       string  `json:"icon"`
	Ports      int     `json:"ports"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
}

func (b floorItemBody) item() store.FloorItem {
	return store.FloorItem{FloorID: b.FloorID, Kind: b.Kind, DeviceID: b.DeviceID, RackID: b.RackID, RackItemID: b.RackItemID,
		Label: b.Label, Icon: b.Icon, Ports: b.Ports, X: b.X, Y: b.Y}
}

// POST /api/floor-items {floor_id, kind, device_id|rack_id|rack_item_id, label, icon, ports, x, y}
func (s *server) addFloorItem(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	var b floorItemBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := fd.AddFloorItem(ctx, b.item())
	if err != nil {
		s.manualError(w, "place it", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/floor-items/{id} (every field, as POST)
func (s *server) putFloorItem(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b floorItemBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.UpdateFloorItem(ctx, id, b.item()); err != nil {
		s.manualError(w, "save it", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/floor-items/{id}
func (s *server) deleteFloorItem(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.DeleteFloorItem(ctx, id); err != nil {
		s.manualError(w, "remove it", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/floor-items/{id}/ports/{port} {label, rack_item + rack_port | device_id + iface | neither}
// → the port's trace after the change.
func (s *server) putJackPort(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.floors(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	port, err := strconv.Atoi(r.PathValue("port"))
	if err != nil || port < 1 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var b store.JackWire
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := fd.SetJackPort(ctx, id, port, b); err != nil {
		s.manualError(w, "wire the jack", err)
		return
	}
	in, err := s.floorInput(ctx, fd)
	if err != nil {
		s.manualError(w, "trace the jack", err)
		return
	}
	for _, tr := range floorplan.Traces(in) {
		if tr.JackID == id && tr.Port == port {
			writeJSON(w, http.StatusOK, tr)
			return
		}
	}
	s.manualError(w, "trace the jack", errors.New("the jack's trace is missing"))
}

// jacksAt maps "device/interface" to the wall jacks wired to it ("" map when
// the store has no floor plans).
func (s *server) jacksAt(ctx context.Context) map[string][]floorplan.JackRef {
	fd, ok := s.data.(FloorData)
	if !ok {
		return nil
	}
	in, err := s.floorInput(ctx, fd)
	if err != nil {
		s.log.Warn("api: wall jacks", "err", err)
		return nil
	}
	return floorplan.JacksAt(in, floorplan.Traces(in))
}
