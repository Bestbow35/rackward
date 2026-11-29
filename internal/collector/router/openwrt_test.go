package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func load(t *testing.T, dir string) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func device(s *collector.Snapshot, key string) *model.Device {
	for i := range s.Devices {
		if s.Devices[i].Key == key {
			return &s.Devices[i]
		}
	}
	return nil
}

func iface(s *collector.Snapshot, dev, name string) *model.Interface {
	for i := range s.Interfaces {
		if s.Interfaces[i].DeviceKey == dev && s.Interfaces[i].Name == name {
			return &s.Interfaces[i]
		}
	}
	return nil
}

func network(ri model.RouterInfo, name string) *model.Network {
	for i := range ri.Networks {
		if ri.Networks[i].Name == name {
			return &ri.Networks[i]
		}
	}
	return nil
}

func healthNamed(s *collector.Snapshot, name string) *model.Health {
	for i := range s.Health {
		if s.Health[i].Name == name {
			return &s.Health[i]
		}
	}
	return nil
}

func healthOf(s *collector.Snapshot, kind model.HealthKind) (out []model.Health) {
	for _, h := range s.Health {
		if h.Kind == kind {
			out = append(out, h)
		}
	}
	return out
}

func TestParseOpenWrt(t *testing.T) {
	snap, err := ParseOpenWrt("gw", load(t, "openwrt/synthetic-24.10"))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.Kind != model.KindRouter || r.Name != "gw-lab-01" || r.OS != "OpenWrt" || r.OSVersion != "24.10.4" ||
		r.MgmtIP != "10.0.0.140" || !r.MayBeGuest || r.Observed {
		t.Fatalf("router = %+v", r)
	}
	// The bridge and its VLAN share eth1's MAC: only eth1 carries it.
	if e := iface(snap, deviceKey, "eth1"); e == nil || e.MAC != "02:00:00:00:01:02" || e.Bridge != "br-lan" || e.SpeedMbps != 10000 {
		t.Errorf("eth1 = %+v", e)
	}
	if b := iface(snap, deviceKey, "br-lan"); b == nil || b.MAC != "" || b.Kind != model.IfBridge || b.Label != "lan" {
		t.Errorf("br-lan = %+v", b)
	}
	if v := iface(snap, deviceKey, "br-lan.20"); v == nil || v.Kind != model.IfVLAN || v.NativeVLAN != 20 {
		t.Errorf("br-lan.20 = %+v", v)
	}
	if len(r.MACs) != 2 {
		t.Errorf("router MACs = %v", r.MACs)
	}

	ri := snap.Routers[0]
	if ri.Source != "gw" || ri.Kind != KindOpenWrt || ri.DeviceKey != deviceKey {
		t.Errorf("router info = %+v", ri)
	}
	if n := network(ri, "wan"); n == nil || n.Role != model.RoleWAN || n.Address != "10.0.0.140" || n.Gateway != "10.0.0.1" ||
		n.CIDR != "10.0.0.0/24" || n.DHCPStart != "" {
		t.Errorf("wan = %+v", n)
	}
	if n := network(ri, "lan"); n == nil || n.Role != model.RoleLAN || n.CIDR != "10.0.50.0/24" ||
		n.DHCPStart != "10.0.50.100" || n.DHCPEnd != "10.0.50.249" {
		t.Errorf("lan = %+v", n)
	}
	if n := network(ri, "iot"); n == nil || n.VLAN != 20 || n.Parent != "br-lan" || n.DHCPStart != "10.0.20.50" {
		t.Errorf("iot = %+v", n)
	}
	if n := network(ri, "wg0"); n == nil || n.Role != model.RoleVPN {
		t.Errorf("wg0 = %+v", n)
	}
	if network(ri, "loopback") != nil {
		t.Error("loopback listed as a network")
	}

	// Forwards: DNAT redirects only (the SNAT rule isn't one), disabled kept as disabled.
	if len(ri.Forwards) != 3 {
		t.Fatalf("forwards = %+v", ri.Forwards)
	}
	byName := map[string]model.Forward{}
	for _, f := range ri.Forwards {
		byName[f.Name] = f
	}
	if f := byName["radarr"]; f.Protocol != "tcp" || f.ExtPort != "7878" || f.ExtIP != "10.0.0.140" || f.IntIP != "10.0.50.12" ||
		f.IntPort != "7878" || !f.Enabled || f.Interface != "wan" {
		t.Errorf("radarr = %+v", f)
	}
	if f := byName["games"]; f.Enabled || f.Protocol != "tcp/udp" || f.IntPort != "" {
		t.Errorf("games = %+v", f)
	}
	if f := byName["web range"]; f.ExtPort != "8000-8010" || f.FromNet != "10.0.0.0/24" {
		t.Errorf("web range = %+v", f)
	}

	// Leases: expiry from the read time, the reservation marked static, the network named.
	if len(ri.Leases) != 3 {
		t.Fatalf("leases = %+v", ri.Leases)
	}
	l := ri.Leases[1] // sorted by IP: 10.0.20.57, 10.0.50.12, 10.0.50.30
	at := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	if l.IP != "10.0.50.12" || !l.Static || l.Network != "lan" || l.Expires == nil || !l.Expires.Equal(at.Add(time.Hour)) {
		t.Errorf("lease = %+v", l)
	}
	if l := ri.Leases[2]; l.Expires != nil || l.Hostname != "" {
		t.Errorf("lease without expiry or name = %+v", l)
	}

	// ARP: observed hosts, the router's own MAC left out, names from leases / hints.
	if c := device(snap, "client:02:00:00:00:50:12"); c == nil || !c.Observed || c.Kind != model.KindClient ||
		c.MgmtIP != "10.0.50.12" || c.Name != "radarr" {
		t.Errorf("arp host = %+v", c)
	}
	if c := device(snap, "client:02:00:00:00:00:01"); c == nil || c.Name != "gw-upstream" {
		t.Errorf("upstream = %+v", c)
	}
	if device(snap, "client:02:00:00:00:01:02") != nil {
		t.Error("the router's own MAC became a client")
	}

	// WireGuard: names from the config, connected from the handshake age.
	if len(ri.Peers) != 2 {
		t.Fatalf("peers = %+v", ri.Peers)
	}
	p := ri.Peers[0]
	if p.Name != "phone-01" || !p.Connected || p.Endpoint != "10.0.0.77:51820" || p.RxBytes != 1200 || p.LastSeen == nil {
		t.Errorf("peer = %+v", p)
	}
	if q := ri.Peers[1]; q.Connected || q.Endpoint != "" || q.LastSeen != nil || q.Name != "laptop-01" {
		t.Errorf("idle peer = %+v", q)
	}

	// The WAN as a gateway health item (wan6, IPv6 and down, isn't one), and the WireGuard tunnel watched.
	if g := healthOf(snap, model.HealthGateway); len(g) != 1 || g[0].Name != "wan" || g[0].Status != model.HealthOK ||
		len(healthOf(snap, model.HealthVPN)) != 1 || len(snap.Health) != 2 || len(snap.HealthRead) != 1 {
		t.Errorf("health = %+v", snap.Health)
	}
	// ...and isn't listed as a network either (a red "WAN" with no address reads like an outage).
	if n := network(ri, "wan6"); n != nil {
		t.Errorf("wan6 = %+v", n)
	}

	// netifd says "Network device" for nearly everything: the kind comes from devtype.
	for name, want := range map[string]model.InterfaceKind{"eth0": model.IfEthernet, "br-lan": model.IfBridge,
		"br-lan.20": model.IfVLAN, "wg0": model.IfVirtual} {
		if x := iface(snap, deviceKey, name); x == nil || x.Kind != want {
			t.Errorf("%s = %+v, want kind %s", name, x, want)
		}
	}
}

