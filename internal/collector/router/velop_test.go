package router

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const velopFixture = "velop/synthetic-1.0.13"

// onWiFi is who is on a node: device key (or MAC) → its connection.
func onWiFi(s *collector.Snapshot, node string) map[string]model.WiFiClient {
	out := map[string]model.WiFiClient{}
	for _, w := range s.WiFi {
		if w.DeviceKey != node {
			continue
		}
		for _, c := range w.Clients {
			k := c.DeviceKey
			if k == "" {
				k = c.MAC
			}
			out[k] = c
		}
	}
	return out
}

func TestParseVelop(t *testing.T) {
	snap, err := ParseVelop("velop", load(t, velopFixture))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.Kind != model.KindRouter || r.Name != "node-01" || r.Vendor != "Linksys" || r.Model != "MX42" ||
		r.OSVersion != "1.0.13.216602" || r.MgmtIP != "10.0.0.1" || len(r.MACs) != 3 || r.MayBeGuest {
		t.Fatalf("main node = %+v", r)
	}
	const second, wired, offline = "node:02:00:00:7e:00:11", "node:02:00:00:7e:00:21", "node:02:00:00:7e:00:31"
	if d := device(snap, second); d == nil || d.Kind != model.KindAP || d.Name != "node-02" || d.MgmtIP != "10.0.0.2" ||
		d.Status != model.StatusUp || d.Observed {
		t.Errorf("a node = %+v", d)
	}
	if d := device(snap, offline); d == nil || d.Status != model.StatusDown {
		t.Errorf("an offline node = %+v", d)
	}

	// Who is where. The node on the mesh's own Wi-Fi is on the main node; the
	// one on a cable is on nobody's.
	main, up := onWiFi(snap, deviceKey), onWiFi(snap, second)
	if c, ok := main[second]; !ok || c.SignalDBm != -57 {
		t.Errorf("mesh link = %+v (%v)", c, ok)
	}
	if _, ok := main[wired]; ok {
		t.Error("a node on a cable is on Wi-Fi")
	}
	if c := up["client:02:00:00:7e:10:01"]; c.Band != model.Band5 || c.SignalDBm != -52 {
		t.Errorf("phone = %+v", c)
	}
	// A day-old reading: still on its node, without a signal.
	if c, ok := up["client:02:00:00:7e:10:02"]; !ok || c.SignalDBm != 0 || c.Band != model.Band24 {
		t.Errorf("sensor = %+v (%v)", c, ok)
	}
	// Only the signal list knows where the plug is; the guest's "signal" of 48 isn't dBm.
	if c := main["client:02:00:00:7e:10:05"]; c.SignalDBm != -66 {
		t.Errorf("plug = %+v", c)
	}
	if c, ok := main["client:02:00:00:7e:10:06"]; !ok || c.SignalDBm != 0 {
		t.Errorf("guest = %+v (%v)", c, ok)
	}
	if len(main) != 3 || len(up) != 2 || len(onWiFi(snap, wired)) != 0 {
		t.Errorf("on Wi-Fi: main %v, second %v", main, up)
	}
	if device(snap, "client:02:00:00:7e:10:03") == nil || device(snap, "client:02:00:00:7e:10:04") != nil {
		t.Error("the desktop is a client, the offline tablet isn't")
	}
	// A name given in the app outranks the one the device announced.
	if d := device(snap, "client:02:00:00:7e:10:02"); d == nil || d.Name != "Garden sensor" || d.NameRank != model.NameChosen {
		t.Errorf("sensor = %+v", d)
	}

	ri := snap.Routers[0]
	if n := network(ri, "LAN"); n == nil || n.CIDR != "10.0.0.0/24" || n.DHCPStart != "10.0.0.10" || n.DHCPEnd != "10.0.0.200" {
		t.Errorf("LAN = %+v", n)
	}
	static := 0
	for _, l := range ri.Leases {
		if l.Static {
			static++
		}
	}
	if len(ri.Leases) != 4 || static != 2 { // three leases (one reserved) and a reservation nobody uses now
		t.Errorf("leases = %+v", ri.Leases)
	}
	if g := health(snap, "WAN"); g == nil || g.Status != model.HealthOK {
		t.Errorf("WAN = %+v", g)
	}
	if len(snap.Updates) != 2 || snap.Updates[0].Latest+snap.Updates[1].Latest != "1.0.14.217000" {
		t.Errorf("updates = %+v", snap.Updates)
	}
}

// A device the mesh knows no address of (issue 26) is a client all the same, on its node.
func TestParseVelopWithoutAddress(t *testing.T) {
	for name, ip := range map[string]string{"left out": "", "none yet": `"ipAddress": "0.0.0.0", `} {
		raw := load(t, velopFixture)
		b := string(raw[VelopDevices])
		at := strings.Index(b, `"10.0.0.21"`)
		from := strings.LastIndex(b[:at], `"ipAddress"`)
		to := at + strings.Index(b[at:], ",") + 1
		raw[VelopDevices] = []byte(b[:from] + ip + strings.TrimLeft(b[to:], " \n"))
		snap, err := ParseVelop("velop", raw)
		if err != nil {
			t.Fatal(err)
		}
		const phone = "client:02:00:00:7e:10:01"
		d := device(snap, phone)
		if d == nil || d.Name == "" || d.MgmtIP != "" || !d.Observed || d.Status != model.StatusUp {
			t.Errorf("%s: phone = %+v", name, d)
		}
		for _, a := range snap.Addresses {
			if a.DeviceKey == phone {
				t.Errorf("%s: address %+v", name, a)
			}
		}
		if c, ok := onWiFi(snap, "node:02:00:00:7e:00:11")[phone]; !ok || c.SignalDBm != -52 {
			t.Errorf("%s: on Wi-Fi = %+v (%v)", name, c, ok)
		}
	}
}

