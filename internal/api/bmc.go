package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/store"
)

// BMCData is what the management-controller endpoints need from the store
// (decision 0019): which device is whose iLO / iDRAC / IPMI.
type BMCData interface {
	BMCs(ctx context.Context) ([]store.BMC, error)
	SetBMC(ctx context.Context, b store.BMC) error
	DeleteBMC(ctx context.Context, deviceID string) error
}

func (s *server) bmcData(w http.ResponseWriter) (BMCData, bool) {
	m, ok := s.data.(BMCData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't save management controllers")
	}
	return m, ok
}

// BMCRef is a host's management controller, on the host.
type BMCRef struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Vendor   string `json:"vendor,omitempty"`
	MgmtIP   string `json:"mgmt_ip,omitempty"`
	Status   string `json:"status"` // up | down | unknown | gone
}

// BMCHost is the machine a controller manages, on the controller: a device, or
// a rack item that isn't one (Name: its label or model; "" = draw its preset).
type BMCHost struct {
	DeviceID   string `json:"device_id,omitempty"`
	ItemID     int64  `json:"item_id,omitempty"`
	Name       string `json:"name"`
	Vendor     string `json:"vendor,omitempty"`
	ItemKind   string `json:"item_kind,omitempty"`
	ItemPreset string `json:"item_preset,omitempty"`
}

// bmcIndex: host device → its controller, and controller → its host.
func (s *server) bmcIndex(ctx context.Context, ix *index) (map[string]*BMCRef, map[string]*BMCHost) {
	hosts, ctls := map[string]*BMCRef{}, map[string]*BMCHost{}
	bd, ok := s.data.(BMCData)
	if !ok {
		return hosts, ctls
	}
	bs, err := bd.BMCs(ctx)
	if err != nil || len(bs) == 0 {
		return hosts, ctls
	}
	items := map[int64]store.RackItem{}
	if rd, ok := s.data.(RackData); ok && slices.ContainsFunc(bs, func(b store.BMC) bool { return b.HostItemID != 0 }) {
		if racks, rooms, err := racksAndRooms(ctx, rd); err == nil {
			placedGear(racks, rooms, func(it store.RackItem, _ string) { items[it.ID] = it })
		}
	}
	for _, b := range bs {
		c := ix.devices[b.DeviceID]
		if c == nil {
			continue
		}
		h := &BMCHost{DeviceID: b.HostDeviceID, ItemID: b.HostItemID}
		if d := ix.devices[b.HostDeviceID]; d != nil {
			h.Name, h.Vendor = displayName(d), d.Vendor
			cst := string(c.Status)
			if !c.Present {
				cst = "gone"
			}
			hosts[d.ID] = &BMCRef{DeviceID: c.ID, Name: displayName(c), Vendor: c.Vendor, MgmtIP: c.MgmtIP, Status: cst}
		} else if it, ok := items[b.HostItemID]; ok {
			h.Name = strings.TrimSpace(it.Label)
			if h.Name == "" {
				h.Name = strings.TrimSpace(it.Model)
			}
			h.Vendor, h.ItemKind, h.ItemPreset = it.Model, it.Kind, it.Preset
		} else {
			continue
		}
		ctls[c.ID] = h
	}
	return hosts, ctls
}

// GET /api/bmcs → {bmcs: [{device_id, host_device_id?, host_item_id?}]}
func (s *server) bmcList(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.bmcData(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	bs, err := bd.BMCs(ctx)
	if err != nil {
		s.log.Error("api: bmcs", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load management controllers")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bmcs": bs})
}

// PUT /api/bmcs/{device} {host_device_id | host_item_id}: the device is that host's controller.
func (s *server) putBMC(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.bmcData(w)
	if !ok {
		return
	}
	var b struct {
		HostDeviceID string `json:"host_device_id"`
		HostItemID   int64  `json:"host_item_id"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := bd.SetBMC(ctx, store.BMC{DeviceID: r.PathValue("device"), HostDeviceID: b.HostDeviceID, HostItemID: b.HostItemID}); err != nil {
		s.manualError(w, "save the management controller", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"device_id": r.PathValue("device")})
}

// DELETE /api/bmcs/{device}: the device isn't a management controller.
func (s *server) deleteBMC(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.bmcData(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := bd.DeleteBMC(ctx, r.PathValue("device")); err != nil {
		s.manualError(w, "remove the management controller", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
