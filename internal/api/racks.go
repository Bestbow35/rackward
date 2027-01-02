package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/Bestbow35/rackward/internal/store"
)

// RackData is what the rack endpoints need from the store (decision 0019).
type RackData interface {
	Racks(ctx context.Context) ([]store.Rack, error)
	NewRack(ctx context.Context, r store.Rack) (int64, error)
	UpdateRack(ctx context.Context, id int64, name string, units, width int, room *int64) error
	DeleteRack(ctx context.Context, id int64) error
	Rooms(ctx context.Context) ([]store.HomeRoom, error)
	AddRoom(ctx context.Context, name, group string) (int64, error)
	UpdateRoom(ctx context.Context, id int64, name, group string) error
	DeleteRoom(ctx context.Context, id int64) error
	AddRackItem(ctx context.Context, it store.RackItem) (int64, error)
	UpdateRackItem(ctx context.Context, id int64, it store.RackItem) error
	DeleteRackItem(ctx context.Context, id int64) error
	SwapRackItems(ctx context.Context, a, b int64) error
	LastRackUndo(ctx context.Context) (*store.RackUndo, error)
	UndoRack(ctx context.Context, id int64) (string, error)
	RackCables(ctx context.Context) ([]store.RackCable, error)
	AddRackCable(ctx context.Context, c store.RackCable) (int64, error)
	UpdateRackCable(ctx context.Context, id int64, l store.CableLook) error
	DeleteRackCable(ctx context.Context, id int64) error
	AddRackRoute(ctx context.Context, cs []store.RackCable) ([]int64, error)
	DeleteRackRoute(ctx context.Context, linkID string) (int64, error)
}

func (s *server) racks(w http.ResponseWriter) (RackData, bool) {
	m, ok := s.data.(RackData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't save racks")
	}
	return m, ok
}

// placedGear calls f for everything in the racks and rooms (decision 0215) with where it is: "rack-01 · U4",
// "Living room · TV stand".
func placedGear(racks []store.Rack, rooms []store.HomeRoom, f func(it store.RackItem, where string)) {
	for _, rk := range racks {
		for _, it := range rk.Items {
			f(it, rk.Name+" · "+rackSpot(rk, it))
		}
	}
	for _, rm := range rooms {
		for _, it := range rm.Items {
			f(it, rm.Where(it))
		}
	}
}

// racksAndRooms reads both.
func racksAndRooms(ctx context.Context, rd interface {
	Racks(ctx context.Context) ([]store.Rack, error)
	Rooms(ctx context.Context) ([]store.HomeRoom, error)
}) ([]store.Rack, []store.HomeRoom, error) {
	racks, err := rd.Racks(ctx)
	if err != nil {
		return nil, nil, err
	}
	rooms, err := rd.Rooms(ctx)
	return racks, rooms, err
}

// rackSpot is where an item is in short: its lowest unit, a box's holes, or its DIN rail.
func rackSpot(rk store.Rack, it store.RackItem) string { return rk.Spot(it) }

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}

type rackBody struct {
	Name  string `json:"name"`
	Units int    `json:"units"`
	Width int    `json:"width"` // 19 (default) or 10
	Form  string `json:"form"`  // "" (a rack), "box": a media box of Units holes, or "din": Units DIN rails; only when it is made
	// RoomID is the room it stands in: 0 = none, left out = as it was.
	RoomID *int64 `json:"room_id"`
}

func (b *rackBody) width() int {
	if b.Width == 0 {
		return 19
	}
	return b.Width
}