func TestOwKind(t *testing.T) {
	for _, c := range []struct {
		devtype, typ string
		want         model.InterfaceKind
	}{
		{"ethernet", "Network device", model.IfEthernet}, {"dsa", "Network device", model.IfEthernet},
		{"wireguard", "Network device", model.IfVirtual}, {"tunnel", "Network device", model.IfVirtual},
		{"8021q", "VLAN", model.IfVLAN}, {"bridge", "bridge", model.IfBridge}, {"wlan", "Network device", model.IfWireless},
		{"", "Network device", model.IfEthernet}, {"", "VLAN", model.IfVLAN}, {"", "bridge", model.IfBridge},
	} {
		if got := owKind(c.devtype, c.typ); got != c.want {
			t.Errorf("owKind(%q, %q) = %s, want %s", c.devtype, c.typ, got, c.want)
		}
	}
}

func TestOpenWrtWANDown(t *testing.T) {
	raw := load(t, "openwrt/synthetic-24.10")
	raw[OwIfaces] = []byte(strings.Replace(string(raw[OwIfaces]),
		`"interface": "wan", "up": true`, `"interface": "wan", "up": false`, 1))
	snap, err := ParseOpenWrt("gw", raw)
	if err != nil {
		t.Fatal(err)
	}
	if g := healthOf(snap, model.HealthGateway); len(g) != 1 || g[0].Status != model.HealthDegraded || g[0].Reasons[0] != "WAN down" {
		t.Errorf("health = %+v", snap.Health)
	}
}

