package api

import (
	"net/netip"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// What CrowdSec blocks, on Exposure (decision 0211).

// BlockerDTO is one CrowdSec.
type BlockerDTO struct {
	model.Blocker
	DeviceName string       `json:"device_name,omitempty"`
	Blocked    []BlockedDTO `json:"blocked"`
}

// BlockedDTO is one blocked address. Own: it is the user's, so something of
// theirs is locked out.
type BlockedDTO struct {
	model.Blocked
	Own bool `json:"own,omitempty"`
	// WAN: it is the address the user's own internet connection has.
	WAN     bool        `json:"wan,omitempty"`
	Devices []DeviceRef `json:"devices,omitempty"` // at most maxBlockedDevices
	More    int         `json:"more,omitempty"`    // devices beyond those
}

const maxBlockedDevices = 5

// DeviceRef names a device.
type DeviceRef struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
}

func buildBlocked(st *diff.State, name func(string) string) []BlockerDTO {
	out := []BlockerDTO{}
	if len(st.Blockers) == 0 {
		return out
	}
	var wans []netip.Addr
	for _, r := range st.Routers {
		for _, n := range r.Networks {
			if a, err := netip.ParseAddr(n.Address); err == nil && n.Role == model.RoleWAN {
				wans = append(wans, a.Unmap())
			}
		}
	}
	owner := diff.Owner(st.Devices, st.Addresses)
	for _, b := range st.Blockers {
		d := BlockerDTO{Blocker: b, DeviceName: name(b.DeviceID), Blocked: []BlockedDTO{}}
		for _, x := range b.Blocked {
			e := BlockedDTO{Blocked: x, Own: x.Private()}
			if p, ok := x.Prefix(); ok {
				for _, a := range wans {
					e.WAN = e.WAN || p.Contains(a)
				}
				var ids []string
				if x.Scope == model.BlockIP {
					if id := owner(x.Value); id != "" {
						ids = []string{id}
					}
				} else {
					for i := range st.Devices {
						if a, err := netip.ParseAddr(st.Devices[i].MgmtIP); err == nil && st.Devices[i].Present && p.Contains(a.Unmap()) {
							ids = append(ids, st.Devices[i].ID)
						}
					}
				}
				for i, id := range ids {
					if i == maxBlockedDevices {
						e.More = len(ids) - i
						break
					}
					e.Devices = append(e.Devices, DeviceRef{DeviceID: id, DeviceName: name(id)})
				}
				e.Own = e.Own || e.WAN || len(ids) > 0
			}
			d.Blocked = append(d.Blocked, e)
		}
		out = append(out, d)
	}
	return out
}
