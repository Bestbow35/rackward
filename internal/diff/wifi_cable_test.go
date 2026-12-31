package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A cable an earlier version drew to a device on Wi-Fi goes without a word, also when it
// already counts as down. One to a device that is unplugged still goes down.
func TestCableToWiFiClientGoesQuietly(t *testing.T) {
	const pc = "02:00:00:00:00:02"
	snaps := func(onPort, onWiFi bool) map[string]*collector.Snapshot {
		s := collector.NewSnapshot("u", "unifi")
		s.Devices = []model.Device{
			{Key: "sw", Kind: model.KindSwitch, Name: "sw-desk-01", MACs: []string{"02:00:00:00:00:01"}, Source: "unifi"},
			{Key: "ap", Kind: model.KindAP, Name: "ap-01", MACs: []string{"02:00:00:00:00:03"}, Source: "unifi"},
			{Key: "pc", Kind: model.KindServer, Name: "pc-01", MACs: []string{pc}, Source: "unifi"},
		}
		s.Interfaces = []model.Interface{{DeviceKey: "sw", Name: "Port 1", Kind: model.IfRJ45, OperUp: true, Source: "unifi"}}
		if onPort {
			s.FDB = []model.FDBEntry{{DeviceKey: "sw", Port: "Port 1", MAC: pc, Source: "unifi"}}
		}
		if onWiFi {
			s.WiFi = []model.WiFiAP{{DeviceKey: "ap", Clients: []model.WiFiClient{{DeviceKey: "pc", MAC: pc}}}}
		}
		return map[string]*collector.Snapshot{"u": s}
	}
	for _, down := range []bool{false, true} {
		w := newWorld(t)
		w.cycle(snaps(true, false)) // drawn, as before the rule
		if len(w.state.Links) != 1 {
			t.Fatalf("links = %+v", w.state.Links)
		}
		if down {
			w.cycle(snaps(false, false))
			want(t, w.cycle(snaps(false, false)), model.EventLinkDown)
		}
		for range 3 {
			want(t, w.cycle(snaps(true, true)))
			if len(w.state.Links) != 0 {
				t.Errorf("down %v: links = %+v", down, w.state.Links)
			}
		}
	}
}