// In bridge mode another router does the routing: the main node is an access
// point, with no networks, leases or internet connection of its own.
func TestParseVelopBridge(t *testing.T) {
	raw := load(t, velopFixture)
	raw[VelopWAN] = []byte(`{"detectedWANType": "Bridge", "wanStatus": "Connected"}`)
	snap, err := ParseVelop("velop", raw)
	if err != nil {
		t.Fatal(err)
	}
	if r := device(snap, deviceKey); r == nil || r.Kind != model.KindAP {
		t.Errorf("main node = %+v", r)
	}
	if len(snap.Routers) != 0 || health(snap, "WAN") != nil || len(snap.HealthRead) != 0 {
		t.Error("a bridge with a router's parts")
	}
	if len(onWiFi(snap, deviceKey)) != 3 {
		t.Error("its Wi-Fi is gone")
	}
}

// Only the device list is needed; the rest may be missing.
func TestParseVelopParts(t *testing.T) {
	raw := load(t, velopFixture)
	for _, f := range []string{VelopBackhaul, VelopWiFi, VelopWAN, VelopLAN, VelopLeases, VelopFirmware} {
		delete(raw, f)
	}
	snap, err := ParseVelop("velop", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(onWiFi(snap, "node:02:00:00:7e:00:11")) != 2 || len(snap.HealthRead) != 0 || len(snap.Updates) != 0 {
		t.Errorf("wifi = %+v", snap.WiFi)
	}
	delete(raw, VelopDevices)
	if _, err := ParseVelop("velop", raw); err == nil {
		t.Error("no device list is no error")
	}
}

func TestVelopReadsAreReads(t *testing.T) {
	if len(velopReads) != 8 {
		t.Errorf("%d reads: the guide says eight", len(velopReads))
	}
	for f, r := range velopReads {
		_, action, _ := strings.Cut(r.action, "/")
		if i := strings.LastIndex(action, "/"); i >= 0 {
			action = action[i+1:]
		}
		if !strings.HasPrefix(action, "Get") {
			t.Errorf("%s: %s isn't a read", f, r.action)
		}
		if VelopWireType(f) == nil {
			t.Errorf("%s has no wire type", f)
		}
	}
	c, err := NewVelop(config.Velop{Common: config.Common{Name: "velop", URL: "http://127.0.0.1:1"}, Password: "x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.read(context.Background(), "core/Reboot", nil); err == nil || !strings.Contains(err.Error(), "not one of the reads") {
		t.Errorf("a write was sent: %v", err)
	}
}

func TestVelopActionVersions(t *testing.T) {
	s := velopServices([]string{jnapBase + "devicelist/DeviceList", jnapBase + "devicelist/DeviceList5", jnapBase + "router/Router3"})
	if s["devicelist/DeviceList"] != 5 || s["router/Router"] != 3 {
		t.Fatalf("services = %v", s)
	}
	if got := velopReads[VelopDevices].name(s); got != jnapBase+"devicelist/GetDevices3" {
		t.Errorf("devices: %s", got)
	}
	if got := velopReads[VelopWAN].name(s); got != jnapBase+"router/GetWANStatus" { // version 3 needs Router5
		t.Errorf("wan: %s", got)
	}
	if got := velopReads[VelopDevices].name(map[string]int{"devicelist/DeviceList": 3}); got != "" {
		t.Errorf("an old firmware: %s", got)
	}
}

// A refused password isn't sent again for an hour: a Velop locks its admin
// account after some wrong ones. What needs no login never carries it.
func TestVelopLogin(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.TrimPrefix(r.Header.Get("X-JNAP-Action"), jnapBase)
		login := r.Header.Get("X-JNAP-Authorization")
		sent = append(sent, action)
		ans := map[string]any{"result": "_ErrorUnauthorized"}
		if action == "core/GetDeviceInfo" {
			if login != "" {
				t.Error("the password went out with a read that needs none")
			}
			ans = map[string]any{"result": "OK", "output": map[string]any{"modelNumber": "MX42", "services": []string{
				jnapBase + "devicelist/DeviceList4", jnapBase + "nodes/diagnostics/Diagnostics"}}}
		}
		_ = json.NewEncoder(w).Encode(ans)
	}))
	defer srv.Close()
	c, err := NewVelop(config.Velop{Common: config.Common{Name: "velop", URL: srv.URL}, Password: "wrong"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	for range 3 {
		if _, err := c.Fetch(context.Background()); !errors.Is(err, errVelopLogin) {
			t.Fatalf("err = %v", err)
		}
		now = now.Add(5 * time.Minute)
	}
	if len(sent) != 2 { // the info and one try
		t.Errorf("sent %v", sent)
	}
	now = now.Add(loginPause)
	if _, err := c.Fetch(context.Background()); !errors.Is(err, errVelopLogin) || len(sent) != 4 {
		t.Errorf("after the pause: %v, sent %v", err, sent)
	}
}
