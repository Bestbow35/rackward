package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func health(s *collector.Snapshot, name string) *model.Health {
	for i := range s.Health {
		if s.Health[i].Name == name {
			return &s.Health[i]
		}
	}
	return nil
}

func TestParseOPNsense(t *testing.T) {
	snap, err := ParseOPNsense("fw", load(t, "opnsense/synthetic-26.1"))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.Name != "fw-lab-01" || r.OS != "OPNsense" || r.OSVersion != "26.1.2" || r.MgmtIP != "10.0.0.2" {
		t.Fatalf("router = %+v", r)
	}
	if v := iface(snap, deviceKey, "vlan01"); v == nil || v.Kind != model.IfVLAN || v.NativeVLAN != 30 || v.MAC != "" || v.Label != "IoT" {
		t.Errorf("vlan01 = %+v", v)
	}
	if iface(snap, deviceKey, "lo0") != nil || iface(snap, deviceKey, "pflog0") != nil {
		t.Error("loopback / pflog listed as ports")
	}
	ri := snap.Routers[0]
	if len(ri.Networks) != 4 { // WAN, LAN, IoT, WG (igb2 isn't assigned)
		t.Fatalf("networks = %+v", ri.Networks)
	}
	if n := network(ri, "WAN"); n == nil || n.Role != model.RoleWAN || n.Gateway != "10.0.0.1" || n.CIDR != "10.0.0.0/24" {
		t.Errorf("WAN = %+v", n)
	}
	if n := network(ri, "IoT"); n == nil || n.VLAN != 30 || n.Parent != "igb1" || n.Role != model.RoleLAN {
		t.Errorf("IoT = %+v", n)
	}
	if n := network(ri, "WG"); n == nil || n.Role != model.RoleVPN {
		t.Errorf("WG = %+v", n)
	}
	// Gateways: online ok, packet loss a warning with the figure, "~" read as unknown numbers.
	if g := health(snap, "WAN_DHCP"); g == nil || g.Status != model.HealthOK || g.Detail["delay_ms"] != 0.4 {
		t.Errorf("WAN_DHCP = %+v", g)
	}
	if g := health(snap, "WAN2_GW"); g == nil || g.Status != model.HealthWarning || g.Reasons[0] != "packet loss 22 %" {
		t.Errorf("WAN2_GW = %+v", g)
	}
	if g := health(snap, "WG_GW"); g == nil || g.Detail["address"] != nil || g.Detail["loss_pct"] != nil {
		t.Errorf("WG_GW = %+v", g)
	}
	// ARP: the expired entry is left out.
	if c := device(snap, "client:02:00:00:00:60:21"); c == nil || c.Name != "nas-01" {
		t.Errorf("arp host = %+v", c)
	}
	if device(snap, "client:02:00:00:00:30:05") != nil {
		t.Error("expired ARP entry became a host")
	}
	if len(ri.Leases) != 2 || !ri.Leases[1].Static || ri.Leases[1].Network != "LAN" ||
		!ri.Leases[0].Expires.Equal(time.Unix(1795608600, 0)) {
		t.Errorf("leases = %+v", ri.Leases)
	}
	if len(ri.Forwards) != 2 {
		t.Fatalf("forwards = %+v", ri.Forwards)
	}
	f := ri.Forwards[1] // keys sort: wan|tcp|… before wan|tcp/udp|…
	if f.Name != "nas web" || f.ExtPort != "443" || f.ExtIP != "" || f.IntIP != "10.0.60.21" || f.IntPort != "8443" || !f.Enabled {
		t.Errorf("forward = %+v", f)
	}
	if g := ri.Forwards[0]; g.Protocol != "tcp/udp" || g.ExtPort != "5000-5010" || g.FromNet != "10.0.0.0/24" || g.Enabled {
		t.Errorf("range = %+v", g)
	}
	if len(ri.Peers) != 2 {
		t.Fatalf("peers = %+v", ri.Peers)
	}
	for _, p := range ri.Peers {
		switch p.Kind {
		case "wireguard":
			if p.Name != "phone-02" || p.Tunnel != "wg1" || !p.Connected || len(p.Addresses) != 1 {
				t.Errorf("wg peer = %+v", p)
			}
		case "openvpn":
			if p.ID != "laptop-02" || p.Tunnel != "roadwarrior" || !p.Connected || p.Addresses[0] != "10.0.97.2" {
				t.Errorf("ovpn peer = %+v", p)
			}
		}
	}
}

