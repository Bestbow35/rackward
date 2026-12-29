package diff

import (
	"slices"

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
