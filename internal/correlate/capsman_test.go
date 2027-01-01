package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/mikrotik"
	"github.com/Bestbow35/rackward/internal/model"
)

// A CAP that is also a source of its own: one device, and what it says about itself wins over its CAPsMAN's view, whichever comes first
// (decision 0198). The Wi-Fi clients of the CAPsMAN's table stay on it.
func TestCAPMergesWithItsOwnSource(t *testing.T) {
	parse := func(name string, raw collector.Raw) *collector.Snapshot {
		s, err := mikrotik.Parse(name, "", raw)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for _, capsmanFirst := range []bool{true, false} {
		gw := parse("gw", collector.Raw{
			"system/identity.json":    []byte(`{"name": "gw-01"}`),
			"system/routerboard.json": []byte(`{"model": "RB3011UiAS", "serial-number": "SN-GW-1"}`),
			"interface.json":          []byte(`[{"name": "ether1", "type": "ether", "mac-address": "02:00:00:00:70:01", "running": "true"}]`),
			"interface/wifi.json":     []byte(`[{"name": "cap-wifi1", "radio-mac": "02:00:00:00:71:03", "cap": "ap-01@02:00:00:00:71:02%*c", "channel.band": "5ghz-ax"}]`),
			"interface/wifi/capsman/remote-cap.json": []byte(`[{"address": "02:00:00:00:71:02%bridge", "base-mac": "02:00:00:00:71:01",
				"board-name": "cAPGi-5HaxD2HaxD", "identity": "ap-01", "serial": "SN-CAP-1", "state": "Lost", "version": "7.20"}]`),
			"interface/wifi/registration-table.json": []byte(`[{"interface": "cap-wifi1", "mac-address": "02:00:00:00:72:01", "signal": "-50"}]`),
		})
		own := parse("own", collector.Raw{
			"system/identity.json":    []byte(`{"name": "ap-01"}`),
			"system/resource.json":    []byte(`{"version": "7.25.3 (stable)"}`),
			"system/routerboard.json": []byte(`{"model": "cAPGi-5HaxD2HaxD", "serial-number": "SN-CAP-1"}`),
			"interface.json":          []byte(`[{"name": "ether1", "type": "ether", "mac-address": "02:00:00:00:71:01", "running": "true"}]`),
		})
		snaps := []*collector.Snapshot{own, gw}
		if capsmanFirst {
			snaps = []*collector.Snapshot{gw, own}
		}
		r := Correlate(snaps)
		var caps []model.Device
		for _, d := range r.Devices {
			if d.Serial == "SN-CAP-1" {
				caps = append(caps, d)
			}
		}
		if len(caps) != 1 {
			t.Fatalf("capsman first %v: the CAP is %d devices: %+v", capsmanFirst, len(caps), caps)
		}
		if d := caps[0]; d.ID != "own/self" || d.Status != model.StatusUp || d.OSVersion != "7.25.3" || d.Observed || len(d.Sources) != 2 {
			t.Errorf("capsman first %v: the CAP = %+v", capsmanFirst, d)
		}
		if len(r.WiFi) != 1 || r.WiFi[0].DeviceID != "own/self" || len(r.WiFi[0].Clients) != 1 {
			t.Errorf("capsman first %v: Wi-Fi = %+v", capsmanFirst, r.WiFi)
		}
	}
}