func TestParsePfSense(t *testing.T) {
	snap, err := ParsePfSense("pf", load(t, "pfsense/synthetic-rest-v2"))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.Name != "pf-lab-01" || r.OS != "pfSense" || r.OSVersion != "2.7.2" || r.MgmtIP != "10.0.0.3" {
		t.Fatalf("router = %+v", r)
	}
	if p := iface(snap, deviceKey, "igc0"); p == nil || p.SpeedMbps != 2500 || p.MAC != "02:00:00:00:03:01" {
		t.Errorf("igc0 = %+v", p)
	}
	ri := snap.Routers[0]
	if len(ri.Networks) != 3 { // the disabled SPARE isn't one
		t.Fatalf("networks = %+v", ri.Networks)
	}
	if n := network(ri, "GUEST"); n == nil || n.VLAN != 40 || n.Parent != "igc1" || n.CIDR != "10.0.40.0/24" {
		t.Errorf("GUEST = %+v", n)
	}
	if n := network(ri, "WAN"); n == nil || n.Role != model.RoleWAN || n.Gateway != "10.0.0.1" {
		t.Errorf("WAN = %+v", n)
	}
	if g := health(snap, "LTE_BACKUP"); g == nil || g.Status != model.HealthDegraded || g.Reasons[0] != "gateway down" {
		t.Errorf("LTE_BACKUP = %+v", g)
	}
	if g := health(snap, "WAN_DHCP"); g == nil || g.Status != model.HealthOK {
		t.Errorf("WAN_DHCP = %+v", g)
	}
	// ARP: "?" is no name, the lease's name wins, the expired entry is left out.
	if c := device(snap, "client:02:00:00:00:00:01"); c == nil || c.Name != "" {
		t.Errorf("upstream = %+v", c)
	}
	if c := device(snap, "client:02:00:00:00:70:15"); c == nil || c.Name != "printer-01" {
		t.Errorf("printer = %+v", c)
	}
	if device(snap, "client:02:00:00:00:70:16") != nil {
		t.Error("expired ARP entry became a host")
	}
	// Leases: the expired one dropped, the static one kept without an expiry.
	if len(ri.Leases) != 2 || !ri.Leases[0].Static || ri.Leases[0].Expires != nil || ri.Leases[1].Expires == nil {
		t.Errorf("leases = %+v", ri.Leases)
	}
	if len(ri.Forwards) != 1 || ri.Forwards[0].ExtPort != "32400" || ri.Forwards[0].ExtIP != "" || ri.Forwards[0].Name != "plex" {
		t.Errorf("forwards = %+v", ri.Forwards)
	}
	if len(ri.Peers) != 2 {
		t.Fatalf("peers = %+v", ri.Peers)
	}
	for _, p := range ri.Peers {
		if p.Kind == "wireguard" && (p.Endpoint != "10.0.0.55:51820" || p.Connected || !p.StateUnknown || p.Addresses[0] != "10.0.96.2/32") {
			t.Errorf("wg peer = %+v", p)
		}
		if p.Kind == "openvpn" && (p.ID != "laptop-03" || p.LastSeen == nil) {
			t.Errorf("ovpn peer = %+v", p)
		}
	}
}

// fakeREST serves a fixture directory at the endpoints' first paths and
// records every request; a path in deny answers 403, one in gone 404.
type fakeREST struct {
	mu         sync.Mutex
	reqs       []string
	files      map[string]string // path → file
	raw        collector.Raw
	deny, gone map[string]bool
	check      func(*http.Request) bool
}

