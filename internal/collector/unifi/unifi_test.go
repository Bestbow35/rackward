package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/unifi/unifi-os"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParse(t *testing.T) {
	snap, err := Parse("unifi", load(t))
	if err != nil {
		t.Fatal(err)
	}
	devs := map[string]model.Device{}
	kinds := map[model.DeviceKind]int{}
	for _, d := range snap.Devices {
		if _, dup := devs[d.Key]; dup {
			t.Errorf("duplicate key %s", d.Key)
		}
		devs[d.Key] = d
		kinds[d.Kind]++
	}
	if kinds[model.KindSwitch] != 3 || kinds[model.KindAP] != 3 || kinds[model.KindRouter] != 1 {
		t.Errorf("kinds = %v", kinds)
	}
	sw := devs["mac:02:00:00:00:00:23"] // the 26-port switch
	if sw.Kind != model.KindSwitch || sw.ModelCode != "USPM24P" || sw.ChassisID != sw.MACs[0] || len(sw.MACs) != 3 {
		t.Errorf("switch = %+v", sw)
	}
	gw := devs["mac:02:00:00:00:00:56"]
	if gw.Kind != model.KindRouter || gw.MgmtIP != "10.0.1.1" {
		t.Errorf("gateway mgmt IP must be its LAN address, not the WAN one: %+v", gw)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.DeviceKey+" "+i.Name] = i
	}
	p25 := ifs["mac:02:00:00:00:00:23 Port 25"]
	if p25.Label != "SFP+ 1" || p25.Kind != model.IfSFPPlus || p25.SpeedMbps != 10000 || p25.Display() != "Port 25 (SFP+ 1)" {
		t.Errorf("Port 25 = %+v", p25)
	}
	// Gateway ports carry per-port MACs and ifnames.
	gp := ifs["mac:02:00:00:00:00:56 Port 11"]
	if gp.MAC == "" || len(gp.Aliases) == 0 || gp.Aliases[0] != "eth10" {
		t.Errorf("gateway Port 11 = %+v", gp)
	}
	// APs have no port table: one port synthesised from ethernet_table + uplink.
	ap := ifs["mac:02:00:00:00:00:04 Port 1"]
	if ap.MAC != "02:00:00:00:00:04" || ap.Aliases[0] != "eth0" || !ap.OperUp {
		t.Errorf("AP port = %+v", ap)
	}

	var fromAP, toMAC bool
	for _, n := range snap.Neighbors {
		if strings.HasPrefix(n.PortID, "local ") {
			t.Errorf("port ID kept UniFi's subtype prefix: %q", n.PortID)
		}
		if n.DeviceKey == "mac:02:00:00:00:00:04" && n.LocalPort == "Port 1" && n.PortID == "Port 18" {
			fromAP = true
		}
		if n.DeviceKey == "mac:02:00:00:00:00:23" && n.LocalPort == "Port 26" && n.PortID == gp.MAC {
			toMAC = true // the gateway reports its port ID as the port's MAC
		}
	}
	if !fromAP || !toMAC {
		t.Errorf("LLDP entries missing: fromAP=%v toMAC=%v (%d neighbours)", fromAP, toMAC, len(snap.Neighbors))
	}

	observed, wiredFDB := 0, 0
	for _, d := range snap.Devices {
		if d.Observed {
			observed++
			if d.Kind != model.KindClient {
				t.Errorf("observed device %s has kind %s", d.Key, d.Kind)
			}
		}
	}
	for _, e := range snap.FDB {
		wiredFDB++
		if !strings.HasPrefix(e.Port, "Port ") || !strings.HasPrefix(e.DeviceKey, "mac:") {
			t.Errorf("FDB entry = %+v", e)
		}
	}
	if observed < 40 || wiredFDB < 30 {
		t.Errorf("clients %d, wired FDB %d", observed, wiredFDB)
	}
}

func TestSuperAdminWarns(t *testing.T) {
	raw := load(t)
	raw[FileSelf] = []byte(`{"meta":{"rc":"ok"},"data":[{"name":"x","is_super":true}]}`)
	snap, err := Parse("u", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Warnings) == 0 || !strings.Contains(snap.Warnings[0], "is_super") {
		t.Errorf("warnings = %v", snap.Warnings)
	}
}

