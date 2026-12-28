package omada

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/omada/synthetic-6.4"

const (
	gw     = "mac:02:00:00:00:07:01"
	core   = "mac:02:00:00:00:07:02"
	living = "mac:02:00:00:00:07:04"
	garden = "mac:02:00:00:00:07:05"
)

func parsed(t *testing.T) (*collector.Snapshot, map[string]model.Device, map[string]model.Interface) {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Parse("omada", raw)
	if err != nil {
		t.Fatal(err)
	}
	devs, ifs := map[string]model.Device{}, map[string]model.Interface{}
	for _, d := range snap.Devices {
		if _, dup := devs[d.Key]; dup {
			t.Errorf("duplicate key %s", d.Key)
		}
		devs[d.Key] = d
	}
	for _, i := range snap.Interfaces {
		ifs[i.DeviceKey+" "+i.Name] = i
	}
	return snap, devs, ifs
}

func TestParseDevices(t *testing.T) {
	_, devs, ifs := parsed(t)
	if d := devs[core]; d.Kind != model.KindSwitch || d.Model != "SG2210P" || d.OSVersion != "5.0.3" || d.Status != model.StatusUp || d.Name != "sw-core-01" {
		t.Errorf("switch = %+v", d)
	}
	if d := devs["mac:02:00:00:00:07:06"]; d.Status != model.StatusDown || d.Name != "" {
		t.Errorf("an access point that is off, named by its MAC = %+v", d)
	}
	if _, ok := devs["mac:02:00:00:00:07:07"]; ok {
		t.Error("a switch that waits to be adopted isn't the site's")
	}
	if _, ok := devs["client:02:00:00:00:07:26"]; ok {
		t.Error("a client that is offline is listed")
	}
	if d := devs["client:02:00:00:00:07:23"]; d.Name != "" || !d.Observed {
		t.Errorf("a client called -- = %+v", d)
	}
	if _, ok := devs["client:02:00:00:00:07:04"]; ok {
		t.Error("an access point is listed again as a client")
	}
	all := []int{20, 30, 40, 50, 51, 52}
	for name, want := range map[string]struct {
		up     bool
		speed  int
		native int
		tagged []int
	}{
		"Port 1":  {true, 1000, 1, all},
		"Port 4":  {true, 1000, 20, nil},      // no tags
		"Port 5":  {true, 1000, 1, []int{30}}, // its profile's
		"Port 6":  {true, 1000, 1, nil},       // a choice of its own, which the list doesn't give
		"Port 7":  {false, 0, 1, all},
		"Port 9":  {true, 10000, 1, all},
		"Port 10": {false, 0, 1, all}, // turned off
	} {
		i := ifs[core+" "+name]
		if i.OperUp != want.up || i.SpeedMbps != want.speed || i.NativeVLAN != want.native || !slices.Equal(i.TaggedVLANs, want.tagged) {
			t.Errorf("%s = %+v", name, i)
		}
	}
	if i := ifs[core+" Port 1"]; i.PoEWatts != 11.4 || i.Label != "" || !slices.Contains(i.Aliases, "gigabitEthernet 1/0/1") {
		t.Errorf("Port 1 = %+v", i)
	}
	if l := ifs[core+" LAG 1"]; l.Kind != model.IfBond || !l.OperUp || l.SpeedMbps != 2000 || ifs[core+" Port 2"].BondParent != "LAG 1" {
		t.Errorf("LAG = %+v", l)
	}
}

func TestParseCabling(t *testing.T) {
	snap, _, ifs := parsed(t)
	got := map[string]string{}
	for _, n := range snap.Neighbors {
		got[n.DeviceKey+" "+n.LocalPort] = n.Protocol + " " + n.ChassisID + " " + n.PortID
	}
	for at, want := range map[string]string{
		gw + " Port 5":   "controller 02:00:00:00:07:02 Port 6",
		core + " Port 1": "controller 02:00:00:00:07:04 Port 1",
		core + " Port 8": "lldp 02:00:00:00:07:03 gigabitEthernet 1/0/1", // LLDP first: not twice
		core + " Port 9": "lldp 02:00:00:00:07:30 eno1",
	} {
		if got[at] != want {
			t.Errorf("%s: %q, want %q", at, got[at], want)
		}
	}
	if len(snap.Neighbors) != 5 {
		t.Errorf("%d neighbours, want 5: %v", len(snap.Neighbors), got)
	}
	if _, ok := ifs[garden+" Port 1"]; ok {
		t.Error("an access point on another's Wi-Fi has a cable")
	}
	for _, e := range snap.FDB {
		if e.NoSuchPort {
			t.Errorf("%+v: the port exists", e)
		}
		if e.MAC == "02:00:00:00:07:21" && e.Port != "LAG 1" {
			t.Errorf("a client on a LAG is on %s", e.Port)
		}
	}
	for _, w := range snap.WiFi {
		switch w.DeviceKey {
		case living:
			if len(w.Clients) != 2 || w.Clients[0].DeviceKey != garden || w.Clients[0].TxMbps != 1200 || w.Clients[1].SignalDBm != -55 || *w.Clients[1].NoiseDBm != -90 {
				t.Errorf("clients = %+v", w.Clients)
			}
			if len(w.Radios) != 2 || w.Radios[1].Channel != 36 || w.Radios[1].WidthMHz != 80 || w.Radios[1].Clients != 1 || *w.Radios[0].UtilPct != 33 || *w.Radios[1].UtilPct != 12 {
				t.Errorf("radios = %+v", w.Radios)
			}
		}
	}
}