// An OpenVPN client's own interface (proto dhcp on tun0, in a masquerading
// zone) is a VPN that is up when its device is: no "WAN down", no zero MAC.
func TestOpenWrtTunnelIsNotWAN(t *testing.T) {
	raw := load(t, "openwrt/synthetic-24.10")
	edit := func(file string, f func(map[string]any)) {
		var m map[string]any
		if err := json.Unmarshal(raw[file], &m); err != nil {
			t.Fatal(err)
		}
		f(m)
		raw[file], _ = json.Marshal(m)
	}
	edit(OwIfaces, func(m map[string]any) {
		m["interface"] = append(m["interface"].([]any), map[string]any{"interface": "vpnout", "up": false, "proto": "dhcp", "device": "tun0"})
	})
	edit(OwDevices, func(m map[string]any) {
		m["tun0"] = map[string]any{"type": "Network device", "devtype": "none", "up": true, "carrier": true, "present": true, "macaddr": "00:00:00:00:00:00",
			"statistics": map[string]any{"rx_bytes": 10, "tx_bytes": 20}}
	})
	edit(OwFirewall, func(m map[string]any) {
		m["values"].(map[string]any)["vpnzone"] = map[string]any{".type": "zone", ".index": 20, "name": "vpn", "network": []any{"vpnout"}, "masq": "1"}
	})
	snap, err := ParseOpenWrt("gw", raw)
	if err != nil {
		t.Fatal(err)
	}
	if n := network(snap.Routers[0], "vpnout"); n == nil || n.Role != model.RoleVPN || !n.Up {
		t.Errorf("tunnel = %+v", n)
	}
	if g := healthOf(snap, model.HealthGateway); len(g) != 1 || g[0].Name != "wan" {
		t.Errorf("gateways = %+v", g)
	}
	v := healthNamed(snap, "vpnout")
	if v == nil || v.Kind != model.HealthVPN || v.Status != model.HealthOK || fmt.Sprint(v.Detail["rx_bytes"], v.Detail["tx_bytes"]) != "10 20" {
		t.Errorf("tunnel health = %+v", v)
	}
	// The tunnel's device is gone (OpenVPN stopped): netifd keeps the interface, down.
	edit(OwDevices, func(m map[string]any) { delete(m, "tun0") })
	if snap, err = ParseOpenWrt("gw", raw); err != nil {
		t.Fatal(err)
	}
	if v := healthNamed(snap, "vpnout"); v == nil || v.Status != model.HealthDegraded || v.Reasons[0] != "down" {
		t.Errorf("dropped tunnel = %+v", v)
	}
	// Switched off on purpose (auto '0'): not watched.
	edit(OwIfaces, func(m map[string]any) {
		l := m["interface"].([]any)
		l[len(l)-1].(map[string]any)["autostart"] = false
	})
	if snap, err = ParseOpenWrt("gw", raw); err != nil {
		t.Fatal(err)
	}
	if v := healthNamed(snap, "vpnout"); v != nil {
		t.Errorf("disabled tunnel = %+v", v)
	}
	if r := device(snap, deviceKey); len(r.MACs) != 2 {
		t.Errorf("router MACs = %v", r.MACs)
	}
}

// The recording from a real router (OpenWrt 24.10 in a VM, scrubbed).
func TestParseOpenWrtRecording(t *testing.T) {
	snap, err := ParseOpenWrt("gw", load(t, "openwrt/24.10"))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.OSVersion != "24.10.2" || !r.MayBeGuest || len(r.MACs) != 2 {
		t.Fatalf("router = %+v", r)
	}
	ri := snap.Routers[0]
	for name, role := range map[string]string{"wan": model.RoleWAN, "lan": model.RoleLAN, "tun0": model.RoleVPN} {
		if n := network(ri, name); n == nil || n.Role != role || !n.Up {
			t.Errorf("%s = %+v", name, n)
		}
	}
	// Recorded while an absent luci-proto-wireguard was still listed as missing.
	if len(ri.Forwards) != 9 || len(ri.Leases) != 8 || len(ri.Missing) != 1 {
		t.Errorf("forwards %d, leases %d, missing %v", len(ri.Forwards), len(ri.Leases), ri.Missing)
	}
	for name, kind := range map[string]model.HealthKind{"wan": model.HealthGateway, "tun0": model.HealthVPN} {
		if h := healthNamed(snap, name); h == nil || h.Kind != kind || h.Status != model.HealthOK {
			t.Errorf("%s health = %+v", name, h)
		}
	}
}

