package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// ManualData is what the manual-device, manual-link and suggestion
// endpoints need from the store (M8, decision 0017).
type ManualData interface {
	AddManualDevice(ctx context.Context, in store.ManualDevice) (string, error)
	UpdateManualDevice(ctx context.Context, id string, in store.ManualDevice) error
	RemoveDevice(ctx context.Context, id string) error
	SetSameDevice(ctx context.Context, id, found string) error
	RenameDevice(ctx context.Context, id, name string) error
	SetDeviceKind(ctx context.Context, id string, kind model.DeviceKind) error
	AddManualLink(ctx context.Context, a, b store.ManualLinkEnd, speedMbps ...int) (string, error)
	DeleteManualLink(ctx context.Context, id string) error
	SetManualWiFi(ctx context.Context, device, ap string) error
	DeleteManualWiFi(ctx context.Context, device string) error
	SetNASPorts(ctx context.Context, device, serial string, ports []model.NASPort) error
	Suggestions(ctx context.Context, all bool) ([]store.Suggestion, error)
	DismissSuggestion(ctx context.Context, id string, restore bool) error
	AcceptSuggestion(ctx context.Context, id string, in store.ManualDevice) (string, error)
}

func (s *server) manual(w http.ResponseWriter) (ManualData, bool) {
	m, ok := s.data.(ManualData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't save manual devices")
	}
	return m, ok
}

// manualError maps store errors to HTTP answers.
func (s *server) manualError(w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": "))
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrNotManual):
		writeError(w, http.StatusConflict, "found by a source: only devices and cables added by hand can be changed or removed")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), store.ErrConflict.Error()+": "))
	default:
		s.log.Error("api: "+what, "err", err)
		writeError(w, http.StatusInternalServerError, "could not "+what)
	}
}

// changed runs a cycle so manual changes (and the links they imply) show up.
func (s *server) changed() {
	if s.trigger != nil {
		s.trigger()
	}
}

func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
	b, err := readBody(w, r, 64<<10)
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		err = dec.Decode(v)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return false
	}
	return true
}

func manualCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), dbTimeout)
}

