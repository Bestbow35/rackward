package unifi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// M23: every AP's radios and the wireless clients on it, from the scrubbed
// lab capture.
func TestParseWiFi(t *testing.T) {
	snap, err := Parse("unifi", load(t))
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, d := range snap.Devices {
		keys[d.Key] = true
	}
	if len(snap.WiFi) != 3 {
		t.Fatalf("wifi APs = %d, want 3", len(snap.WiFi))
	}
	clients, bands := 0, map[string]int{}
	for _, ap := range snap.WiFi {
		if !keys[ap.DeviceKey] || ap.Source != "unifi" {
			t.Errorf("AP %s: unknown device or source %q", ap.DeviceKey, ap.Source)
		}
		if len(ap.Radios) < 2 { // 2.4 + 5 GHz; one model also has 6 GHz
			t.Errorf("AP %s: radios %+v", ap.DeviceKey, ap.Radios)
		}
		for _, r := range ap.Radios {
			bands[r.Band]++
			// Running channel and power win over "auto" settings.
			if r.Channel == 0 || r.TxPowerDBm == nil || *r.TxPowerDBm < 5 || *r.TxPowerDBm > 30 || r.AntennaGainDBi == nil {
				t.Errorf("AP %s radio %s: %+v", ap.DeviceKey, r.Band, r)
			}
		}
		for _, c := range ap.Clients {
			clients++
			if c.SignalDBm >= 0 || c.SignalDBm < -100 || c.Band == "" || c.MAC == "" {
				t.Errorf("client %+v", c)
			}
			if !keys[c.DeviceKey] {
				t.Errorf("client %s: no device %q in the snapshot", c.MAC, c.DeviceKey)
			}
		}
	}
	if bands[model.Band24] != 3 || bands[model.Band5] != 3 || bands[model.Band6] != 1 {
		t.Errorf("bands = %v", bands)
	}
	// Every wireless client with an AP and a signal is on one.
	var sta Clients
	if err := json.Unmarshal(load(t)[FileClients], &sta); err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, c := range sta.Data {
		if _, ok := rawNum(c.Signal); ok && !c.IsWired && c.ApMAC != "" {
			want++
		}
	}
	if want == 0 || clients != want {
		t.Errorf("wireless clients on APs = %d, want %d", clients, want)
	}
}

// Radio settings "auto" fall back to what the radio runs; with neither, its
// maximum. Unknown radios are skipped; a client on an AP nobody lists is too.
func TestParseWiFiEdges(t *testing.T) {
	raw := collector.Raw{
		FileDevices: []byte(`{"meta":{"rc":"ok"},"data":[{"mac":"02:00:00:00:01:01","type":"uap","state":1,
			"radio_table":[{"radio":"ng","channel":"auto","tx_power":null,"max_txpower":22,"antenna_gain":3},{"radio":"xx"}],
			"radio_table_stats":[{"radio":"na","channel":44,"tx_power":"23","num_sta":1,"cu_total":5}]}]}`),
		FileClients: []byte(`{"meta":{"rc":"ok"},"data":[
			{"mac":"02:00:00:00:02:01","ap_mac":"02:00:00:00:01:01","signal":-61,"noise":-96,"radio":"na","channel":44,"tx_rate":433300,"satisfaction":97},
			{"mac":"02:00:00:00:02:02","ap_mac":"02:00:00:00:01:99","signal":-50,"radio":"ng"},
			{"mac":"02:00:00:00:02:03","ap_mac":"02:00:00:00:01:01","radio":"ng"},
			{"mac":"02:00:00:00:02:04","ap_mac":"02:00:00:00:01:01","signal":-70,"channel":6},
			{"mac":"02:00:00:00:02:05","is_wired":true,"sw_mac":"02:00:00:00:01:01","sw_port":1}]}`),
	}
	snap, err := Parse("u", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.WiFi) != 1 {
		t.Fatalf("wifi = %+v", snap.WiFi)
	}
	ap := snap.WiFi[0]
	if len(ap.Radios) != 2 || ap.Radios[0].Band != model.Band24 || ap.Radios[0].Channel != 0 || *ap.Radios[0].TxPowerDBm != 22 ||
		ap.Radios[1].Band != model.Band5 || ap.Radios[1].Channel != 44 || *ap.Radios[1].TxPowerDBm != 23 || *ap.Radios[1].UtilPct != 5 {
		t.Errorf("radios = %+v", ap.Radios)
	}
	if len(ap.Clients) != 2 {
		t.Fatalf("clients = %+v", ap.Clients)
	}
	c := ap.Clients[0]
	if c.SignalDBm != -61 || *c.NoiseDBm != -96 || c.TxMbps != 433.3 || *c.Satisfaction != 97 || c.DeviceKey != "client:02:00:00:00:02:01" {
		t.Errorf("client = %+v", c)
	}
	if ap.Clients[1].Band != model.Band24 { // from channel 6
		t.Errorf("band from channel = %+v", ap.Clients[1])
	}
}

