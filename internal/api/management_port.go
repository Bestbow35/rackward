package api

import (
	"context"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

// managementJack accepts only a dedicated, unoccupied socket. A layout can
// borrow names or positions from a different model, but not a port's role.
func managementJack(fp *faceplate.Faceplate, interfaces []*model.Interface) *ManagementPortDTO {
	var port *ManagementPortDTO
	for _, group := range fp.Groups {
		for _, slot := range group.Ports {
			if !slot.MgmtOnly && !strings.HasPrefix(slot.Socket, "bmc") {
				continue
			}
			if port != nil || slot.Kind != string(model.IfRJ45) || slot.Pinned != "" || slot.Interface != "" {
				return nil
			}
			var name string
			switch {
			case fp.Source == faceplate.SourceGear && slot.Socket == "bmc":
				name = slot.Label
			case fp.Gear == "" && slot.Socket == "" && slot.MgmtOnly:
				name = slot.Name
			default:
				return nil
			}
			name = strings.TrimSpace(name)
			if name == "" {
				return nil
			}
			for _, x := range interfaces {
				if strings.EqualFold(x.Name, name) {
					return nil
				}
			}
			port = &ManagementPortDTO{PortDTO: PortDTO{
				InterfaceDTO: InterfaceDTO{Name: name, Display: name, Kind: model.IfRJ45, Source: fp.Source},
				Slot:         slot.Slot, Physical: true, Links: []DeviceLink{},
			}}
		}
	}
	return port
}

// A dedicated jack can identify a MAC-only link if it is the controller's
// only cable. Count all links, even if a map or device page hides some of them.
func (ix *index) controllerLinks(ctls map[string]*BMCHost) map[string]*diff.Link {
	single := func(e model.Endpoint) bool {
		x := ix.ifaces[e.DeviceID+"/"+e.Interface]
		return ix.devices[e.DeviceID] != nil && e.Bond == "" && (x == nil || x.Kind != model.IfBond && x.BondParent == "")
	}
	only := map[string]*diff.Link{}
	for i := range ix.st.Links {
		l := &ix.st.Links[i]
		for _, id := range []string{l.A.DeviceID, l.B.DeviceID} {
			h := ctls[id]
			if h == nil {
				continue
			}
			_, seen := only[id]
			only[id] = nil
			if seen || l.A.DeviceID == h.DeviceID || l.B.DeviceID == h.DeviceID || l.Source == model.LinkLACP {
				continue
			}
			if !single(l.A) || !single(l.B) {
				continue
			}
			only[id] = l
		}
	}
	for _, a := range ix.st.Associations() {
		delete(only, a.Client.DeviceID)
		delete(only, a.APID)
	}
	return only
}

// managementPort labels the controller ends in this response. Only /ports
// needs the chassis socket itself. Reuse its resolved faceplate, and resolve
// other hosts offline only if one of their cables is part of the response.
func (s *server) managementPort(ctx context.Context, ix *index, hosts map[string]*BMCRef, ctls map[string]*BMCHost, device string, face *faceplate.Faceplate) *ManagementPortDTO {
	if s.fp == nil || len(hosts) == 0 {
		return nil
	}
	only := ix.controllerLinks(ctls)
	ix.managementLabels = map[string]string{}
	var result *ManagementPortDTO
	for id, ref := range hosts {
		host, ctl := ix.devices[id], ix.devices[ref.DeviceID]
		h := ctls[ref.DeviceID]
		if h == nil || h.DeviceID != id || h.ItemID != 0 || ctls[id] != nil || hosts[ref.DeviceID] != nil ||
			host.Kind != model.KindServer || host.IsGuest() || ctl.IsGuest() {
			continue
		}
		switch ctl.Kind {
		case model.KindSwitch, model.KindAP, model.KindUnmanaged, model.KindRouter:
			continue
		}
		link := only[ctl.ID]
		own := device == id && face != nil
		fp := face
		if !own {
			if link == nil || device != "" && link.A.DeviceID != device && link.B.DeviceID != device {
				continue
			}
			if link.A.DeviceID == ctl.ID && link.A.Interface != "" || link.B.DeviceID == ctl.ID && link.B.Interface != "" {
				continue // the controller already reported its own port name
			}
			fp = s.fp.Resolve(ctx, fpDevice(host), liveInterfaces(ix, id), false)
		}
		port := managementJack(fp, ix.byDev[id])
		if port == nil {
			continue
		}
		if link != nil {
			ix.managementLabels[ctl.ID] = port.Name
		}
		if own {
			port.ControllerID = ctl.ID
			result = port
		}
	}
	if result != nil && only[result.ControllerID] != nil {
		result.Links = ix.deviceLinks(result.ControllerID)
		result.OperUp = result.Links[0].Status == diff.LinkUp
		result.SpeedMbps = result.Links[0].SpeedMbps
	}
	return result
}
