package api

import (
	"context"
	"net/http"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/exposure"
	"github.com/Bestbow35/rackward/internal/model"
)

// Private networks over the internet (decision 0178): the machines of Headscale and NetBird (0179).

var privateNetLabels = map[string]string{"headscale": "Headscale", "netbird": "NetBird", "demo": "Headscale (demo)"}

// PrivateNetDTO is a private network with the known device behind each machine.
type PrivateNetDTO struct {
	model.PrivateNet
	KindLabel  string          `json:"kind_label"`
	DeviceName string          `json:"device_name,omitempty"`
	Machines   []NetMachineDTO `json:"machines"`
}

// NetMachineDTO is one machine.
type NetMachineDTO struct {
	model.NetMachine
	DeviceName string `json:"device_name,omitempty"`
}

// NodeNet says that a device on the map is in a private network too.
type NodeNet struct {
	Source  string `json:"source"`
	Address string `json:"address,omitempty"`
	Online  bool   `json:"online"`
}

// PrivateRouteDTO is a network, or the internet, that a private network's
// machines may use through one of them.
type PrivateRouteDTO struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Source     string `json:"source"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
}

// GET /api/private-nets[?device=<id>]: with a device, the networks it is the
// server of, whole, and those it is a machine of, with that machine only.
func (s *server) privateNets(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		s.log.Error("api: private networks", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the private networks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"private_nets": buildPrivateNets(st, r.URL.Query().Get("device"))})
}

func buildPrivateNets(st *diff.State, device string) []PrivateNetDTO {
	ix := newIndex(st)
	name := func(id string) string {
		if d := ix.devices[id]; d != nil {
			return ix.deviceDTO(d).Name
		}
		return ""
	}
	out := []PrivateNetDTO{}
	for _, p := range st.PrivateNets {
		d := PrivateNetDTO{PrivateNet: p, KindLabel: privateNetLabels[p.Kind], DeviceName: name(p.DeviceID), Machines: []NetMachineDTO{}}
		if d.KindLabel == "" {
			d.KindLabel = p.Kind
		}
		for _, m := range p.Machines {
			if device == "" || p.DeviceID == device || m.DeviceID == device {
				d.Machines = append(d.Machines, NetMachineDTO{NetMachine: m, DeviceName: name(m.DeviceID)})
			}
		}
		if device == "" || p.DeviceID == device || len(d.Machines) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// nodeNets is which devices are in a private network, for the map.
func nodeNets(st *diff.State) map[string]*NodeNet {
	out := map[string]*NodeNet{}
	for _, p := range st.PrivateNets {
		for _, m := range p.Machines {
			if m.DeviceID == "" || out[m.DeviceID] != nil && (out[m.DeviceID].Online || !m.Online) {
				continue
			}
			n := &NodeNet{Source: p.Source, Online: m.Online}
			if len(m.Addresses) > 0 {
				n.Address = m.Addresses[0]
			}
			out[m.DeviceID] = n
		}
	}
	return out
}

func privateRoutes(st *diff.State, name func(string) string) []PrivateRouteDTO {
	out := []PrivateRouteDTO{}
	for _, it := range exposure.Private(st.PrivateNets) {
		out = append(out, PrivateRouteDTO{Key: it.Key, Label: it.Label, Source: it.Source, DeviceID: it.RouterID, DeviceName: name(it.RouterID)})
	}
	return out
}
