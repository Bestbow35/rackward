package correlate

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A switch has a Wi-Fi device in its MAC table on the port that leads to its access
// point: that is no cable to it.
func TestNoCableToWiFiClient(t *testing.T) {
	const swMAC, apMAC, hostMAC, dockMAC = 1, 2, 5, 6
	// ctl is a controller with an access point, and "host" on its Wi-Fi if wifi.
	ctl := func(kind model.DeviceKind, wifi bool) *sb {
		b := snap("ctl", "unifi").dev(model.Device{Key: "ap", Name: "ap-01", Kind: model.KindAP, MACs: []string{mac(apMAC)}}).
			dev(model.Device{Key: "h", Name: "host", Kind: kind, Observed: true, MACs: []string{mac(hostMAC)}})
		if wifi {
			b.s.WiFi = []model.WiFiAP{{DeviceKey: "ap", Clients: []model.WiFiClient{{DeviceKey: "h", MAC: mac(hostMAC)}}}}
		}
		return b
	}
	sw := func(macs ...string) *sb {
		return snap("sw", "snmp").dev(model.Device{Key: "s", Name: "sw", Kind: model.KindSwitch, MACs: []string{mac(swMAC)}}).
			port("s", "p1", "", kind(model.IfEthernet)).fdb("s", "p1", macs...)
	}
	docked := snap("agent", "node").dev(model.Device{Key: "h", Name: "host", Kind: model.KindClient, MACs: []string{mac(hostMAC), mac(dockMAC)}})
	for _, tc := range []struct {
		name   string
		in     []*sb
		want   []string
		behind int
	}{
		{"on Wi-Fi", []*sb{sw(mac(hostMAC)), ctl(model.KindClient, true)}, nil, 1},
		{"not on Wi-Fi", []*sb{sw(mac(hostMAC)), ctl(model.KindClient, false)}, []string{"sw:p1-host:? fdb 50"}, 0},
		{"on Wi-Fi and docked: its wired card is on the port", []*sb{sw(mac(dockMAC)), ctl(model.KindClient, true), docked}, []string{"sw:p1-host:? fdb 50"}, 0},
		{"an access point on another one's Wi-Fi feeds the switch", []*sb{sw(mac(hostMAC)), ctl(model.KindAP, true)}, []string{"sw:p1-host:? fdb 50"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				r := run(t, tc.in...)
				got := linkStr(r)
				if !slices.Equal(got, tc.want) { // nil and empty are equal
					t.Errorf("links %q, want %q", got, tc.want)
				}
				if len(r.WiFiBehind) != tc.behind {
					t.Errorf("behind %+v, want %d", r.WiFiBehind, tc.behind)
				}
				slices.Reverse(tc.in)
			}
		})
	}
}

// Nor is it on a switch without a MAC table, or one added by hand, on that port; what isn't on Wi-Fi is.
func TestNoCableToWiFiClientBehindSwitch(t *testing.T) {
	onWiFi := clients("phone", "pc") // 0x41, 0x42
	onWiFi.dev(model.Device{Key: "ap", Kind: model.KindAP, Name: "ap", MACs: []string{mac(7)}})
	onWiFi.s.WiFi = []model.WiFiAP{{DeviceKey: "ap", Clients: []model.WiFiClient{{DeviceKey: "phone", MAC: mac(0x41)}}}}

	r := run(t, core("Port5").fdb("s", "Port5", mac(8), mac(0x41), mac(0x42)), easySmart("es", "wall", 8), onWiFi)
	wantLinks(t, r, "sw-core:Port5-wall:? fdb 50", "wall:?-pc:? fdb 50")

	man := manualSet([]model.Device{{ID: "dev_dumb", Kind: model.KindUnmanaged, Name: "dumb"}}, nil,
		model.Link{A: model.Endpoint{DeviceID: "dev_sw", Interface: "Port5"}, B: model.Endpoint{DeviceID: "dev_dumb"}, Source: model.LinkManual})
	man.CorrelateIDs["dev_sw"] = "sw/s"
	r = CorrelateWith([]*collector.Snapshot{core("Port5").fdb("s", "Port5", mac(0x41), mac(0x42)).s, onWiFi.s}, man)
	wantLinks(t, r, "sw-core:Port5-dumb:? manual 100", "dumb:?-pc:? fdb 50")
}