// PUT /api/devices/{id}/nas-ports replaces the confirmed cards, never the cables.
func (s *server) putNASPorts(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var in struct {
		Serial string          `json:"serial"`
		Ports  []model.NASPort `json:"ports"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.SetNASPorts(ctx, r.PathValue("id"), in.Serial, in.Ports); err != nil {
		s.manualError(w, "save the NAS ports", err)
		return
	}
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) moduleSockets(g *gear.Gear, parts map[string]string) map[string]bool {
	sockets := map[string]bool{}
	for _, port := range s.gear.Place(g, parts).All() {
		sockets[port.Key] = true
	}
	return sockets
}

// manualGear fills in what the exact model says: its ports with their kinds,
// and maker and model when the user typed none (decision 0119).
func (s *server) manualGear(w http.ResponseWriter, in *store.ManualDevice) bool {
	if in.Gear == "" {
		return true
	}
	if !s.gearReady(w) {
		return false
	}
	g := s.gear.Get(in.Gear)
	if g == nil {
		writeError(w, http.StatusBadRequest, "gear: no such model")
		return false
	}
	if err := s.gear.FitParts(in.Gear, in.Parts); err != nil {
		writeError(w, http.StatusBadRequest, "parts: "+err.Error())
		return false
	}
	in.Vendor, in.Model = cmp.Or(in.Vendor, g.Brand), cmp.Or(in.Model, g.Model)
	in.Ports, in.Kinds = 0, nil
	if p := s.gear.ByID(in.Gear, in.Parts); p != nil {
		in.Ports, in.Kinds = len(p.Kinds), p.Kinds
		if g.Mount == "din" && len(g.Slots) > 0 {
			in.ModuleSockets = s.moduleSockets(g, in.Parts)
		}
	}
	in.Gear = strings.TrimPrefix(in.Gear, "nb/") // a device's model is saved as the catalog's own slug, as before
	return true
}

// POST /api/devices {name, kind, vendor, model, mgmt_ip, ports, gear?, parts?}
func (s *server) addDevice(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var in store.ManualDevice
	if !decodeStrict(w, r, &in) {
		return
	}
	if !s.manualGear(w, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := m.AddManualDevice(ctx, in)
	if err != nil {
		s.manualError(w, "add the device", err)
		return
	}
	s.log.Info("device added by hand", "device", id, "name", in.Name, "kind", in.Kind)
	s.changed()
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

// putManual handles PUT /api/devices/{id} {"manual": {...}}.
func (s *server) putManual(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var in store.ManualDevice
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "manual: "+err.Error())
		return
	}
	if !s.manualGear(w, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.UpdateManualDevice(ctx, r.PathValue("id"), in); err != nil {
		s.manualError(w, "save the device", err)
		return
	}
	s.changed()
	writeJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
}

// putName handles PUT /api/devices/{id} {"name": "..."} for any device; "" or
// null goes back to the name its source reports (decision 0142).
func (s *server) putName(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var name string
	if err := json.Unmarshal(raw, &name); err != nil {
		writeError(w, http.StatusBadRequest, "name: must be text")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.RenameDevice(ctx, r.PathValue("id"), name); err != nil {
		s.manualError(w, "rename the device", err)
		return
	}
	s.changed()
	writeJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
}

// putSameAs handles PUT /api/devices/{id} {"same_as": "<device id>"}: a device
// added by hand is that one, which Rackward found; "" or null parts the two
// (decision 0217).
func (s *server) putSameAs(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var found string
	if err := json.Unmarshal(raw, &found); err != nil {
		writeError(w, http.StatusBadRequest, "same_as: must be a device's ID")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.SetSameDevice(ctx, r.PathValue("id"), found); err != nil {
		s.manualError(w, "join the two devices", err)
		return
	}
	s.changed()
	writeJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
}

// putKind handles PUT /api/devices/{id} {"kind": "router"} for a discovered
// device; "" or null goes back to the kind its source reports (decision 0209).
func (s *server) putKind(w http.ResponseWriter, r *http.Request, raw json.RawMessage) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var kind model.DeviceKind
	if err := json.Unmarshal(raw, &kind); err != nil {
		writeError(w, http.StatusBadRequest, "kind: must be text")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.SetDeviceKind(ctx, r.PathValue("id"), kind); err != nil {
		s.manualError(w, "change the device's type", err)
		return
	}
	s.changed()
	writeJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
}

// DELETE /api/devices/{id}: one added by hand, or one that is gone (decision 0162).
func (s *server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.RemoveDevice(ctx, r.PathValue("id")); err != nil {
		s.manualError(w, "remove the device", err)
		return
	}
	s.log.Info("device removed by hand", "device", r.PathValue("id"))
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/links {"a": {device_id, interface}, "b": {...}, "speed_mbps": 0}
func (s *server) addLink(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var in struct {
		A         store.ManualLinkEnd `json:"a"`
		B         store.ManualLinkEnd `json:"b"`
		SpeedMbps int                 `json:"speed_mbps"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := m.AddManualLink(ctx, in.A, in.B, in.SpeedMbps)
	if err != nil {
		s.manualError(w, "add the cable", err)
		return
	}
	s.log.Info("cable added by hand", "link", id)
	s.changed()
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

// DELETE /api/links/{id} (manual links only).
func (s *server) deleteLink(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.DeleteManualLink(ctx, r.PathValue("id")); err != nil {
		s.manualError(w, "remove the cable", err)
		return
	}
	s.log.Info("cable removed by hand", "link", r.PathValue("id"))
	s.changed()
	w.WriteHeader(http.StatusNoContent)
}

// SuggestedDevice is a device seen behind a suggested port.
type SuggestedDevice struct {
	ID   string           `json:"id"`
	Name string           `json:"name"`
	Kind model.DeviceKind `json:"kind"`
}

// SuggestionDTO is a possible unmanaged switch (GET /api/suggestions).
type SuggestionDTO struct {
	ID          string            `json:"id"`
	State       string            `json:"state"`
	Present     bool              `json:"present"`
	Switch      End               `json:"switch"` // the managed switch's port
	SwitchName  string            `json:"switch_name"`
	Devices     []SuggestedDevice `json:"devices"`
	Unknown     int               `json:"unknown"`
	MACs        []string          `json:"macs"`
	Evidence    string            `json:"evidence"`
	UnmanagedID string            `json:"unmanaged_device_id,omitempty"`
	FirstSeen   time.Time         `json:"first_seen"`
	LastSeen    time.Time         `json:"last_seen"`
	DecidedAt   *time.Time        `json:"decided_at,omitempty"`
}

// GET /api/suggestions?all=1 (default: the open ones).
func (s *server) suggestionList(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	list, err := m.Suggestions(ctx, r.URL.Query().Get("all") == "1")
	if err != nil {
		s.manualError(w, "read the suggestions", err)
		return
	}
	out := []SuggestionDTO{}
	for _, x := range list {
		d := ix.devices[x.DeviceID]
		if d == nil {
			continue
		}
		dto := SuggestionDTO{ID: x.ID, State: x.State, Present: x.Present, SwitchName: displayName(d),
			Switch: ix.end(model.Endpoint{DeviceID: x.DeviceID, Interface: x.Port}), Devices: []SuggestedDevice{},
			Unknown: x.Unknown, MACs: nonNil(x.MACs), Evidence: x.Evidence, UnmanagedID: x.UnmanagedID,
			FirstSeen: x.FirstSeen, LastSeen: x.LastSeen}
		if !x.DecidedAt.IsZero() {
			t := x.DecidedAt
			dto.DecidedAt = &t
		}
		for _, id := range x.Devices {
			if b := ix.devices[id]; b != nil {
				dto.Devices = append(dto.Devices, SuggestedDevice{ID: id, Name: displayName(b), Kind: b.Kind})
			}
		}
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": out})
}

// POST /api/suggestions/{id}/accept {"name": "…", "gear": "…"} → a manual unmanaged switch.
func (s *server) acceptSuggestion(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
		Gear string `json:"gear"`
	}
	if r.ContentLength != 0 && !decodeStrict(w, r, &in) {
		return
	}
	d := store.ManualDevice{Name: in.Name, Gear: in.Gear}
	if !s.manualGear(w, &d) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := m.AcceptSuggestion(ctx, r.PathValue("id"), d)
	if err != nil {
		s.manualError(w, "accept the suggestion", err)
		return
	}
	s.log.Info("suggestion accepted", "suggestion", r.PathValue("id"), "device", id)
	s.changed()
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

// POST /api/suggestions/{id}/dismiss and …/restore.
func (s *server) dismissSuggestion(restore bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := s.manual(w)
		if !ok {
			return
		}
		ctx, cancel := manualCtx(r)
		defer cancel()
		if err := m.DismissSuggestion(ctx, r.PathValue("id"), restore); err != nil {
			s.manualError(w, "change the suggestion", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
