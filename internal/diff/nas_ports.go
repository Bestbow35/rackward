package diff

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// agedNASLink is an expired MAC-table inference on a confirmed NIC. Drop it
// without raising a link alarm only if this scan still sees the NAS up and
// the switch reporting carrier. A manual cable keeps the normal rules.
func (d *differ) agedNASLink(next *State, l model.Link) bool {
	if l.Source != model.LinkFDB || !d.full[l.A.DeviceID] || !d.full[l.B.DeviceID] {
		return false
	}
	nas, sw := l.B, l.A
	if len(next.NASPorts[nas.DeviceID]) == 0 {
		nas, sw = sw, nas
	}
	if len(next.NASPorts[nas.DeviceID]) == 0 || d.next[nas.DeviceID].Status != model.StatusUp {
		return false
	}
	seen := func(e model.Endpoint, accept func(model.Interface) bool) bool {
		return slices.ContainsFunc(next.Interfaces, func(i model.Interface) bool {
			return i.DeviceID == e.DeviceID && i.Name == e.Interface && accept(i)
		})
	}
	return seen(nas, func(i model.Interface) bool { return i.Source == model.SourceNASPort }) &&
		seen(sw, func(i model.Interface) bool { return i.Kind.IsPhysical() && i.OperUp })
}

// previousNAS is deliberately narrower than normal MAC matching. A client
// that was already folded into a NAS can reappear with its own historical
// ID when DSM fails. Only trust the same unique NIC on the same live FDB
// port. New clients, moves, conflicts and successful DSM scans take the
// normal path. The stored NAS remains stale until DSM itself answers.
func (d *differ) previousNAS(c *model.Device, old *Device, byID map[string]*Device) string {
	if len(d.o.Failed) == 0 || old == nil || old.Present || !old.Observed || old.SourceKind() != model.KindClient ||
		!c.Observed || c.Kind != model.KindClient || c.IsGuest() || len(c.MACs) != 1 || !model.UsableMAC(c.MACs[0]) ||
		!slices.Equal(c.MACs, old.MACs) {
		return ""
	}
	mac := c.MACs[0]
	var sw model.Endpoint
	for _, l := range d.res.Links {
		if l.A.DeviceID != c.ID && l.B.DeviceID != c.ID {
			continue
		}
		// The FDB collector puts the switch at A, its learned client at B.
		if sw.DeviceID != "" || l.Source != model.LinkFDB || l.B.DeviceID != c.ID ||
			l.B.Interface != "" || l.A.Interface == "" || l.A.Bond != "" || l.B.Bond != "" {
			return ""
		}
		sw = l.A
	}
	sw.DeviceID = d.mapping[sw.DeviceID]
	if sw.DeviceID == "" {
		return ""
	}
	for _, other := range d.res.Devices {
		if other.ID != c.ID && slices.Contains(other.MACs, mac) {
			return ""
		}
	}
	for _, i := range d.res.Interfaces {
		if i.DeviceID == c.ID && i.Kind == model.IfWireless {
			return ""
		}
	}
	var owner *model.Interface
	for i := range d.prev.Interfaces {
		p := &d.prev.Interfaces[i]
		if p.MAC != mac || p.DeviceID == old.ID {
			continue
		}
		if owner != nil || p.Kind != model.IfEthernet || p.Name == "" || p.BondParent != "" ||
			(p.Source != "synology" && p.Source != model.SourceNASPort) {
			return ""
		}
		owner = p
	}
	if owner == nil {
		return ""
	}
	nas := byID[owner.DeviceID]
	if nas == nil || !nas.Present || nas.Observed || nas.SourceKind() != model.KindNAS || nas.Source != "synology" ||
		d.claimed[nas.ID] || serialKey(nas.Serial) == "" || !slices.Contains(nas.MACs, mac) {
		return ""
	}
	src, _, ok := strings.Cut(nas.CorrelateID, "/")
	if !ok || !d.o.Failed[src] || !slices.Contains(nas.Sources, src) {
		return ""
	}
	jack := model.Endpoint{DeviceID: nas.ID, Interface: owner.Name}
	for _, l := range d.prev.Links {
		if l.Source == model.LinkFDB && l.Status == LinkUp && l.A == sw && l.B == jack && slices.Contains(l.Sources, src) {
			return nas.ID
		}
	}
	return ""
}
