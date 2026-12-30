package mikrotik

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// ap is a router with radios of its own and no ARP entry for its Wi-Fi clients.
func ap(files map[string]string) collector.Raw {
	raw := collector.Raw{
		"system/identity.json":    []byte(`{"name": "ap-01"}`),
		"system/routerboard.json": []byte(`{"model": "C52iG-5HaxD2HaxD"}`),
		"interface.json": []byte(`[
			{"name": "ether1", "type": "ether", "mac-address": "02:00:00:00:01:01", "running": "true"},
			{"name": "wifi1", "type": "wifi", "mac-address": "02:00:00:00:01:02", "running": "true"},
			{"name": "wifi2", "type": "wifi", "mac-address": "02:00:00:00:01:03", "running": "true"}]`),
		"interface/wifi.json": []byte(`[
			{"name": "wifi1", "mac-address": "02:00:00:00:01:02", "radio-mac": "02:00:00:00:01:02", "configuration.mode": "ap", "channel.band": "5ghz-ax"},
			{"name": "wifi2", "mac-address": "02:00:00:00:01:03", "radio-mac": "02:00:00:00:01:03", "configuration.mode": "ap", "channel.band": "2ghz-ax"},
			{"name": "wifi1-guest", "mac-address": "06:00:00:00:01:02", "master-interface": "wifi1"}]`),
		"interface/wifi/radio.json": []byte(`[
			{"radio-mac": "02:00:00:00:01:02", "interface": "wifi1"},
			{"radio-mac": "02:00:00:00:01:03", "interface": "wifi2"}]`),
	}
	for f, b := range files {
		raw[f] = []byte(b)
	}
	return raw
}

func wifiOf(t *testing.T, snap *collector.Snapshot, key string) model.WiFiAP {
	t.Helper()
	i := slices.IndexFunc(snap.WiFi, func(w model.WiFiAP) bool { return w.DeviceKey == key })
	if i < 0 {
		t.Fatalf("no Wi-Fi for %s in %+v", key, snap.WiFi)
	}
	return snap.WiFi[i]
}