func newFakeREST(t *testing.T, dir string, eps []endpoint) *fakeREST {
	f := &fakeREST{files: map[string]string{}, raw: load(t, dir), deny: map[string]bool{}, gone: map[string]bool{}}
	for _, ep := range eps {
		f.files[ep.paths[0]] = ep.file
	}
	return f
}

func (f *fakeREST) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	f.mu.Unlock()
	if f.check != nil && !f.check(r) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch file, ok := f.files[r.URL.Path]; {
	case !ok || f.gone[r.URL.Path]:
		http.NotFound(w, r)
	case f.deny[r.URL.Path]:
		w.WriteHeader(http.StatusForbidden)
	default:
		_, _ = w.Write(f.raw[file])
	}
}

func TestOPNsenseFetch(t *testing.T) {
	fx := newFakeREST(t, "opnsense/synthetic-26.1", opnEndpoints)
	fx.check = func(r *http.Request) bool { u, p, ok := r.BasicAuth(); return ok && u == "key" && p == "secret" }
	fx.deny["/api/diagnostics/interface/get_arp"] = true
	fx.gone["/api/firewall/d_nat/search_rule"] = true // before 26.1
	srv := httptest.NewServer(fx)
	defer srv.Close()
	c, err := NewOPNsense(config.OPNsense{Common: config.Common{Name: "fw", URL: srv.URL}, APIKey: "key", APISecret: "secret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range fx.reqs {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("sent %s", r)
		}
	}
	m := string(raw[FileMissing])
	if !strings.Contains(m, "arp table: not allowed (give the user Diagnostics: ARP Table)") ||
		!strings.Contains(m, "forwards: not on this router") {
		t.Errorf("missing = %q", m)
	}
	// The leases endpoint's first path answered: the alternatives weren't tried.
	for _, r := range fx.reqs {
		if strings.Contains(r, "/api/kea/") {
			t.Errorf("tried %s", r)
		}
	}
	snap, err := c.Parse(raw)
	if err != nil || len(snap.Routers[0].Missing) != 2 {
		t.Fatalf("snap = %+v, %v", snap, err)
	}

	bad, _ := NewOPNsense(config.OPNsense{Common: config.Common{Name: "fw", URL: srv.URL}, APIKey: "key", APISecret: "wrong"}, nil)
	if _, err := bad.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("wrong secret: %v", err)
	}
}

func TestPfSenseFetch(t *testing.T) {
	fx := newFakeREST(t, "pfsense/synthetic-rest-v2", pfEndpoints)
	fx.check = func(r *http.Request) bool { return r.Header.Get("X-API-Key") == "k" }
	srv := httptest.NewServer(fx)
	defer srv.Close()
	c, err := NewPfSense(config.PfSense{Common: config.Common{Name: "pf", URL: srv.URL}, APIKey: "k"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(fx.reqs) != len(pfEndpoints) {
		t.Errorf("requests = %v", fx.reqs)
	}
	if len(raw[FileMissing]) != 0 { // configured-only WireGuard peers are a limit, not a missing part
		t.Errorf("missing = %q", raw[FileMissing])
	}
	if _, err := c.Parse(raw); err != nil {
		t.Fatal(err)
	}
}

// Every fixture file decodes through its wire type (the scrubber relies on it).
func TestWireTypes(t *testing.T) {
	for dir, wt := range map[string]func(string) any{
		"openwrt/synthetic-24.10": OpenWrtWireType, "opnsense/synthetic-26.1": OPNsenseWireType,
		"pfsense/synthetic-rest-v2": PfSenseWireType, edFixture: EdgeOSWireType,
	} {
		ents, err := os.ReadDir(path.Join("../../../testdata", dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			n := e.Name()
			if strings.HasSuffix(n, ".json") && wt(n) == nil {
				t.Errorf("%s/%s has no wire type", dir, n)
			}
		}
	}
}