func TestOpenWrtWithoutOptionalParts(t *testing.T) {
	raw := load(t, "openwrt/synthetic-24.10")
	for _, f := range []string{OwDevices, OwFirewall, OwDHCP, OwLeases, OwHints, OwARP, OwWireGuard} {
		delete(raw, f)
	}
	raw[FileMissing] = []byte("dhcp leases: permission denied (add it to the ACL)\n")
	snap, err := ParseOpenWrt("gw", raw)
	if err != nil {
		t.Fatal(err)
	}
	ri := snap.Routers[0]
	// Peers from the config alone: listed, not called connected.
	if len(ri.Peers) != 2 || ri.Peers[0].Connected || !ri.Peers[0].StateUnknown || len(ri.Forwards) != 0 || len(ri.Missing) != 1 {
		t.Errorf("router info = %+v", ri)
	}
	if len(snap.Warnings) != 1 {
		t.Errorf("warnings = %v", snap.Warnings)
	}
	// Without the firewall zones, the interface with the default route is the WAN.
	if n := network(ri, "wan"); n == nil || n.Role != model.RoleWAN {
		t.Errorf("wan = %+v", n)
	}
}

// fakeUbus answers like rpcd, from the fixture files, and records every call.
type fakeUbus struct {
	mu     sync.Mutex
	calls  []string
	raw    collector.Raw
	deny   map[string]bool
	absent map[string]bool // files whose ubus object isn't installed (status 4)
	write  bool
}

func (f *fakeUbus) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/ubus" {
		http.NotFound(w, r)
		return
	}
	b, _ := io.ReadAll(r.Body)
	var req struct {
		Params []json.RawMessage `json:"params"`
	}
	_ = json.Unmarshal(b, &req)
	var sid, obj, method string
	_ = json.Unmarshal(req.Params[0], &sid)
	_ = json.Unmarshal(req.Params[1], &obj)
	_ = json.Unmarshal(req.Params[2], &method)
	var args map[string]any
	_ = json.Unmarshal(req.Params[3], &args)
	f.mu.Lock()
	f.calls = append(f.calls, obj+" "+method)
	f.mu.Unlock()
	reply := func(code int, data any) {
		res := []any{code}
		if data != nil {
			res = append(res, data)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": res})
	}
	if obj == "session" && method == "login" {
		if args["password"] != "pw" {
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1,
				"error": map[string]any{"code": -32002, "message": "Access denied"}})
			return
		}
		perm := []string{"read"}
		if f.write {
			perm = append(perm, "write")
		}
		reply(0, map[string]any{"ubus_rpc_session": "abc", "acls": map[string]any{"access-group": map[string]any{"rackward-read": perm}}})
		return
	}
	if sid != "abc" {
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1,
			"error": map[string]any{"code": -32002, "message": "Access denied"}})
		return
	}
	for _, c := range owCalls {
		if c.object != obj || c.method != method {
			continue
		}
		if fmt.Sprint(args) != fmt.Sprint(c.args) {
			continue
		}
		if f.deny[c.file] {
			reply(6, nil)
			return
		}
		if f.absent[c.file] {
			reply(4, nil)
			return
		}
		if c.file == OwARP {
			reply(0, map[string]string{"data": "IP address       HW type     Flags       HW address            Mask     Device\n" +
				"10.0.50.12       0x1         0x2         02:00:00:00:50:12     *        br-lan\n" +
				"10.0.50.99       0x1         0x0         00:00:00:00:00:00     *        br-lan\n"})
			return
		}
		var v any
		_ = json.Unmarshal(f.raw[c.file], &v)
		reply(0, v)
		return
	}
	reply(3, nil)
}