func TestWiFiOwnRadios(t *testing.T) {
	snap, err := Parse("ap", "", ap(map[string]string{
		"interface/wifi/registration-table.json": `[
			{"interface": "wifi1", "mac-address": "02:00:00:00:0C:01", "signal": "-56", "band": "5ghz-ax", "tx-rate": "1.2Gbps", "rx-rate": "866.6Mbps",
			 "dhcp-address": "10.0.0.31", "dhcp-hostname": "laptop-01"},
			{"interface": "wifi1-guest", "mac-address": "02:00:00:00:0C:02", "signal": "-71", "tx-rate": "144400000"},
			{"interface": "wifi2", "mac-address": "02:00:00:00:0C:03", "signal": "-60", "band": "2ghz-ax"}]`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	w := wifiOf(t, snap, "self")
	if len(w.Clients) != 3 || w.Source != "ap" {
		t.Fatalf("wifi = %+v", w)
	}
	c := w.Clients[0]
	if c.MAC != "02:00:00:00:0c:01" || c.DeviceKey != "client:02:00:00:00:0c:01" || c.SignalDBm != -56 || c.Band != model.Band5 ||
		c.TxMbps != 1200 || c.RxMbps != 866.6 {
		t.Errorf("client = %+v", c)
	}
	// On the guest network (a virtual interface): the band of its radio.
	if c := w.Clients[1]; c.Band != model.Band5 || c.TxMbps != 144.4 || c.SignalDBm != -71 {
		t.Errorf("guest client = %+v", c)
	}
	if len(w.Radios) != 2 || w.Radios[0].Name != "wifi1" || w.Radios[0].Clients != 2 || w.Radios[1].Band != model.Band24 || w.Radios[1].Clients != 1 {
		t.Errorf("radios = %+v", w.Radios)
	}
	// Clients without an ARP entry, named by what they asked DHCP for.
	d := snap.Devices[slices.IndexFunc(snap.Devices, func(d model.Device) bool { return d.Key == "client:02:00:00:00:0c:01" })]
	if d.Hostname != "laptop-01" || d.MgmtIP != "10.0.0.31" {
		t.Errorf("client device = %+v", d)
	}
}

func TestWiFiStationIsNoClient(t *testing.T) {
	raw := ap(map[string]string{"interface/wifi/registration-table.json": `[
		{"interface": "wifi2", "mac-address": "02:00:00:00:0D:01", "signal": "-50"}]`})
	raw["interface/wifi.json"] = []byte(`[{"name": "wifi2", "radio-mac": "02:00:00:00:01:03", "configuration.mode": "station-bridge"}]`)
	snap, err := Parse("ap", "", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.WiFi) != 0 || slices.ContainsFunc(snap.Devices, func(d model.Device) bool { return d.Key == "client:02:00:00:00:0d:01" }) {
		t.Errorf("the access point a station is on is a client: %+v", snap.WiFi)
	}
}

// capsman is a CAPsMAN with no radio of its own and the given CAPs. Interface cap-wifi1 is on the CAP named a, cap-wifi2 on b.
func capsman(caps, a, b string) collector.Raw {
	return home(map[string]string{
		"interface/wifi.json": `[
			{"name": "cap-wifi1", "mac-address": "02:00:00:00:21:01", "radio-mac": "02:00:00:00:21:01", "cap": "` + a + `", "channel.band": "5ghz-ax"},
			{"name": "cap-wifi1-virtual1", "mac-address": "06:00:00:00:21:01", "master-interface": "cap-wifi1"},
			{"name": "cap-wifi2", "mac-address": "02:00:00:00:22:01", "radio-mac": "02:00:00:00:22:01", "cap": "` + b + `", "channel.band": "2ghz-n"}]`,
		"interface/wifi/radio.json": `[
			{"radio-mac": "02:00:00:00:21:01", "cap": "` + a + `", "interface": "cap-wifi1"},
			{"radio-mac": "02:00:00:00:22:01", "cap": "` + b + `", "interface": "cap-wifi2"}]`,
		"interface/wifi/capsman/remote-cap.json": caps,
		"interface/wifi/registration-table.json": `[
			{"interface": "cap-wifi1-virtual1", "mac-address": "02:00:00:00:0E:01", "signal": "-62", "band": "5ghz-ac"},
			{"interface": "cap-wifi2", "mac-address": "02:00:00:00:0E:02", "signal": "-48", "band": "2ghz-n"}]`,
	})
}

// Two CAPs with the same identity, the factory one: their MAC addresses tell them apart.
const twins = `[
	{"address": "10.0.0.41:5246", "identity": "MikroTik", "base-mac": "02:00:00:00:20:01", "board-name": "cAPGi-5HaxD2HaxD",
	 "serial": "SN-CAP-1", "version": "7.25.3 (stable)", "state": "Ok"},
	{"address": "02:00:00:00:30:01%bridge", "identity": "MikroTik", "base-mac": "02:00:00:00:30:00", "board-name": "cAPGi-5HaxD2HaxD",
	 "serial": "SN-CAP-2", "version": "7.25.3 (stable)", "state": "Ok"}]`

func TestWiFiCAPByMAC(t *testing.T) {
	// a names its CAP's base MAC, b the MAC it connected from; the identity is the same.
	snap, err := Parse("gw", "", capsman(twins, "MikroTik@02:00:00:00:20:01", "MikroTik@02:00:00:00:30:01%bridge"))
	if err != nil {
		t.Fatal(err)
	}
	one, two := wifiOf(t, snap, "cap:02:00:00:00:20:01"), wifiOf(t, snap, "cap:02:00:00:00:30:00")
	if len(one.Clients) != 1 || one.Clients[0].MAC != "02:00:00:00:0e:01" || one.Clients[0].Band != model.Band5 ||
		one.Clients[0].DeviceKey != "client:02:00:00:00:0e:01" {
		t.Errorf("CAP 1 = %+v", one)
	}
	if len(one.Radios) != 1 || one.Radios[0].Name != "cap-wifi1" || one.Radios[0].Clients != 1 {
		t.Errorf("CAP 1 radios = %+v", one.Radios)
	}
	if len(two.Clients) != 1 || two.Clients[0].MAC != "02:00:00:00:0e:02" || two.Clients[0].SignalDBm != -48 {
		t.Errorf("CAP 2 = %+v", two)
	}
	d := snap.Devices[slices.IndexFunc(snap.Devices, func(d model.Device) bool { return d.Key == "cap:02:00:00:00:20:01" })]
	if d.Kind != model.KindAP || d.Serial != "SN-CAP-1" || d.OSVersion != "7.25.3" || d.MgmtIP != "10.0.0.41" || d.Status != model.StatusUp ||
		!slices.Equal(d.MACs, []string{"02:00:00:00:20:01"}) {
		t.Errorf("CAP device = %+v", d)
	}
	if d := snap.Devices[slices.IndexFunc(snap.Devices, func(d model.Device) bool { return d.Key == "cap:02:00:00:00:30:00" })]; d.MgmtIP != "" {
		t.Errorf("a CAP over layer 2 has an address: %+v", d)
	}
}

func TestWiFiCAPByUniqueIdentity(t *testing.T) {
	caps := strings.Replace(twins, `"identity": "MikroTik", "base-mac": "02:00:00:00:30:00"`, `"identity": "cap-hall", "base-mac": "02:00:00:00:30:00"`, 1)
	caps = strings.Replace(caps, `"identity": "MikroTik"`, `"identity": "cap-office"`, 1)
	snap, err := Parse("gw", "", capsman(caps, "cap-office", "cap-hall@10.0.0.42"))
	if err != nil {
		t.Fatal(err)
	}
	if w := wifiOf(t, snap, "cap:02:00:00:00:20:01"); len(w.Clients) != 1 || w.Clients[0].MAC != "02:00:00:00:0e:01" {
		t.Errorf("cap-office = %+v", w)
	}
	if w := wifiOf(t, snap, "cap:02:00:00:00:30:00"); len(w.Clients) != 1 || w.Clients[0].MAC != "02:00:00:00:0e:02" {
		t.Errorf("cap-hall = %+v", w)
	}
}

func TestWiFiCAPUnclearStaysUnknown(t *testing.T) {
	// The same identity on both and no MAC address to tell: neither CAP gets the clients, which are still clients.
	snap, err := Parse("gw", "", capsman(twins, "MikroTik", "MikroTik@10.0.0.99"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range snap.WiFi {
		if len(w.Clients) > 0 {
			t.Errorf("a guess: %+v", w)
		}
	}
	for _, mac := range []string{"02:00:00:00:0e:01", "02:00:00:00:0e:02"} {
		if !slices.ContainsFunc(snap.Devices, func(d model.Device) bool { return d.Key == "client:"+mac }) {
			t.Errorf("client %s missing", mac)
		}
	}
	if !slices.ContainsFunc(snap.Warnings, func(w string) bool { return strings.Contains(w, "2 client(s)") }) {
		t.Errorf("warnings = %v", snap.Warnings)
	}
}

func TestWiFiCAPInterfaceWithoutCAPIsNotSelf(t *testing.T) {
	// A CAPsMAN whose interface and radio don't name the CAP: not the router's own radio, and not a guess.
	raw := capsman(twins, "", "")
	raw["interface/wifi/radio.json"] = []byte(`[]`)
	snap, err := Parse("gw", "", raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range snap.WiFi {
		if len(w.Clients) > 0 {
			t.Errorf("a guess: %+v", w)
		}
	}
}

func TestMatchCAP(t *testing.T) {
	var caps []RemoteCAP
	if err := json.Unmarshal([]byte(twins), &caps); err != nil {
		t.Fatal(err)
	}
	caps = append(caps, RemoteCAP{Identity: "office", CommonName: "CAP-020000004001", BaseMAC: "02:00:00:00:40:01"})
	for name, want := range map[string]int{
		"MikroTik@02:00:00:00:20:01": 0,
		"02-00-00-00-30-00":          1,
		"CAP-020000004001":           2, // a certificate's common name carries the MAC
		"office@10.0.0.43":           2,
		"MikroTik":                   -1,
		"MikroTik@02:00:00:00:99:99": -1,
		"":                           -1,
		"cap-nowhere":                -1,
		"ff:ff:ff:ff:ff:ff@MikroTik": -1,
	} {
		if got := matchCAP(name, caps); got != want {
			t.Errorf("matchCAP(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestOnlyBand(t *testing.T) {
	for s, want := range map[string]string{"5ghz-a:20mhz;5ghz-ax:20mhz,20/40mhz": model.Band5, "2ghz-g:20mhz,2ghz-n:20mhz": model.Band24,
		"2ghz-ax:20mhz;5ghz-ax:20mhz": "", "5ghz-ax:20mhz;6ghz-ax:20mhz": "", "": ""} {
		if got := onlyBand(s); got != want {
			t.Errorf("onlyBand(%q) = %q, want %q", s, got, want)
		}
	}
	var r WiFiRadio
	if err := json.Unmarshal([]byte(`{"bands": ["5ghz-a:20mhz", "5ghz-ax:20mhz"]}`), &r); err != nil || onlyBand(string(r.Bands)) != model.Band5 {
		t.Errorf("a list as a JSON array: %v, %q", err, r.Bands)
	}
}

func TestWiFiCAPListMissingIsNotSelf(t *testing.T) {
	// The CAP list couldn't be read, but a radio names a CAP: an interface without a cap name still isn't the router's own radio.
	raw := capsman(twins, "MikroTik", "")
	delete(raw, "interface/wifi/capsman/remote-cap.json")
	raw["interface/wifi/radio.json"] = []byte(`[{"radio-mac": "02:00:00:00:21:01", "cap": "MikroTik", "interface": "cap-wifi1"}]`)
	snap, err := Parse("gw", "", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.WiFi) != 0 {
		t.Errorf("a guess: %+v", snap.WiFi)
	}
}

func TestRosMbps(t *testing.T) {
	for s, want := range map[string]float64{"1.2Gbps": 1200, "866.6Mbps": 866.6, "585Mbps-80MHz/2S/SGI": 585, "54000000": 54, "-": 0, "": 0, "fast": 0} {
		if got := rosMbps(s); got != want {
			t.Errorf("rosMbps(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestKeepWiFiFields(t *testing.T) {
	b, err := keepWiFiFields("interface/wifi.json", []byte(`[{"name": "wifi1", "security.passphrase": "hunter2", "radio-mac": "02:00:00:00:01:02"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "hunter2") || !strings.Contains(string(b), "02:00:00:00:01:02") {
		t.Errorf("kept = %s", b)
	}
}

// A CAPsMAN as RouterOS 7.25 shows it: a radio of its own (no cap) and a CAP named "identity@<MAC it connected from>%<interface>", rates in
// bits per second, a client on a CAP's virtual interface.
func TestWiFiRouterOS725(t *testing.T) {
	snap, err := Parse("gw", "", home(map[string]string{
		"interface/wifi.json": `[
			{"name": "cap-wifi1", "mac-address": "02:00:00:00:50:1b", "radio-mac": "02:00:00:00:50:1b", "cap": "cAP@02:00:00:00:50:1A%*c"},
			{"name": "cap-wifi1-virtual1", "mac-address": "06:00:00:00:50:1b", "master-interface": "cap-wifi1"},
			{"name": "cap-wifi2", "mac-address": "02:00:00:00:50:1c", "radio-mac": "02:00:00:00:50:1c", "cap": "cAP@02:00:00:00:50:1A%*c", "channel.band": "2ghz-ax"},
			{"name": "wlan-home", "mac-address": "02:00:00:00:60:7d", "radio-mac": "02:00:00:00:60:7d", "channel.band": "2ghz-ax"}]`,
		"interface/wifi/radio.json": `[
			{"radio-mac": "02:00:00:00:60:7d", "interface": "wlan-home"},
			{"radio-mac": "02:00:00:00:50:1b", "cap": "cAP@02:00:00:00:50:1A%*c", "interface": "cap-wifi1",
				"bands": "5ghz-a:20mhz;5ghz-n:20mhz,20/40mhz;5ghz-ax:20mhz,20/40mhz,20/40/80mhz"},
			{"radio-mac": "02:00:00:00:50:1c", "cap": "cAP@02:00:00:00:50:1A%*c", "interface": "cap-wifi2"}]`,
		"interface/wifi/capsman/remote-cap.json": `[{"address": "02:00:00:00:50:1A%bridge", "base-mac": "02:00:00:00:50:19",
			"board-name": "cAPGi-5HaxD2HaxD", "identity": "cAP", "serial": "SN-CAP-9", "state": "Ok", "version": "7.25.3"}]`,
		"interface/wifi/registration-table.json": `[
			{"interface": "cap-wifi1", "mac-address": "02:00:00:00:0F:01", "band": "5ghz-a", "signal": "-54", "tx-rate": "54000000", "rx-rate": "24000000"},
			{"interface": "cap-wifi1-virtual1", "mac-address": "02:00:00:00:0F:02", "band": "5ghz-ax", "signal": "-57", "tx-rate": "432400000"},
			{"interface": "cap-wifi2", "mac-address": "02:00:00:00:0F:03", "band": "2ghz-n", "signal": "-40"},
			{"interface": "wlan-home", "mac-address": "02:00:00:00:0F:04", "band": "2ghz-g", "signal": "-34"}]`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	cap := wifiOf(t, snap, "cap:02:00:00:00:50:19")
	if len(cap.Clients) != 3 || cap.Clients[0].TxMbps != 54 || cap.Clients[0].RxMbps != 24 || cap.Clients[0].Band != model.Band5 ||
		cap.Clients[1].TxMbps != 432.4 || cap.Clients[2].Band != model.Band24 {
		t.Errorf("CAP = %+v", cap)
	}
	// cap-wifi1 sets no channel.band: the radio does 5 GHz only.
	if len(cap.Radios) != 2 || cap.Radios[0].Name != "cap-wifi1" || cap.Radios[0].Band != model.Band5 || cap.Radios[0].Clients != 2 ||
		cap.Radios[1].Band != model.Band24 || cap.Radios[1].Clients != 1 {
		t.Errorf("CAP radios = %+v", cap.Radios)
	}
	if self := wifiOf(t, snap, "self"); len(self.Clients) != 1 || self.Clients[0].MAC != "02:00:00:00:0f:04" || self.Clients[0].SignalDBm != -34 {
		t.Errorf("own radio = %+v", self)
	}
	d := snap.Devices[slices.IndexFunc(snap.Devices, func(d model.Device) bool { return d.Key == "cap:02:00:00:00:50:19" })]
	if d.Name != "cAP" || d.Serial != "SN-CAP-9" || d.Status != model.StatusUp {
		t.Errorf("CAP device = %+v", d)
	}
}

func TestWiFiStationByProfile(t *testing.T) {
	// The mode set in the configuration profile, as RouterOS does by default: REST shows only the profile's name on the interface.
	raw := ap(map[string]string{
		"interface/wifi/registration-table.json": `[{"interface": "wifi2", "mac-address": "02:00:00:00:0D:02", "signal": "-50"},
			{"interface": "wifi1", "mac-address": "02:00:00:00:0D:03", "signal": "-60"}]`,
		"interface/wifi/configuration.json": `[{"name": "uplink", "mode": "station-bridge"}, {"name": "home"}]`,
	})
	raw["interface/wifi.json"] = []byte(`[{"name": "wifi1", "radio-mac": "02:00:00:00:01:02", "configuration": "home", "channel.band": "5ghz-ax"},
		{"name": "wifi2", "radio-mac": "02:00:00:00:01:03", "configuration": "uplink"}]`)
	snap, err := Parse("ap", "", raw)
	if err != nil {
		t.Fatal(err)
	}
	w := wifiOf(t, snap, "self")
	if len(w.Clients) != 1 || w.Clients[0].MAC != "02:00:00:00:0d:03" {
		t.Errorf("clients = %+v", w.Clients)
	}
}