// End to end against a fake UniFi OS console: login, CSRF on logout, GET only.
func TestCollect(t *testing.T) {
	raw := load(t)
	var loggedOut bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/login":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["username"] != "rackward" || body["password"] != "pw" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "TOKEN", Value: "t", Path: "/"})
			w.Header().Set("X-Csrf-Token", "csrf-1")
			return
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/logout":
			loggedOut = r.Header.Get("X-Csrf-Token") == "csrf-1"
			return
		case r.Method != http.MethodGet:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if c, err := r.Cookie("TOKEN"); err != nil || c.Value != "t" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		file := map[string]string{
			"/proxy/network/api/self":                   FileSelf,
			"/proxy/network/api/s/default/stat/device":  FileDevices,
			"/proxy/network/api/s/default/stat/sta":     FileClients,
			"/proxy/network/v2/api/site/default/device": FileV2,
		}[r.URL.Path]
		b, ok := raw[file]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c, err := New(config.UniFi{Common: config.Common{Name: "u", URL: srv.URL, Insecure: true},
		Flavor: "unifi-os", Site: "default", Username: "rackward", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) < 50 || !loggedOut {
		t.Errorf("devices %d, logged out with CSRF %v", len(snap.Devices), loggedOut)
	}

	bad, _ := New(config.UniFi{Common: config.Common{Name: "u", URL: srv.URL, Insecure: true},
		Flavor: "unifi-os", Site: "default", Username: "rackward", Password: "wrong"}, nil)
	if _, err := bad.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "MFA") {
		t.Errorf("bad login error = %v", err)
	}
}