func TestOpenWrtFetch(t *testing.T) {
	fx := &fakeUbus{raw: load(t, "openwrt/synthetic-24.10"), deny: map[string]bool{OwWireGuard: true}}
	srv := httptest.NewServer(fx)
	defer srv.Close()
	c, err := NewOpenWrt(config.OpenWrt{Common: config.Common{Name: "gw", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// One login, then each call once; the denied one is listed as missing.
	if fx.calls[0] != "session login" || len(fx.calls) != 1+len(owCalls) {
		t.Errorf("calls = %v", fx.calls)
	}
	if !strings.Contains(string(raw[FileMissing]), "wireguard status: permission denied") {
		t.Errorf("missing = %q", raw[FileMissing])
	}
	// /proc/net/arp parsed at fetch; incomplete entries dropped.
	var arp []owARP
	if err := json.Unmarshal(raw[OwARP], &arp); err != nil || len(arp) != 1 || arp[0].MAC != "02:00:00:00:50:12" {
		t.Errorf("arp = %s", raw[OwARP])
	}
	// Second fetch reuses the session.
	if _, err := c.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	logins := 0
	for _, x := range fx.calls {
		if x == "session login" {
			logins++
		}
	}
	if logins != 1 {
		t.Errorf("logins = %d", logins)
	}
	if _, err := c.Parse(raw); err != nil {
		t.Fatal(err)
	}
}

// Values Rackward doesn't read (keys, passwords) are dropped at fetch time.
func TestOpenWrtDropsSecrets(t *testing.T) {
	fx := &fakeUbus{raw: load(t, "openwrt/synthetic-24.10")}
	fx.raw[OwNetwork] = []byte(`{"values": {"wg0": {".type": "interface", ".index": 1, "proto": "wireguard", "private_key": "SECRETKEY="},
		"wan": {".type": "interface", ".index": 2, "proto": "pppoe", "username": "isp-user", "password": "hunter2"}}}`)
	srv := httptest.NewServer(fx)
	defer srv.Close()
	c, _ := NewOpenWrt(config.OpenWrt{Common: config.Common{Name: "gw", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for f, b := range raw {
		for _, s := range []string{"SECRETKEY", "hunter2", "isp-user"} {
			if s == "isp-user" && f == OwConfig {
				continue // the config history keeps settings, only secrets are masked (M20)
			}
			if strings.Contains(string(b), s) {
				t.Errorf("%s keeps %q", f, s)
			}
		}
	}
	cfg := string(raw[OwConfig])
	for _, want := range []string{"option password '[masked", "option private_key '[masked", "option username 'isp-user'", "config interface 'wan'"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
}

func TestOpenWrtLogin(t *testing.T) {
	fx := &fakeUbus{raw: load(t, "openwrt/synthetic-24.10")}
	srv := httptest.NewServer(fx)
	defer srv.Close()
	c, _ := NewOpenWrt(config.OpenWrt{Common: config.Common{Name: "gw", URL: srv.URL}, Username: "rackward", Password: "nope"}, nil)
	if _, err := c.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "login refused") {
		t.Errorf("err = %v", err)
	}
}

func TestOpenWrtCallsAreReads(t *testing.T) {
	reads := map[string]bool{"board": true, "dump": true, "status": true, "get": true, "getDHCPLeases": true,
		"getHostHints": true, "read": true, "getWgInstances": true, "get_status": true}
	for _, c := range owCalls {
		if !reads[c.method] {
			t.Errorf("%s %s isn't a read", c.object, c.method)
		}
	}
	if owAllowed("uci", "set", map[string]any{"config": "network"}) || owAllowed("file", "read", map[string]any{"path": "/etc/shadow"}) ||
		owAllowed("uci", "get", map[string]any{"config": "rpcd"}) {
		t.Error("a call outside the list is allowed")
	}
}

// M17: UPnP mappings and WireGuard servers; luci-app-upnp not installed isn't a missing part.
func TestOpenWrtUPnPAndVPN(t *testing.T) {
	snap, err := ParseOpenWrt("gw", load(t, "openwrt/synthetic-24.10"))
	if err != nil {
		t.Fatal(err)
	}
	ri := snap.Routers[0]
	if len(ri.VPNServers) != 1 || ri.VPNServers[0].Name != "wg0" || ri.VPNServers[0].Port != "51820" {
		t.Errorf("vpn servers %+v", ri.VPNServers)
	}
	u := ri.UPnP
	if u == nil || !u.Enabled || len(u.Mappings) != 2 {
		t.Fatalf("upnp %+v", u)
	}
	if m := u.Mappings[0]; m.Protocol != "udp" || m.ExtPort != "3074" || m.IntIP != "10.0.50.40" || m.Expires == nil {
		t.Errorf("mapping %+v", m)
	}
	if m := u.Mappings[1]; m.ExtPort != "32401" || m.IntPort != "32400" || m.Expires != nil {
		t.Errorf("mapping %+v", m)
	}

	fx := &fakeUbus{raw: load(t, "openwrt/synthetic-24.10"), absent: map[string]bool{OwUPnP: true, OwUPnPCfg: true}}
	srv := httptest.NewServer(fx)
	defer srv.Close()
	c, err := NewOpenWrt(config.OpenWrt{Common: config.Common{Name: "gw", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(raw[FileMissing]) != 0 {
		t.Errorf("not installed isn't missing: %q", raw[FileMissing])
	}
	snap, err = c.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Routers[0].UPnP != nil {
		t.Errorf("no upnpd: UPnP not read, got %+v", snap.Routers[0].UPnP)
	}
}