// Without the tree (an older controller) the device list still names each uplink.
func TestParseWithoutTree(t *testing.T) {
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	delete(raw, FileTopology)
	raw[FileMissing] = []byte("cabling: GET /x: the controller refused it: no (-1)\n")
	snap, err := Parse("omada", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Neighbors) != 5 || len(snap.Warnings) != 1 || !strings.Contains(snap.Warnings[0], "cabling") {
		t.Errorf("neighbours %+v, warnings %v", snap.Neighbors, snap.Warnings)
	}
}

func TestParseRouter(t *testing.T) {
	snap, _, _ := parsed(t)
	if len(snap.Routers) != 1 {
		t.Fatalf("routers = %+v", snap.Routers)
	}
	r := snap.Routers[0]
	nets := map[string]model.Network{}
	for _, n := range r.Networks {
		nets[n.Name] = n
	}
	if n := nets["Default"]; n.CIDR != "10.0.10.0/24" || n.Address != "10.0.10.1" || n.VLAN != 1 || n.DHCPStart != "10.0.10.100" {
		t.Errorf("Default = %+v", n)
	}
	if n := nets["IoT"]; n.VLAN != 20 || n.DHCPStart != "" {
		t.Errorf("IoT = %+v", n)
	}
	if n := nets["WAN2"]; n.Role != model.RoleWAN || n.CIDR != "203.0.113.0/24" || n.Gateway != "203.0.113.1" || !n.Up {
		t.Errorf("WAN = %+v", n)
	}
	if len(nets) != 5 {
		t.Errorf("%d networks: an empty WAN port is no network: %+v", len(nets), nets)
	}
	fw := map[string]model.Forward{}
	for _, f := range r.Forwards {
		fw[f.Name] = f
	}
	if f := fw["web"]; f.Protocol != "tcp" || f.ExtPort != "443" || f.IntPort != "8443" || !f.Enabled {
		t.Errorf("web = %+v", f)
	}
	if f := fw["game"]; f.Protocol != "tcp/udp" || f.IntPort != "" || f.FromNet != "198.51.100.0/24" || f.Enabled {
		t.Errorf("game = %+v", f)
	}
	if f := fw["dmz"]; f.Protocol != "any" || f.ExtPort != "1-65535" {
		t.Errorf("dmz = %+v", f)
	}
	if len(r.VPNServers) != 2 || r.VPNServers[1].Port != "51820" {
		t.Errorf("vpn = %+v", r.VPNServers)
	}
	if len(r.Leases) != 2 || !r.Leases[0].Static && !r.Leases[1].Static || r.UPnP == nil || !r.UPnP.MappingsUnknown {
		t.Errorf("leases %+v upnp %+v", r.Leases, r.UPnP)
	}
	if len(r.Missing) != 1 || !strings.HasPrefix(r.Missing[0], "vpn: site to site: ") || len(snap.Warnings) != 0 {
		t.Errorf("missing %v, warnings %v", r.Missing, snap.Warnings)
	}
}

// Behind another make's router the controller's own subnets are settings nobody
// uses; the VLANs are still the switches'.
func TestParseWithoutGateway(t *testing.T) {
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	var devs []Device
	if err := json.Unmarshal(raw[FileDevices], &devs); err != nil {
		t.Fatal(err)
	}
	devs = slices.DeleteFunc(devs, func(d Device) bool { return d.kind() == model.KindRouter })
	if raw[FileDevices], err = json.Marshal(devs); err != nil {
		t.Fatal(err)
	}
	snap, err := Parse("omada", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Routers) != 1 || len(snap.Routers[0].Networks) != 4 {
		t.Fatalf("routers = %+v", snap.Routers)
	}
	for _, n := range snap.Routers[0].Networks {
		if n.CIDR != "" || n.Address != "" || n.DHCPStart != "" {
			t.Errorf("%s has a subnet nobody uses: %+v", n.Name, n)
		}
	}
}

func TestUptime(t *testing.T) {
	for in, want := range map[string]float64{"3 days 01:02:03": 262923, "0 days 00:44:09": 2649, "1day(s) 2h 3m 4s": 93784, "5m 6s": 306, "": 0} {
		if got := uptime(in); got != want {
			t.Errorf("uptime(%q) = %v, want %v", in, got, want)
		}
	}
}