// An AP on another AP's Wi-Fi is on that AP (decision 0152).
func TestMeshUplink(t *testing.T) {
	const ap = `{"mac":"02:00:00:00:01:%02d","name":"ap-%02d","type":"uap","state":%d,"radio_table":[{"radio":"na","channel":149}],
		"lldp_table":[%s],"uplink":%s}`
	wired := `{"type":"wire","uplink_mac":"02:00:00:00:01:99","uplink_remote_port":3,"port_idx":1,"name":"eth0"}`
	on := func(n int) string {
		return fmt.Sprintf(`{"type":"wireless","uplink_mac":"02:00:00:00:01:%02d","name":"vwiresta9","radio":"na","channel":149,
			"signal":-56,"tx_rate":960800,"rx_rate":7300}`, n)
	}
	vwire := `{"local_port_name":"vwiresta9","chassis_id":"02:00:00:00:01:01","port_id":"vwireap6"},
		{"local_port_name":"mld0","chassis_id":"02:00:00:00:01:01"}`
	parse := func(devs ...string) *collector.Snapshot {
		t.Helper()
		snap, err := Parse("u", collector.Raw{
			FileDevices: []byte(`{"meta":{"rc":"ok"},"data":[` + strings.Join(devs, ",") + `]}`),
			FileClients: []byte(`{"meta":{"rc":"ok"},"data":[]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	clients := func(s *collector.Snapshot) map[string][]string {
		out := map[string][]string{}
		for _, w := range s.WiFi {
			for _, c := range w.Clients {
				out[w.DeviceKey] = append(out[w.DeviceKey], c.DeviceKey)
			}
		}
		return out
	}
	key := func(n int) string { return fmt.Sprintf("mac:02:00:00:00:01:%02d", n) }

	snap := parse(
		fmt.Sprintf(ap, 1, 1, 1, "", wired),
		fmt.Sprintf(ap, 2, 2, 1, vwire, on(1)),
		fmt.Sprintf(ap, 3, 3, 1, vwire, on(2)), // two hops
		fmt.Sprintf(ap, 4, 4, 0, "", on(1)),    // offline: its last uplink
		fmt.Sprintf(ap, 5, 5, 0, "", `{"type":"wire","uplink_mac":"02:00:00:00:01:01","port_idx":-1}`),
		fmt.Sprintf(ap, 6, 6, 1, "", on(77)), // on one nobody lists
	)
	if got, want := clients(snap), (map[string][]string{key(1): {key(2)}, key(2): {key(3)}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("clients = %v, want %v", got, want)
	}
	c := snap.WiFi[0].Clients[0]
	if c.Band != model.Band5 || c.Channel != 149 || c.SignalDBm != -56 || c.TxMbps != 7.3 || c.RxMbps != 960.8 {
		t.Errorf("client = %+v", c)
	}
	if len(snap.Neighbors) != 0 || len(snap.Warnings) != 0 {
		t.Errorf("neighbors %+v, warnings %v", snap.Neighbors, snap.Warnings)
	}

	// Two that say they are on each other: neither, and what is on them stays.
	got := clients(parse(fmt.Sprintf(ap, 1, 1, 1, "", on(2)), fmt.Sprintf(ap, 2, 2, 1, "", on(1)), fmt.Sprintf(ap, 3, 3, 1, "", on(2))))
	if want := (map[string][]string{key(2): {key(3)}}); !reflect.DeepEqual(got, want) {
		t.Errorf("circle: clients = %v, want %v", got, want)
	}
}

// A camera from the Protect list is a wireless interface when the controller
// has it as a Wi-Fi client, so it gets no Ethernet port it doesn't have.
func TestWirelessProtectCamera(t *testing.T) {
	snap, err := Parse("unifi", load(t))
	if err != nil {
		t.Fatal(err)
	}
	onAP := map[string]bool{}
	for _, ap := range snap.WiFi {
		for _, c := range ap.Clients {
			onAP[c.DeviceKey] = true
		}
	}
	cams := map[model.InterfaceKind]int{}
	for _, d := range snap.Devices {
		if d.Model != "G4 Instant" && d.Model != "G4 Pro" {
			continue
		}
		for _, i := range snap.Interfaces {
			if i.DeviceKey != d.Key {
				continue
			}
			cams[i.Kind]++
			if wifi := d.Model == "G4 Instant"; wifi != (i.Kind == model.IfWireless) || wifi != onAP[d.Key] {
				t.Errorf("%s: interface %q, on an access point %v", d.Model, i.Kind, onAP[d.Key])
			}
		}
	}
	if cams[model.IfWireless] != 2 || cams[model.IfEthernet] != 3 {
		t.Errorf("camera interfaces: %v", cams)
	}
}
