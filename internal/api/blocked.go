package api

import (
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

// BlockedDTO is one blocked address, and whose it is when it is the user's.
type BlockedDTO struct {
	model.Blocked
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
	whose := diff.BlockedOwner(st)
	for _, b := range st.Blockers {
		d := BlockerDTO{Blocker: b, DeviceName: name(b.DeviceID), Blocked: []BlockedDTO{}}
		for i := range b.Blocked {
			e := BlockedDTO{Blocked: b.Blocked[i]}
			ids, wan := whose(&b.Blocked[i])
			e.WAN = wan
			for i, id := range ids {
				if i == maxBlockedDevices {
					e.More = len(ids) - i
					break
				}
				e.Devices = append(e.Devices, DeviceRef{DeviceID: id, DeviceName: name(id)})
			}
			d.Blocked = append(d.Blocked, e)
		}
		out = append(out, d)
	}
	return out
}