type rackItemBody struct {
	RackID   int64  `json:"rack_id"`
	RoomID   int64  `json:"room_id"` // in this room, instead of a rack (decision 0215)
	Spot     string `json:"spot"`    // where in the room
	Kind     string `json:"kind"`
	DeviceID string `json:"device_id"`
	Label    string `json:"label"`
	PanelID  string `json:"panel_id"`
	Model    string `json:"model"`
	Preset   string `json:"preset"`
	Ports    int    `json:"ports"`
	Position int    `json:"position"`
	Height   int    `json:"height"`
	ShelfID  int64  `json:"shelf_id"` // on this shelf: rack, position, height and side are the shelf's
	Slot     int    `json:"slot"`
	Side     string `json:"side"`   // front (default) or rear
	Depth    string `json:"depth"`  // full, half or "" = by kind
	Mount    string `json:"mount"`  // in a media box: "" flat or "upright" (decision 0154)
	Across   string `json:"across"` // in a media box: "left", "right" or "" the middle
	Cols     int    `json:"cols"`   // in a media box: thirds of the width, 1–3 (0 = two flat, one upright)
	Edge     string `json:"edge"`   // in a media box: where its ports face
	// Orientation only applies to items on a shelf in a rack measured in U.
	Orientation string `json:"orientation,omitempty"`
	// Gear is the exact model, Parts its add-ons (decision 0119).
	Gear  string            `json:"gear"`
	Parts map[string]string `json:"parts"`
}

func (b rackItemBody) item() store.RackItem {
	return store.RackItem{RackID: b.RackID, RoomID: b.RoomID, Spot: b.Spot, Kind: b.Kind, DeviceID: b.DeviceID, Label: b.Label, PanelID: b.PanelID, Model: b.Model,
		Preset: b.Preset, Ports: b.Ports, Position: b.Position, Height: b.Height,
		ShelfID: b.ShelfID, Slot: b.Slot, Side: b.Side, Depth: b.Depth, Orientation: b.Orientation,
		Mount: b.Mount, Across: b.Across, Cols: b.Cols, Edge: b.Edge, Gear: b.Gear, Parts: b.Parts}
}

// GET /api/racks → {racks: [{id, name, units, width, room_id?, items: [...]}], rooms: [{id, name, group?, items: [...]}], cables, undo: {id, what, at} | null, kinds, widths, colors, max_units}
func (s *server) rackList(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	racks, rooms, err := racksAndRooms(ctx, rd)
	if err != nil {
		s.manualError(w, "load racks", err)
		return
	}
	cables, err := rd.RackCables(ctx)
	if err != nil {
		s.manualError(w, "load rack cables", err)
		return
	}
	undo, err := rd.LastRackUndo(ctx)
	if err != nil {
		s.manualError(w, "load what can be undone", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"racks": racks, "rooms": rooms, "cables": cables, "undo": undo, "kinds": store.RackItemKinds,
		"widths": store.RackWidths, "colors": store.CableColors, "media": store.CableMedia, "max_units": store.MaxRackUnits})
}

