// Wi-Fi connections (decision 0045): which access point a device is on, as the
// controller reports it or as someone said by hand (decision 0136). They aren't cables: never stored as links, counted as
// wires or alerted on, so a phone that roams changes nothing but this.
package api

import (
	"net/http"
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
	SignalDBm  int     `json:"signal_dbm,omitempty"` // as the access point hears the device; none = not measured
	Quality    string  `json:"quality,omitempty"`    // excellent | good | fair | weak | very weak
	TxMbps     float64 `json:"tx_mbps,omitempty"`
	RxMbps     float64 `json:"rx_mbps,omitempty"`
	Source     string  `json:"source"`
	// ReadAt is when the controller said so: older than the last scan when it
	// has stopped answering. By hand: when it was said.
	ReadAt time.Time `json:"read_at"`
	ByHand bool      `json:"by_hand,omitempty"`
}

// signalQuality words a signal with the floor plan's levels.
func signalQuality(dbm int) string {
	if dbm == 0 {
		return ""
	}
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
			TxMbps: c.TxMbps, RxMbps: c.RxMbps, Source: a.Source, ReadAt: a.ReadAt, ByHand: a.ByHand})
	}
	slices.SortStableFunc(out, func(a, b WirelessDTO) int {
		return strings.Compare(strings.ToLower(a.DeviceName), strings.ToLower(b.DeviceName))
	})
	return out
}

// PUT /api/devices/{id}/wifi {"ap_id": "dev_…"}: this device is on that access
// point's Wi-Fi (decision 0136).
func (s *server) putDeviceWiFi(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	var in struct {
		APID string `json:"ap_id"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.SetManualWiFi(ctx, r.PathValue("id"), in.APID); err != nil {
		s.manualError(w, "save the Wi-Fi connection", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/devices/{id}/wifi forgets what was said by hand.
func (s *server) deleteDeviceWiFi(w http.ResponseWriter, r *http.Request) {
	m, ok := s.manual(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := m.DeleteManualWiFi(ctx, r.PathValue("id")); err != nil {
		s.manualError(w, "remove the Wi-Fi connection", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
