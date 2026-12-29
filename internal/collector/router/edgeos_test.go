package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const edFixture = "edgeos/synthetic-3.0"

func TestParseEdgeOS(t *testing.T) {
	snap, err := ParseEdgeOS("edge", load(t, edFixture))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.Name != "edge-01" || r.Vendor != "Ubiquiti" || r.Model != "EdgeRouter X" || r.OSVersion != "3.0.0" ||
		r.MgmtIP != "10.0.0.1" || len(r.MACs) != 6 {
		t.Fatalf("router = %+v", r)
	}
	if len(snap.Updates) != 1 || snap.Updates[0].Latest != "3.0.1" {
		t.Errorf("updates = %+v", snap.Updates)
	}
	for name, want := range map[string]struct {
		up     bool
		speed  int
		kind   model.InterfaceKind
		bridge string
	}{
		"eth0": {true, 1000, model.IfEthernet, ""}, "eth1": {true, 1000, model.IfEthernet, "switch0"},
		"eth2": {false, 0, model.IfEthernet, "switch0"}, "eth3": {false, 0, model.IfEthernet, "switch0"},
		"switch0": {true, 1000, model.IfBridge, ""}, "switch0.20": {true, 0, model.IfVLAN, ""},
		"pppoe0": {false, 0, model.IfVirtual, ""},
	} {
		p := iface(snap, deviceKey, name)
		if p == nil || p.OperUp != want.up || p.SpeedMbps != want.speed || p.Kind != want.kind || p.Bridge != want.bridge {
			t.Errorf("%s = %+v", name, p)
		}
	}
	if iface(snap, deviceKey, "lo") != nil {
		t.Error("loopback listed")
	}

	ri := snap.Routers[0]
	if len(ri.Networks) != 4 {
		t.Fatalf("networks = %+v", ri.Networks)
	}
	if n := network(ri, "Internet"); n == nil || n.Role != model.RoleWAN || n.Gateway != "203.0.113.1" || n.Address != "203.0.113.20" {
		t.Errorf("WAN = %+v", n)
	}
	// Hairpin NAT goes out of the LAN: that doesn't make it a WAN.
	if n := network(ri, "LAN"); n == nil || n.Role != model.RoleLAN || n.CIDR != "10.0.0.0/24" || n.DHCPStart != "10.0.0.50" || n.DHCPEnd != "10.0.0.199" {
		t.Errorf("LAN = %+v", n)
	}
	if n := network(ri, "IoT"); n == nil || n.VLAN != 20 || n.Parent != "switch0" || n.DHCPStart != "" { // its DHCP server is off
		t.Errorf("IoT = %+v", n)
	}
	if h := health(snap, "Internet"); h == nil || h.Status != model.HealthOK {
		t.Errorf("Internet = %+v", h)
	}
	if h := health(snap, "pppoe0"); h == nil || h.Status != model.HealthDegraded || h.Reasons[0] != "WAN down" {
		t.Errorf("pppoe0 = %+v", h)
	}

	// The reservation once (it has a lease too), the lease that ran out not.
	if len(ri.Leases) != 2 || !ri.Leases[0].Static || ri.Leases[0].Hostname != "nas-01" || ri.Leases[1].Hostname != "laptop-01" ||
		ri.Leases[1].Network != "LAN" || ri.Leases[1].Expires == nil {
		t.Errorf("leases = %+v", ri.Leases)
	}

	fw := map[string]model.Forward{}
	for _, f := range ri.Forwards {
		fw[f.ExtPort] = f
	}
	if len(ri.Forwards) != 3 {
		t.Fatalf("forwards = %+v", ri.Forwards)
	}
	if f := fw["27015-27020"]; f.Name != "game server" || f.Protocol != "tcp/udp" || f.Interface != "eth0" || f.IntIP != "10.0.0.20" || !f.Enabled {
		t.Errorf("port forward = %+v", f)
	}
	if f := fw["80,443"]; f.FromNet != "198.51.100.7,198.51.100.8" || f.ExtIP != "" || !f.Enabled {
		t.Errorf("NAT rule with groups = %+v", f)
	}
	if f := fw["2222"]; f.Enabled || f.IntPort != "22" {
		t.Errorf("disabled rule = %+v", f)
	}
	if ri.UPnP == nil || !ri.UPnP.Enabled || !ri.UPnP.MappingsUnknown {
		t.Errorf("upnp = %+v", ri.UPnP)
	}
}