// Fixtures must stay pruned: only the fields the parser reads.
func TestFixturesArePruned(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(fixtures, FileDevices))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"geo_info"`, `"serial_number"`, `"sys_stats"`, `"essid"`} {
		if strings.Contains(string(b), k) {
			t.Errorf("fixture contains unpruned field %s", k)
		}
	}
}

// M16: the site's networks, port VLANs, leases, reservations and forwards.
func TestNetworksAndVLANs(t *testing.T) {
	snap, err := Parse("unifi", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Routers) != 1 {
		t.Fatalf("routers %+v", snap.Routers)
	}
	ri := snap.Routers[0]
	if ri.Kind != RouterKind || ri.DeviceKey != "mac:02:00:00:00:00:56" || len(ri.Missing) != 0 {
		t.Errorf("router %s %s %v", ri.Kind, ri.DeviceKey, ri.Missing)
	}
	nets := map[string]model.Network{}
	for _, n := range ri.Networks {
		nets[n.CIDR] = n
	}
	def := nets["10.0.1.0/24"]
	if def.Role != model.RoleLAN || def.VLAN != 1 || def.Address != "10.0.1.1" || def.DHCPStart != "10.0.1.17" {
		t.Errorf("default network %+v", def)
	}
	if v := nets["10.0.2.0/24"]; v.VLAN != 40 || v.Role != model.RoleLAN {
		t.Errorf("VLAN 40 %+v", v)
	}
	if v := nets["10.0.7.0/24"]; v.Role != model.RoleVPN {
		t.Errorf("VPN %+v", v)
	}
	wans := 0
	for _, n := range ri.Networks {
		if n.Role == model.RoleWAN {
			wans++
			if n.Interface != "eth8" || !n.Up || n.CIDR == "" {
				t.Errorf("WAN %+v", n)
			}
		}
	}
	// Two WANs configured, one plugged in; the site-to-site VPN has no subnet.
	if wans != 1 || len(ri.Networks) != 7 {
		t.Errorf("%d WANs, %d networks: %+v", wans, len(ri.Networks), ri.Networks)
	}
	static, dynamic := 0, 0
	for _, l := range ri.Leases {
		if l.Static {
			static++
		} else if l.Expires == nil {
			dynamic++
		}
	}
	if static == 0 || dynamic == 0 {
		t.Errorf("leases: %d static, %d dynamic", static, dynamic)
	}
	if len(ri.Forwards) != 1 || ri.Forwards[0].Protocol != "tcp/udp" || ri.Forwards[0].ExtPort != "32400" ||
		ri.Forwards[0].IntPort != "" || ri.Forwards[0].IntIP != "10.0.1.126" {
		t.Errorf("forwards %+v", ri.Forwards)
	}

	// M17: VPN servers and UPnP.
	if len(ri.VPNServers) != 2 || ri.VPNServers[0].Kind != "ipsec" || ri.VPNServers[0].Peer == "" ||
		ri.VPNServers[1].Kind != "wireguard" || ri.VPNServers[1].Port != "51820" || ri.VPNServers[1].Interface != "wan" {
		t.Errorf("vpn servers %+v", ri.VPNServers)
	}
	if ri.UPnP == nil || ri.UPnP.Enabled || ri.UPnP.MappingsUnknown {
		t.Errorf("upnp %+v", ri.UPnP)
	}

	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.DeviceKey+" "+i.Name] = i
	}
	all := []int{10, 40, 50, 60}
	for _, k := range []string{"mac:02:00:00:00:00:23 Port 1", "mac:02:00:00:00:00:23 Port 25", "mac:02:00:00:00:00:56 Port 11"} {
		if p := ifs[k]; p.NativeVLAN != 1 || !slices.Equal(p.TaggedVLANs, all) {
			t.Errorf("%s: native %d tagged %v", k, p.NativeVLAN, p.TaggedVLANs)
		}
	}
	if p := ifs["mac:02:00:00:00:00:56 Port 9"]; p.NativeVLAN != 0 || len(p.TaggedVLANs) != 0 {
		t.Errorf("gateway WAN port carries no VLANs: %+v", p)
	}
}

func TestPortVLANModes(t *testing.T) {
	yes := true
	st := &site{nets: []wireNetwork{
		{ID: "d", Purpose: "corporate", AttrNoDelete: true, Enabled: &yes},
		{ID: "a", Purpose: "corporate", VLANEnabled: true, VLAN: json.RawMessage("20")},
		{ID: "b", Purpose: "guest", VLANEnabled: true, VLAN: json.RawMessage(`"30"`)},
		{ID: "w", Purpose: "wan"},
	}, byID: map[string]*wireNetwork{}, profiles: map[string]wireVLANs{"p": {NativeNetwork: "a", TaggedMgmt: "block_all"}}}
	for i := range st.nets {
		st.byID[st.nets[i].ID] = &st.nets[i]
	}
	st.def = &st.nets[0]
	for _, c := range []struct {
		name   string
		p      wirePort
		native int
		tagged []int
		ok     bool
	}{
		{"legacy all", wirePort{wireVLANs: wireVLANs{Forward: "all"}}, 1, []int{20, 30}, true},
		{"legacy native", wirePort{wireVLANs: wireVLANs{Forward: "native", NativeNetwork: "a"}}, 20, nil, true},
		{"legacy customize", wirePort{wireVLANs: wireVLANs{Forward: "customize", Tagged: []string{"b"}}}, 1, []int{30}, true},
		{"disabled", wirePort{wireVLANs: wireVLANs{Forward: "disabled"}}, 0, nil, false},
		{"auto", wirePort{wireVLANs: wireVLANs{NativeNetwork: "b", TaggedMgmt: "auto"}}, 30, []int{1, 20}, true},
		{"custom", wirePort{wireVLANs: wireVLANs{TaggedMgmt: "custom", Excluded: []string{"a"}}}, 1, []int{30}, true},
		{"block all", wirePort{wireVLANs: wireVLANs{TaggedMgmt: "block_all"}}, 1, nil, true},
		{"profile", wirePort{PortconfID: "p"}, 20, nil, true},
		{"wan", wirePort{NetworkName: "wan"}, 0, nil, false},
	} {
		n, tg, ok := st.portVLANs(&c.p)
		if n != c.native || !slices.Equal(tg, c.tagged) || ok != c.ok {
			t.Errorf("%s: native %d tagged %v ok %v", c.name, n, tg, ok)
		}
	}
}

// Issue 7: UniFi named port 8 of a Flex Mini, which has five.
func TestClientOnAPortTheSwitchLacks(t *testing.T) {
	const mini = "02:00:00:00:00:55"
	parse := func(port int) (model.FDBEntry, *collector.Snapshot) {
		t.Helper()
		raw := load(t)
		raw[FileClients] = fmt.Appendf(nil, `{"meta":{"rc":"ok"},"data":[{"mac":"02:00:00:00:0f:01","is_wired":true,"sw_mac":%q,"sw_port":%d}]}`, mini, port)
		snap, err := Parse("u", raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.FDB) != 1 {
			t.Fatalf("FDB = %+v", snap.FDB)
		}
		return snap.FDB[0], snap
	}
	if e, _ := parse(5); e.NoSuchPort {
		t.Error("port 5 is there")
	}
	e, snap := parse(8)
	if !e.NoSuchPort || !slices.ContainsFunc(snap.Warnings, func(w string) bool { return strings.Contains(w, "port 8") }) {
		t.Errorf("entry %+v, warnings %v", e, snap.Warnings)
	}
	if !slices.ContainsFunc(snap.Devices, func(d model.Device) bool { return d.Key == "client:02:00:00:00:0f:01" }) {
		t.Error("the client itself must stay")
	}
}

// A client's name ends where the bytes it sends after it begin; an alias is as someone typed it.
func TestClientNameWithJunk(t *testing.T) {
	raw := load(t)
	raw[FileClients] = []byte(`{"meta":{"rc":"ok"},"data":[
		{"mac":"02:00:00:00:0f:01","hostname":"humidifier-01\ufffd\u0002\u00108\ufffd","ip":"10.0.0.41","dhcpend_time":60},
		{"mac":"02:00:00:00:0f:02","hostname":"\u0000","name":"Alias","ip":"10.0.0.42","dhcpend_time":60}]}`)
	snap, err := Parse("u", raw)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range snap.Devices {
		got[d.Key] = d.Name + "/" + d.Hostname
	}
	if got["client:02:00:00:00:0f:01"] != "humidifier-01/humidifier-01" || got["client:02:00:00:00:0f:02"] != "Alias/" {
		t.Errorf("names = %v", got)
	}
}
