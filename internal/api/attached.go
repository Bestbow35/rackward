// What a device is plugged into over USB, as a source reports it. Like Wi-Fi
// (wireless.go) it isn't a cable: never a link, counted as a wire or exported.
package api

import (
	"slices"
	"strings"
)

// AttachedDTO is one device and the machine it is plugged into.
type AttachedDTO struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	HostID     string `json:"host_id"`
	HostName   string `json:"host_name"`
	Type       string `json:"type"` // usb
}

// attached lists the USB connections keep accepts, by device name. A machine
// that no longer exists, or is a guest (not on the map), counts as none.
func (ix *index) attached(keep func(hostID, deviceID string) bool) []AttachedDTO {
	out := []AttachedDTO{}
	for i := range ix.st.Devices {
		d := &ix.st.Devices[i]
		h := ix.devices[d.AttachedID]
		if h == nil || h.IsGuest() || !keep(h.ID, d.ID) {
			continue
		}
		out = append(out, AttachedDTO{DeviceID: d.ID, DeviceName: displayName(d), HostID: h.ID, HostName: displayName(h), Type: "usb"})
	}
	slices.SortStableFunc(out, func(a, b AttachedDTO) int {
		return strings.Compare(strings.ToLower(a.DeviceName), strings.ToLower(b.DeviceName))
	})
	return out
}