// POST /api/racks {name, units, width, room_id?} or {name, units, form: "box" | "din", room_id?}
func (s *server) addRack(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	var b rackBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	rk := store.Rack{Name: b.Name, Units: b.Units, Width: b.width(), Form: b.Form}
	if b.RoomID != nil {
		rk.RoomID = *b.RoomID
	}
	id, err := rd.NewRack(ctx, rk)
	if err != nil {
		s.manualError(w, "add the rack", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/racks/{id} {name, units, width, room_id?}
func (s *server) putRack(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b rackBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.UpdateRack(ctx, id, b.Name, b.Units, b.width(), b.RoomID); err != nil {
		s.manualError(w, "save the rack", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

// DELETE /api/racks/{id}
func (s *server) deleteRack(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.DeleteRack(ctx, id); err != nil {
		s.manualError(w, "remove the rack", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type roomBody struct {
	Name  string `json:"name"`
	Group string `json:"group"`
}

// POST /api/rooms {name, group}
func (s *server) addRoom(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	var b roomBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := rd.AddRoom(ctx, b.Name, b.Group)
	if err != nil {
		s.manualError(w, "add the room", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/rooms/{id} {name, group}
func (s *server) putRoom(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b roomBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.UpdateRoom(ctx, id, b.Name, b.Group); err != nil {
		s.manualError(w, "save the room", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

// DELETE /api/rooms/{id}: with the gear in it. Cables from elsewhere stay and leave to its old name.
func (s *server) deleteRoom(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.DeleteRoom(ctx, id); err != nil {
		s.manualError(w, "remove the room", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/rack-items {rack_id | room_id + spot, kind, device_id?, label, panel_id?, model, preset, ports, position, height}
func (s *server) addRackItem(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	var b rackItemBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := rd.AddRackItem(ctx, b.item())
	if err != nil {
		s.manualError(w, "mount it", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/rack-items/{id} (same body as POST): move, resize, relabel, change
// what it is or which device it shows. Every field is replaced.
func (s *server) putRackItem(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b rackItemBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.UpdateRackItem(ctx, id, b.item()); err != nil {
		s.manualError(w, "save it", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

// POST /api/rack-items/{id}/swap {with}: the two items change places.
func (s *server) swapRackItems(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b struct {
		With int64 `json:"with"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.SwapRackItems(ctx, id, b.With); err != nil {
		s.manualError(w, "swap them", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/racks/undo {id}: undoes the last change, which must be the one GET /api/racks offered.
func (s *server) undoRack(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	var b struct {
		ID int64 `json:"id"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	what, err := rd.UndoRack(ctx, b.ID)
	if err != nil {
		s.manualError(w, "undo it", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"what": what})
}

// DELETE /api/rack-items/{id}
func (s *server) deleteRackItem(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.DeleteRackItem(ctx, id); err != nil {
		s.manualError(w, "unmount it", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/rack-cables {a_item, a_port, b_item?, b_port?, b_room?, exit?, color, label, media, speed_mbps, link_id}
// No b_item = the cable leaves the rack: to a room (b_room), or to what exit says.
func (s *server) addRackCable(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	var b struct {
		AItem     int64  `json:"a_item"`
		APort     string `json:"a_port"`
		BItem     int64  `json:"b_item"`
		BPort     string `json:"b_port"`
		BRoom     int64  `json:"b_room"`
		Exit      string `json:"exit"`
		Color     string `json:"color"`
		Label     string `json:"label"`
		Media     string `json:"media"`
		SpeedMbps int    `json:"speed_mbps"`
		LinkID    string `json:"link_id"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := rd.AddRackCable(ctx, store.RackCable{AItem: b.AItem, APort: b.APort, BItem: b.BItem, BPort: b.BPort, BRoom: b.BRoom, Exit: b.Exit,
		Color: b.Color, Label: b.Label, Media: b.Media, SpeedMbps: b.SpeedMbps, LinkID: b.LinkID})
	if err != nil {
		s.manualError(w, "add the cable", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/rack-cables/{id} {color, label, media, speed_mbps, exit, a_port?, b_port?, b_item? | b_room? | leaves?}
func (s *server) putRackCable(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var b store.CableLook
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.UpdateRackCable(ctx, id, b); err != nil {
		s.manualError(w, "save the cable", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

// DELETE /api/rack-cables/{id}
func (s *server) deleteRackCable(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := rd.DeleteRackCable(ctx, id); err != nil {
		s.manualError(w, "remove the cable", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/rack-routes {cables: [{a_item, a_port, b_item?, b_port?, exit?, color, media, speed_mbps, link_id}, ...]}:
// every cable of a route, all or none.
func (s *server) addRackRoute(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	var b struct {
		Cables []store.RackCable `json:"cables"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	for i := range b.Cables {
		b.Cables[i].ID = 0
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	ids, err := rd.AddRackRoute(ctx, b.Cables)
	if err != nil {
		s.manualError(w, "save the route", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string][]int64{"ids": ids})
}

// DELETE /api/rack-routes/{link}: back to the discovered link.
func (s *server) deleteRackRoute(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.racks(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	n, err := rd.DeleteRackRoute(ctx, r.PathValue("link"))
	if err != nil {
		s.manualError(w, "remove the route", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"removed": n})
}