// When the line drops, the route and the address go: it must still be a WAN.
func TestEdgeOSWANDown(t *testing.T) {
	for name, tc := range map[string]struct{ routes, live, want string }{
		"no link":    {`{"success":"1","output":[]}`, `"up":"true","l1up":"false"`, "WAN down"},
		"no address": {`{"success":"1","output":[]}`, `"up":"true","l1up":"true"`, "no address from the provider"},
		"no route":   {`{"success":"1","output":[]}`, `"up":"true","l1up":"true","addresses":["203.0.113.20/24"]`, "no route to the internet"},
	} {
		raw := load(t, edFixture)
		raw[EdRoutes] = []byte(tc.routes)
		raw[EdLive] = []byte(`{"interfaces":{"eth0":{` + tc.live + `}}}`)
		snap, err := ParseEdgeOS("edge", raw)
		if err != nil {
			t.Fatal(err)
		}
		if h := health(snap, "Internet"); h == nil || h.Status != model.HealthDegraded || h.Reasons[0] != tc.want {
			t.Errorf("%s: %+v", name, h)
		}
	}
	// A fixed address whose gateway is set on the System tab, and no forwards.
	raw := load(t, edFixture)
	raw[EdConfig] = []byte(`{"success":true,"GET":{"system":{"gateway-address":"203.0.113.1"},
		"interfaces":{"ethernet":{"eth0":{"address":["203.0.113.20/24"],"description":"Internet"}}}}}`)
	raw[EdRoutes] = []byte(`{"success":"1","output":[]}`)
	raw[EdLive] = []byte(`{"interfaces":{"eth0":{"up":"true","l1up":"false","addresses":["203.0.113.20/24"]}}}`)
	if snap, err := ParseEdgeOS("edge", raw); err != nil || health(snap, "Internet") == nil || health(snap, "Internet").Reasons[0] != "WAN down" {
		t.Errorf("gateway-address: %+v, %v", snap, err)
	}
	// Routes not read: nothing is said about the WAN, so what was known stays.
	raw = load(t, edFixture)
	delete(raw, EdRoutes)
	if snap, err := ParseEdgeOS("edge", raw); err != nil || len(snap.Health) != 0 || len(snap.HealthRead) != 0 {
		t.Errorf("without routes: %+v, %v", snap, err)
	}
}