// controller is a stand-in that pages, wants the token and can call it stale.
type controller struct {
	signIns, writes atomic.Int32
	staleOnce       atomic.Bool
	refuse          string
	devices         int
}

func (c *controller) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	say := func(code int, msg string, result any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errorCode": code, "msg": msg, "result": result})
	}
	if r.URL.Path == "/api/info" {
		say(0, "", map[string]any{"controllerVer": "6.4.0", "omadacId": "c1"})
		return
	}
	if r.URL.Path == tokenPath && r.Method == http.MethodPost {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["client_secret"] != "right" || in["omadacId"] != "c1" || r.URL.Query().Get("grant_type") != "client_credentials" {
			say(-44106, "The client id or client secret is invalid.", nil)
			return
		}
		say(0, "", map[string]any{"accessToken": fmt.Sprintf("t%d", c.signIns.Add(1)), "expiresIn": 7200})
		return
	}
	if r.Method != http.MethodGet {
		c.writes.Add(1)
	}
	if r.Header.Get("Authorization") != fmt.Sprintf("AccessToken=t%d", c.signIns.Load()) || c.staleOnce.CompareAndSwap(true, false) {
		say(-44112, "The access token has expired.", nil)
		return
	}
	_, path, _ := strings.Cut(r.URL.Path, "/c1/")
	if c.refuse != "" && strings.HasSuffix(path, c.refuse) {
		say(-1005, "Operation forbidden.", nil)
		return
	}
	rows := func(all []map[string]any) {
		var n, size int
		_, _ = fmt.Sscan(r.URL.Query().Get("page"), &n)
		_, _ = fmt.Sscan(r.URL.Query().Get("pageSize"), &size)
		from := min((n-1)*size, len(all))
		say(0, "", map[string]any{"totalRows": len(all), "data": all[from:min(from+size, len(all))]})
	}
	switch path {
	case "sites":
		rows([]map[string]any{{"siteId": "s1", "name": "Attic"}, {"siteId": "s2", "name": "Home", "primary": true}})
	case "sites/s1/devices", "sites/s2/devices":
		var all []map[string]any
		for i := range c.devices {
			all = append(all, map[string]any{"mac": fmt.Sprintf("02-00-00-01-%02X-%02X", i/256, i%256), "type": "ap", "status": 0, "secretField": "x"})
		}
		rows(append(all, map[string]any{"mac": "02-00-00-00-07-01", "type": "gateway", "status": 1}))
	case "sites/s2/topology":
		say(0, "", map[string]any{"topologyArray": []any{}})
	case "sites/s2/vpn/wireguards":
		rows([]map[string]any{{"name": "wg", "status": true, "listenPort": 1, "privateKey": "keep-me-out"}})
	case "sites/s2/upnp":
		say(0, "", map[string]any{"enable": false})
	case "sites/s2/gateways/02-00-00-00-07-01/wan-status":
		say(0, "", []any{})
	default:
		rows(nil)
	}
}

func source(t *testing.T, h http.Handler, site, secret string) *Collector {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(config.Omada{Common: config.Common{Name: "omada", URL: srv.URL + "/"}, Site: site, ClientID: "id", ClientSecret: secret}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFetch(t *testing.T) {
	h := &controller{devices: 1500, refuse: "/lan-networks"}
	c := source(t, h, "", "right")
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var devs []Device
	if err := json.Unmarshal(raw[FileDevices], &devs); err != nil || len(devs) != 1501 {
		t.Errorf("%d devices (%v), want every page", len(devs), err)
	}
	if !strings.Contains(string(raw[FileSite]), "Home") {
		t.Errorf("site = %s, want the default one", raw[FileSite])
	}
	if m := string(raw[FileMissing]); !strings.HasPrefix(m, "networks: ") || strings.Count(m, "\n") != 1 {
		t.Errorf("missing = %q", m)
	}
	for f, b := range raw {
		if strings.Contains(string(b), "keep-me-out") || strings.Contains(string(b), "secretField") {
			t.Errorf("%s keeps what nobody reads: a key", f)
		}
	}
	// The next scan uses the same token, also when the controller drops it halfway.
	h.staleOnce.Store(true)
	if _, err := c.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := h.signIns.Load(); n != 2 {
		t.Errorf("%d sign-ins, want 2: the first and the one after the token was dropped", n)
	}
	if n := h.writes.Load(); n != 0 {
		t.Errorf("%d requests that aren't reads", n)
	}
}

func TestFetchErrors(t *testing.T) {
	for _, tc := range []struct{ site, secret, refuse, want string }{
		{"", "wrong", "", "its mode is Client"},
		{"Cellar", "right", "", `no site "Cellar": the client sees Attic, Home`},
		{"attic", "right", "/clients", "clients"}, // half a read isn't an answer
	} {
		_, err := source(t, &controller{refuse: tc.refuse}, tc.site, tc.secret).Fetch(context.Background())
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	web := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "<html>") })
	if _, err := source(t, web, "", "right").Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "8043") {
		t.Errorf("another web page: %v", err)
	}
}
