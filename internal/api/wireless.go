// Wi-Fi connections (decision 0045): which access point a device is on, as the
// controller reports it. They aren't cables: never stored as links, counted as
// wires or alerted on, so a phone that roams changes nothing but this.
package api

import (
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/floorplan"
)

// WirelessDTO is one device's connection to its access point.
type WirelessDTO struct {
	APID       string  `json:"ap_id"`
	APName     string  `json:"ap_name"`
	DeviceID   string  `json:"device_id"`
	DeviceName string  `json:"device_name"`
	Band       string  `json:"band,omitempty"` // 2.4 | 5 | 6
	Channel    int     `json:"channel,omitempty"`
	SignalDBm  int     `json:"signal_dbm"` // as the access point hears the device
	Quality    string  `json:"quality"`    // excellent | good | fair | weak | very weak
	TxMbps     float64 `json:"tx_mbps,omitempty"`
	RxMbps     float64 `json:"rx_mbps,omitempty"`
	Source     string  `json:"source"`
	// ReadAt is when the controller said so: older than the last scan when it
	// has stopped answering.
	ReadAt time.Time `json:"read_at"`
}

// signalQuality words a signal with the floor plan's levels.
func signalQuality(dbm int) string {
	for _, l := range floorplan.Levels {
		if float64(dbm) >= l.MinDBm {
			return l.Name
		}
	}
	return "very weak"
}

// wireless lists the Wi-Fi connections keep accepts, by device name.
func (ix *index) wireless(keep func(apID, deviceID string) bool) []WirelessDTO {
	out := []WirelessDTO{}
	for _, a := range ix.st.Associations() {
		ap, d := ix.devices[a.APID], ix.devices[a.Client.DeviceID]
		if ap == nil || d == nil || !keep(ap.ID, d.ID) {
			continue
		}
		c := a.Client
		out = append(out, WirelessDTO{APID: ap.ID, APName: displayName(ap), DeviceID: d.ID, DeviceName: displayName(d),
			Band: c.Band, Channel: c.Channel, SignalDBm: c.SignalDBm, Quality: signalQuality(c.SignalDBm),
			TxMbps: c.TxMbps, RxMbps: c.RxMbps, Source: a.Source, ReadAt: a.ReadAt})
	}
	slices.SortStableFunc(out, func(a, b WirelessDTO) int {
		return strings.Compare(strings.ToLower(a.DeviceName), strings.ToLower(b.DeviceName))
	})
	return out
}