func TestEdVersion(t *testing.T) {
	for in, want := range map[string]string{
		"EdgeRouter.ER-e50.v3.0.1.5862409.251030.1200":          "3.0.1",
		"EdgeRouter.ER-e50.v2.0.9-hotfix.7.5622731.230615.0857": "2.0.9-hotfix.7",
		"": "", "nonsense": "",
	} {
		if got := edVersion(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func TestNextLive(t *testing.T) {
	want := `{"interfaces":{"eth0":{}}}`
	stream := `21` + "\n" + `{"system-stats":{"a":1}}` + `26` + "\n" + want
	// Whatever way it is cut into frames, the message comes out whole.
	for cut := range len(stream) {
		var buf []byte
		var got json.RawMessage
		for _, part := range []string{stream[:cut], stream[cut:]} {
			var err error
			if got, buf, err = nextLive(append(buf, part...)); err != nil {
				t.Fatalf("cut at %d: %v", cut, err)
			}
		}
		if string(got) != want {
			t.Errorf("cut at %d: %q", cut, got)
		}
	}
	if _, _, err := nextLive([]byte("5\n<html>")); err == nil {
		t.Error("a page was taken for an answer")
	}
}

// fakeEdge is an EdgeRouter that serves the fixture.
type fakeEdge struct {
	t        *testing.T
	old      bool // EdgeOS 2: the login form on "/"
	level    string
	session  string // the one it takes now
	logins   int
	fails    string                                            // a data.json name it answers success 0 to
	forgot   func(w http.ResponseWriter, r *http.Request) bool // answers a session it doesn't know; false: 403
	requests []string
}

func (f *fakeEdge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
	file := func(name string) []byte {
		b, err := os.ReadFile(path.Join("../../../testdata", edFixture, name))
		if err != nil {
			f.t.Error(err)
		}
		return b
	}
	login := edLogin
	if f.old {
		login = edLoginOld
	}
	if r.Method == http.MethodPost {
		if r.URL.Path != login {
			http.NotFound(w, r)
			return
		}
		if r.FormValue("username") != "rackward" || r.FormValue("password") != "pw" {
			if !f.old { // the old form just shows itself again
				http.Error(w, `{"error":"wrong"}`, http.StatusForbidden)
			}
			return
		}
		f.logins++
		f.session = fmt.Sprintf("s%d", f.logins)
		http.SetCookie(w, &http.Cookie{Name: edCookie, Value: f.session, Path: "/"})
		if f.old {
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusSeeOther)
		}
		return
	}
	if c, err := r.Cookie(edCookie); err != nil || c.Value != f.session {
		if f.forgot == nil || !f.forgot(w, r) {
			http.Error(w, "no", http.StatusForbidden)
		}
		return
	}
	switch data := r.URL.Query().Get("data"); {
	case r.URL.Path == "/api/info":
		_, _ = w.Write([]byte(strings.Replace(string(file(EdInfo)), "operator", f.level, 1)))
	case r.URL.Path == "/api/edge/get.json":
		_, _ = w.Write(file(EdConfig))
	case data != "" && data == f.fails:
		_, _ = io.WriteString(w, `{"success":"0","error":"Unknown data type"}`)
	case r.URL.Path == "/api/edge/data.json":
		_, _ = w.Write(file(map[string]string{"sys_info": EdSys, "routes": EdRoutes, "dhcp_leases": EdLeases}[data]))
	case r.URL.Path == "/ws/stats":
		up := websocket.Upgrader{} // checks that Origin is this host
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			f.t.Error(err)
			return
		}
		defer func() { _ = ws.Close() }()
		_, msg, err := ws.ReadMessage()
		if want, _ := edSubscribe(f.session); err != nil || string(msg) != string(want) {
			f.t.Errorf("subscribed with %q, %v", msg, err)
			return
		}
		b := file(EdLive)
		b = append([]byte(fmt.Sprintf("%d\n", len(b))), b...)
		_ = ws.WriteMessage(websocket.TextMessage, b[:100])
		_ = ws.WriteMessage(websocket.TextMessage, b[100:])
	default:
		http.NotFound(w, r)
	}
}

func newEdge(t *testing.T, f *fakeEdge, pass string) *EdgeOS {
	t.Helper()
	f.t = t
	if f.level == "" {
		f.level = "operator"
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := NewEdgeOS(config.EdgeOS{Common: config.Common{Name: "edge", URL: srv.URL}, Username: "rackward", Password: pass}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, at, _ := readStamp(load(t, edFixture))
	c.now = func() time.Time { return at } // the fixture's leases run out
	return c
}

func TestEdgeOSFetch(t *testing.T) {
	for _, old := range []bool{false, true} {
		f := &fakeEdge{old: old}
		c := newEdge(t, f, "pw")
		raw, err := c.Fetch(context.Background())
		if err != nil {
			t.Fatalf("old %v: %v", old, err)
		}
		for name, b := range raw {
			if strings.Contains(string(b), "HUNTER2") {
				t.Errorf("%s keeps a password", name)
			}
		}
		// What Fetch keeps reads the same as what the router sent.
		snap, err := c.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Routers[0].Forwards) != 3 || len(snap.Routers[0].Leases) != 2 || len(snap.Routers[0].Missing) != 0 {
			t.Errorf("parsed = %+v", snap.Routers[0])
		}
		// The session is kept, and made anew when the router forgot it.
		if _, err := c.Fetch(context.Background()); err != nil || f.logins != 1 {
			t.Errorf("second read: %d logins, %v", f.logins, err)
		}
		f.session = "restarted"
		if _, err := c.Fetch(context.Background()); err != nil || f.logins != 2 {
			t.Errorf("after a restart: %d logins, %v", f.logins, err)
		}
		for _, r := range f.requests {
			if !strings.HasPrefix(r, "GET ") && r != "POST "+edLogin && r != "POST "+edLoginOld {
				t.Errorf("sent %s", r)
			}
		}
	}
}

func TestEdgeOSWrongPassword(t *testing.T) {
	for _, old := range []bool{false, true} {
		f := &fakeEdge{old: old}
		c := newEdge(t, f, "wrong")
		if _, err := c.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "refused the login") {
			t.Errorf("old %v: %v", old, err)
		}
	}
}

// A part EdgeOS says it can't give is listed; the rest is read.
func TestEdgeOSMissingPart(t *testing.T) {
	c := newEdge(t, &fakeEdge{fails: "dhcp_leases"}, "pw")
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m := snap.Routers[0].Missing; !slices.Equal(m, []string{"dhcp leases: the router says it failed"}) {
		t.Errorf("missing = %q", m)
	}
}

// The client can't change anything, whatever asks it to.
func TestEdgeOSReadOnly(t *testing.T) {
	f := &fakeEdge{}
	c := newEdge(t, f, "pw")
	for _, p := range []string{"/api/edge/set.json", "/api/edge/delete.json", "/api/edge/batch.json", "/api/edge/operation/reboot.json"} {
		req, _ := http.NewRequest(http.MethodPost, c.base.String()+p, strings.NewReader("{}"))
		if _, _, err := httpx.Do(c.hc, req); err == nil {
			t.Errorf("POST %s left", p)
		}
	}
	if len(f.requests) != 0 {
		t.Errorf("sent %v", f.requests)
	}
}

var _ collector.Fetcher = (*EdgeOS)(nil)

// A part with nothing in it can be "", wherever an object is expected.
func TestEdgeOSEmptyParts(t *testing.T) {
	raw := load(t, edFixture)
	for file, s := range map[string]string{
		EdConfig: `{"success":true,"GET":{"system":{"host-name":"edge-01"},"protocols":"","firewall":{"group":""},"port-forward":"",
			"interfaces":{"ethernet":{"eth0":{"address":["dhcp"],"switch-port":""},"eth1":""}},
			"service":{"dhcp-server":"","nat":{"rule":{"1":{"type":"destination","disable":"","source":"","destination":{"group":"","port":"80"}}}}}}}`,
		EdSys:    `{"success":"1","output":""}`,
		EdRoutes: `{"success":"1","output":""}`,
		EdLeases: `{"success":"1","output":""}`,
		EdLive:   `{"interfaces":{"eth0":{"up":"true","addresses":""},"eth1":""}}`,
	} {
		b, err := reencode([]byte(s), EdgeOSWireType(file))
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		raw[file] = b
	}
	snap, err := ParseEdgeOS("edge", raw)
	if err != nil {
		t.Fatal(err)
	}
	if f := snap.Routers[0].Forwards; len(f) != 1 || f[0].Enabled || f[0].ExtPort != "80" {
		t.Errorf("forwards = %+v", f)
	}
}

// An EdgeRouter X with its ports in one switch and five VLANs on it.
func TestParseEdgeOSRecorded(t *testing.T) {
	snap, err := ParseEdgeOS("edge", load(t, "edgeos/3.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	var ports, up int
	for _, i := range snap.Interfaces {
		if i.DeviceKey == deviceKey && i.Kind.IsPhysical() {
			ports++
			if i.OperUp {
				up++
			} else if i.SpeedMbps != 0 { // EdgeOS says 10 for a port without a cable
				t.Errorf("%s is down at %d Mbps", i.Name, i.SpeedMbps)
			}
		}
	}
	if ports != 5 || up != 2 {
		t.Errorf("%d of %d physical ports up, want 2 of 5", up, ports)
	}
	ri := snap.Routers[0]
	roles, pools, static := map[string]int{}, 0, 0
	for _, n := range ri.Networks {
		roles[n.Role]++
		if n.DHCPStart != "" {
			pools++
		}
	}
	for _, l := range ri.Leases {
		if l.Static {
			static++
		}
	}
	if roles[model.RoleLAN] != 2 || roles[model.RoleWAN] != 1 || pools != 2 || len(ri.Leases) != 6 || static != 4 ||
		len(ri.Forwards) != 0 || len(ri.Missing) != 0 {
		t.Errorf("networks %v, %d pools, %d leases (%d reserved), %d forwards, missing %q", roles, pools, len(ri.Leases), static, len(ri.Forwards), ri.Missing)
	}
	if len(snap.Health) != 1 || snap.Health[0].Status != model.HealthOK {
		t.Errorf("health = %+v", snap.Health)
	}
}

// EdgeOS has no ARP table, so its leases only name what another source finds
// (its own over SNMP: decision 0181).
func TestEdgeOSNames(t *testing.T) {
	snap, err := ParseEdgeOS("edge", load(t, edFixture))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"nas-01": model.NameChosen, "laptop-01": model.NameLease}
	if len(snap.Names) != len(want) {
		t.Fatalf("names = %+v", snap.Names)
	}
	for _, n := range snap.Names {
		if n.Rank != want[n.Name] || n.MAC == "" || n.IP == "" {
			t.Errorf("name = %+v", n)
		}
	}
}

// However the router turns down a session it forgot, the next read logs in again.
func TestEdgeOSForgottenSession(t *testing.T) {
	for name, forgot := range map[string]func(w http.ResponseWriter, r *http.Request) bool{
		"redirect": func(w http.ResponseWriter, r *http.Request) bool {
			http.Redirect(w, r, "/", http.StatusFound)
			return true
		},
		"login page": func(w http.ResponseWriter, _ *http.Request) bool { _, _ = io.WriteString(w, "<html>"); return true },
	} {
		f := &fakeEdge{forgot: forgot}
		c := newEdge(t, f, "pw")
		for range 2 {
			if _, err := c.Fetch(context.Background()); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			f.session = "restarted"
		}
		if f.logins != 2 {
			t.Errorf("%s: %d logins, want 2", name, f.logins)
		}
	}
}

// Only a NAT rule for traffic from outside opens something to the internet.
func TestEdgeOSInsideNAT(t *testing.T) {
	raw := load(t, edFixture)
	rule := `{"type":"destination","inbound-interface":"%s","protocol":"udp","destination":{"port":"53"},"inside-address":{"address":"10.0.0.5"}%s}`
	raw[EdConfig] = []byte(`{"success":true,"GET":{"interfaces":{"ethernet":{"eth0":{"address":["dhcp"]}},"switch":{"switch0":{"address":["10.0.0.1/24"]}}},
		"service":{"nat":{"rule":{"1":` + fmt.Sprintf(rule, "switch0", "") + `,"2":` + fmt.Sprintf(rule, "eth0", `,"exclude":null`) +
		`,"3":` + fmt.Sprintf(rule, "eth0", "") + `,"4":` + fmt.Sprintf(rule, "eth+", "") + `}}}}}`)
	snap, err := ParseEdgeOS("edge", raw)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range snap.Routers[0].Forwards {
		got = append(got, f.Interface)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"eth+", "eth0"}) {
		t.Errorf("forwards from %q", got)
	}
}

// With an SNMP community the ARP table comes along; when SNMP doesn't answer,
// the rest is still read and the clients keep their last state.
func TestEdgeOSARP(t *testing.T) {
	c := newEdge(t, &fakeEdge{}, "pw")
	var fail error
	c.arp = func(context.Context) ([]collector.Seen, error) {
		return []collector.Seen{{IP: "10.0.0.60", MAC: "02:00:00:00:00:60"}, {IP: "203.0.113.1", MAC: "02:00:00:00:00:61"}}, fail
	}
	s, err := c.Collect(context.Background())
	if err != nil || device(s, "client:02:00:00:00:00:60") == nil || device(s, "client:02:00:00:00:00:61") != nil || len(s.Unread) != 0 {
		t.Fatalf("%v: %+v, unread %v", err, s.Devices, s.Unread)
	}
	fail = io.ErrUnexpectedEOF
	if s, err = c.Collect(context.Background()); err != nil || len(s.Devices) != 1 || !slices.Equal(s.Unread, []string{"client:"}) || len(s.Warnings) != 1 {
		t.Fatalf("%v: %+v, unread %v, %v", err, s.Devices, s.Unread, s.Warnings)
	}
}
