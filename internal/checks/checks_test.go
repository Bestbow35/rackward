package checks

import (
	"context"
	"crypto/tls"
	"errors"
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// listen opens a TCP listener on 127.0.0.1 that accepts and closes.
func listen(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return ln, ln.Addr().(*net.TCPAddr).Port
}

// closedPort returns a port nothing listens on.
func closedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return p
}

func TestTCP(t *testing.T) {
	_, port := listen(t)
	r := Run(context.Background(), Check{Kind: KindTCP, Target: "127.0.0.1:" + strconv.Itoa(port), Timeout: time.Second})
	if !r.OK || r.Detail != "connected" {
		t.Fatalf("open port: %+v", r)
	}
	r = Run(context.Background(), Check{Kind: KindTCP, Target: "127.0.0.1:" + strconv.Itoa(closedPort(t)), Timeout: time.Second})
	if r.OK || r.Detail != "connection refused" {
		t.Fatalf("closed port: %+v", r)
	}
}

func TestHTTP(t *testing.T) {
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://192.0.2.1/elsewhere", http.StatusFound)
			return
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()
	for _, tc := range []struct {
		code   int
		path   string
		expect string
		ok     bool
		detail string
	}{
		{200, "/", "", true, "HTTP 200"},
		{401, "/", "", true, "HTTP 401"}, // an auth page: the service answered
		{503, "/", "", false, "HTTP 503 (expected 200-499)"},
		{200, "/redirect", "", true, "HTTP 302"}, // redirects are not followed
		{204, "/", "200", false, "HTTP 204 (expected 200)"},
		{204, "/", "200,204", true, "HTTP 204"},
		{404, "/", "status: 200-299", false, "HTTP 404 (expected status: 200-299)"},
	} {
		code = tc.code
		r := Run(context.Background(), Check{Kind: KindHTTP, Target: srv.URL + tc.path, Expect: tc.expect, Timeout: time.Second})
		if r.OK != tc.ok || r.Detail != tc.detail {
			t.Errorf("code %d %s expect %q: got %+v", tc.code, tc.path, tc.expect, r)
		}
	}
	srv.Close()
	if r := Run(context.Background(), Check{Kind: KindHTTP, Target: srv.URL, Timeout: time.Second}); r.OK {
		t.Errorf("stopped server: %+v", r)
	}
	if r := Run(context.Background(), Check{Kind: KindHTTP, Target: "ftp://x", Timeout: time.Second}); r.OK || !strings.HasPrefix(r.Detail, "bad URL") {
		t.Errorf("bad URL: %+v", r)
	}
	if r := Run(context.Background(), Check{Kind: KindHTTP, Target: "http://127.0.0.1:1/", Expect: "abc"}); r.OK || !strings.Contains(r.Detail, "bad expect") {
		t.Errorf("bad expect: %+v", r)
	}
}

func TestHTTPSSelfSigned(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	r := Run(context.Background(), Check{Kind: KindHTTP, Target: srv.URL, Timeout: 2 * time.Second})
	if r.OK || !strings.HasPrefix(r.Detail, "TLS certificate not trusted") {
		t.Fatalf("verify on: %+v", r)
	}
	r = Run(context.Background(), Check{Kind: KindHTTP, Target: srv.URL, Insecure: true, Timeout: 2 * time.Second})
	if !r.OK {
		t.Fatalf("insecure: %+v", r)
	}
}

func TestTimeout(t *testing.T) {
	// A listener that never accepts at the HTTP level: the request times out.
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	start := time.Now()
	r := Run(context.Background(), Check{Kind: KindHTTP, Target: srv.URL, Timeout: 300 * time.Millisecond})
	if r.OK || r.Detail != "timeout after 300ms" || time.Since(start) > 2*time.Second {
		t.Fatalf("got %+v after %s", r, time.Since(start))
	}
}

func TestICMPLoopback(t *testing.T) {
	r := Run(context.Background(), Check{Kind: KindICMP, Target: "127.0.0.1", Timeout: 2 * time.Second})
	if !r.OK {
		if strings.Contains(r.Detail, "not permitted") {
			t.Skip("ICMP not permitted here: " + r.Detail)
		}
		t.Fatalf("ping 127.0.0.1: %+v", r)
	}
}

func TestNext(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ok, bad := Result{OK: true}, Result{Detail: "connection refused"}
	st, tr := Next(State{}, ok, t0)
	if st.Status != StatusUp || tr != NoChange || !st.Since.Equal(t0) {
		t.Fatalf("first ok: %+v %v", st, tr)
	}
	// Two blips don't make it down; the third failure in a row does, once.
	var trs []Transition
	for i := 1; i <= 4; i++ {
		st, tr = Next(st, bad, t0.Add(time.Duration(i)*time.Minute))
		trs = append(trs, tr)
	}
	if st.Status != StatusDown || st.Fails != 4 || trs[0] != NoChange || trs[1] != NoChange || trs[2] != WentDown || trs[3] != NoChange {
		t.Fatalf("failures: %+v %v", st, trs)
	}
	if !st.Since.Equal(t0.Add(3 * time.Minute)) {
		t.Fatalf("down since %s", st.Since)
	}
	st, tr = Next(st, ok, t0.Add(10*time.Minute))
	if st.Status != StatusUp || st.Fails != 0 || tr != CameBackUp {
		t.Fatalf("recovery: %+v %v", st, tr)
	}
	// A blip, then ok: the count resets.
	st, _ = Next(st, bad, t0.Add(11*time.Minute))
	st, _ = Next(st, ok, t0.Add(12*time.Minute))
	if st.Fails != 0 || st.Status != StatusUp {
		t.Fatalf("reset: %+v", st)
	}
	// Never up, then fails: down after 3 (discovery saw it open, so that's news).
	st = State{}
	for i := 0; i < 3; i++ {
		st, tr = Next(st, bad, t0)
	}
	if st.Status != StatusDown || tr != WentDown {
		t.Fatalf("unknown → down: %+v %v", st, tr)
	}
	// A paused check restarts as unknown.
	if st, _ := Next(State{Status: StatusPaused}, bad, t0); st.Status != StatusUnknown || st.Fails != 1 {
		t.Fatalf("paused: %+v", st)
	}
}

func TestDue(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	min, retry := time.Minute, 20*time.Second
	for _, tc := range []struct {
		name string
		last time.Time
		st   State
		now  time.Time
		due  bool
	}{
		{"never run", time.Time{}, State{}, t0, true},
		{"up, early", t0, State{Status: StatusUp}, t0.Add(30 * time.Second), false},
		{"up, on time", t0, State{Status: StatusUp}, t0.Add(min), true},
		{"failing, retry", t0, State{Status: StatusUp, Fails: 1}, t0.Add(retry), true},
		{"failing, before retry", t0, State{Status: StatusUp, Fails: 2}, t0.Add(10 * time.Second), false},
		{"down: back to the interval", t0, State{Status: StatusDown, Fails: 5}, t0.Add(retry), false},
	} {
		if got := Due(tc.last, tc.st, min, retry, tc.now); got != tc.due {
			t.Errorf("%s: due = %v", tc.name, got)
		}
	}
}

// TestDownWithinThreeMinutes is the M5 Done-when timing: with the default
// 60 s interval and 20 s retry, a service that stops just after a passing
// check is reported down well inside 3 minutes (worst case interval + 2×retry).
func TestDownWithinThreeMinutes(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	interval, retry, tick := 60*time.Second, 20*time.Second, 5*time.Second
	st, last := State{Status: StatusUp}, t0
	stopped := t0.Add(time.Millisecond)
	for now := t0; now.Before(t0.Add(10 * time.Minute)); now = now.Add(tick) {
		if !Due(last, st, interval, retry, now) {
			continue
		}
		last = now
		r := Result{OK: now.Before(stopped)}
		var tr Transition
		if st, tr = Next(st, r, now); tr == WentDown {
			if d := now.Sub(stopped); d > 3*time.Minute || d > interval+2*retry+tick {
				t.Fatalf("down after %s", d)
			}
			return
		}
	}
	t.Fatal("never went down")
}

func TestP95(t *testing.T) {
	if !math.IsNaN(P95(nil)) {
		t.Fatal("empty")
	}
	var xs []float64
	for i := 1; i <= 100; i++ {
		xs = append(xs, float64(101-i))
	}
	if got := P95(xs); got != 95 {
		t.Fatalf("p95 = %v", got)
	}
	if got := P95([]float64{3}); got != 3 {
		t.Fatalf("one value = %v", got)
	}
}

func TestTargets(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "h", Kind: model.KindServer, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "g1", Name: "web", GuestKind: model.GuestLXC, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "g2", Name: "off", GuestKind: model.GuestVM, Status: model.StatusDown}, Present: true},
			{Device: model.Device{ID: "g3", Name: "gone", GuestKind: model.GuestVM, Status: model.StatusUp}, Present: false},
			{Device: model.Device{ID: "g4", Name: "noip", GuestKind: model.GuestVM, Status: model.StatusUp}, Present: true},
		},
		Addresses: []model.Address{
			{DeviceID: "h", IP: "10.0.0.3"},
			{DeviceID: "g1", IP: "10.0.2.9"}, {DeviceID: "g1", IP: "10.0.1.9"}, {DeviceID: "g1", IP: "10.0.1.9"},
			{DeviceID: "g1", IP: "fd00::9"}, {DeviceID: "g1", IP: "127.0.0.1"},
			{DeviceID: "g2", IP: "10.0.2.10"}, {DeviceID: "g3", IP: "10.0.2.11"},
		},
		Services: []model.Service{{DeviceID: "g1", Port: 3000, Protocol: "http"}, {DeviceID: "g2", Port: 80}},
	}
	got := Targets(st)
	if len(got) != 1 || got[0].DeviceID != "g1" || got[0].Name != "web" {
		t.Fatalf("targets: %+v", got)
	}
	if strings.Join(got[0].IPs, ",") != "10.0.1.9,10.0.2.9" || len(got[0].Hints) != 1 || got[0].Hints[0].Port != 3000 {
		t.Fatalf("target: %+v", got[0])
	}
	if got[0].Key() != "10.0.1.9,10.0.2.9|http:3000" {
		t.Fatalf("key %q", got[0].Key())
	}
}

func TestTargetsContainersOnTheirHost(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "nas", Kind: model.KindNAS, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "c1", Name: "sonarr", ParentID: "nas", GuestKind: model.GuestContainer, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "c2", Name: "nohints", ParentID: "nas", GuestKind: model.GuestContainer, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "c3", Name: "macvlan", ParentID: "nas", GuestKind: model.GuestContainer, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "v1", Name: "vm", ParentID: "nas", GuestKind: model.GuestVM, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "a1", Name: "jellyfin", ParentID: "nas", GuestKind: model.GuestApp, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "a2", Name: "package", ParentID: "nas", GuestKind: model.GuestApp, Status: model.StatusUp}, Present: true},
		},
		Addresses: []model.Address{{DeviceID: "nas", IP: "10.0.0.21"}, {DeviceID: "c3", IP: "10.0.0.60"}},
		Services: []model.Service{{DeviceID: "c1", Port: 8989}, {DeviceID: "c3", Port: 8123},
			{DeviceID: "v1", Port: 80}, {DeviceID: "a1", Port: 30013}},
	}
	got := Targets(st)
	by := map[string]Target{}
	for _, x := range got {
		by[x.DeviceID] = x
	}
	if c := by["c1"]; !c.HintsOnly || strings.Join(c.IPs, ",") != "10.0.0.21" || c.Key() != "hints:10.0.0.21|:8989" {
		t.Errorf("published container %+v", c)
	}
	if c := by["c3"]; c.HintsOnly || strings.Join(c.IPs, ",") != "10.0.0.60" {
		t.Errorf("own-address container %+v", c)
	}
	if a := by["a1"]; !a.HintsOnly || a.Parent != "nas" || a.Key() != "hints:10.0.0.21|:30013" {
		t.Errorf("a NAS app answers on its host: %+v", a)
	}
	if _, ok := by["a2"]; ok {
		t.Error("an app without ports isn't probed on its host")
	}
	if _, ok := by["c2"]; ok {
		t.Error("a container without ports isn't probed on its host")
	}
	if _, ok := by["v1"]; ok {
		t.Error("only containers and apps borrow the host's address")
	}
}

// A Docker host that is itself a guest (a VM) is probed too: the ports its
// containers publish are theirs, so the VM's own probe skips them, and the
// containers' targets name the VM as the host whose services they may take
// over (M14, decision 0029).
func TestTargetsDockerVM(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "pve", Kind: model.KindServer, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "vm", Name: "docker-vm", ParentID: "pve", GuestKind: model.GuestVM, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "c1", Name: "homepage", ParentID: "vm", GuestKind: model.GuestContainer, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "c2", Name: "kuma", ParentID: "vm", GuestKind: model.GuestContainer, Status: model.StatusUp}, Present: true},
		},
		Addresses: []model.Address{{DeviceID: "vm", IP: "10.0.0.30"}},
		Services:  []model.Service{{DeviceID: "c1", Port: 3000}, {DeviceID: "c2", Port: 3001}, {DeviceID: "c2", Port: 3000}},
	}
	by := map[string]Target{}
	for _, x := range Targets(st) {
		by[x.DeviceID] = x
	}
	vm := by["vm"]
	if vm.HintsOnly || !slices.Equal(vm.Skip, []int{3000, 3001}) || vm.Key() != "10.0.0.30|-3000|-3001" {
		t.Errorf("vm = %+v (key %q)", vm, vm.Key())
	}
	if c := by["c1"]; !c.HintsOnly || c.Parent != "vm" || len(c.Skip) != 0 {
		t.Errorf("container = %+v", c)
	}

	// The VM's probe leaves its containers' ports alone; a container's finds carry the claim.
	_, mine := listen(t)
	_, theirs := listen(t)
	d := &Discoverer{Ports: []Port{{mine, "SSH", true}, {theirs, "", true}}, DialTimeout: time.Second, HTTPTimeout: time.Second}
	got := d.Probe(context.Background(), Target{DeviceID: "vm", IPs: []string{"127.0.0.1"}, Skip: []int{theirs}})
	if len(got) != 1 || got[0].Port != mine || got[0].Claim != "" {
		t.Errorf("vm probe = %+v", got)
	}
	got = d.Probe(context.Background(), Target{DeviceID: "c1", IPs: []string{"127.0.0.1"}, HintsOnly: true, Parent: "vm",
		Hints: []Hint{{Port: theirs, Scheme: "tcp"}}})
	if len(got) != 1 || got[0].Port != theirs || got[0].Claim != "vm" {
		t.Errorf("container probe = %+v", got)
	}
}

// A device that isn't a guest is probed only at the ports a source names for
// it (a DNS server on a Raspberry Pi: M15), on its own addresses; without
// hints, or reported down, it isn't probed at all.
func TestTargetsNonGuestOnlyItsHints(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "pi", Kind: model.KindClient, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "sw", Kind: model.KindSwitch, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "pi2", Kind: model.KindServer, Status: model.StatusDown}, Present: true},
			{Device: model.Device{ID: "pi3", Kind: model.KindServer}, Present: true},
		},
		Addresses: []model.Address{{DeviceID: "pi", IP: "10.0.0.5"}, {DeviceID: "sw", IP: "10.0.0.2"},
			{DeviceID: "pi2", IP: "10.0.0.6"}, {DeviceID: "pi3", IP: "10.0.0.7"}},
		Services: []model.Service{{DeviceID: "pi", Port: 53, Protocol: "tcp"}, {DeviceID: "pi", Port: 80},
			{DeviceID: "pi2", Port: 53}, {DeviceID: "pi3", Port: 53}},
	}
	by := map[string]Target{}
	for _, x := range Targets(st) {
		by[x.DeviceID] = x
	}
	if pi := by["pi"]; !pi.HintsOnly || strings.Join(pi.IPs, ",") != "10.0.0.5" || len(pi.Hints) != 2 {
		t.Errorf("pi = %+v", pi)
	}
	if _, ok := by["sw"]; ok {
		t.Error("a switch without hints is probed")
	}
	if _, ok := by["pi2"]; ok {
		t.Error("a device reported down is probed")
	}
	if pi3 := by["pi3"]; !pi3.HintsOnly { // status unknown: nothing says it's down
		t.Errorf("pi3 = %+v", pi3)
	}
}

func TestProbeHintsOnly(t *testing.T) {
	_, open := listen(t)
	_, other := listen(t)
	d := &Discoverer{Ports: []Port{{other, "SSH", true}}, DialTimeout: time.Second, HTTPTimeout: time.Second}
	got := d.Probe(context.Background(), Target{DeviceID: "c1", IPs: []string{"127.0.0.1"}, HintsOnly: true,
		Hints: []Hint{{Port: open, Scheme: "tcp"}}})
	if len(got) != 1 || got[0].Port != open {
		t.Errorf("hints only: %+v", got)
	}
	// A hinted well-known port keeps its name even when only hints are probed.
	d.Ports = []Port{{open, "DNS", true}}
	if got := d.Probe(context.Background(), Target{DeviceID: "pi", IPs: []string{"127.0.0.1"}, HintsOnly: true,
		Hints: []Hint{{Port: open, Scheme: "tcp"}}}); len(got) != 1 || got[0].Name != "DNS" {
		t.Errorf("named: %+v", got)
	}
}

func TestDiscover(t *testing.T) {
	_, tcpPort := listen(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }))
	defer web.Close()
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer tlsSrv.Close()
	port := func(u string) int {
		_, p, _ := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://"))
		n, _ := strconv.Atoi(p)
		return n
	}
	webPort, tlsPort, closed := port(web.URL), port(tlsSrv.URL), closedPort(t)
	d := &Discoverer{
		// tcpPort is "known TCP" (no HTTP attempt); webPort is in the list; tlsPort comes from a hint.
		Ports:       []Port{{tcpPort, "SSH", true}, {webPort, "", false}, {closed, "", false}},
		DialTimeout: time.Second, HTTPTimeout: 2 * time.Second,
	}
	got := d.Probe(context.Background(), Target{DeviceID: "g1", IPs: []string{"127.0.0.1"},
		Hints: []Hint{{Port: tlsPort, Scheme: "https"}}})
	want := map[int]Found{
		tcpPort: {DeviceID: "g1", Name: "SSH", IP: "127.0.0.1", Port: tcpPort, Protocol: "tcp", Kind: KindTCP,
			Target: "127.0.0.1:" + strconv.Itoa(tcpPort)},
		webPort: {DeviceID: "g1", Name: "HTTP :" + strconv.Itoa(webPort), IP: "127.0.0.1", Port: webPort, Protocol: "http",
			Kind: KindHTTP, Target: "http://127.0.0.1:" + strconv.Itoa(webPort) + "/"},
		tlsPort: {DeviceID: "g1", Name: "HTTPS :" + strconv.Itoa(tlsPort), IP: "127.0.0.1", Port: tlsPort, Protocol: "https",
			Kind: KindHTTP, Target: "https://127.0.0.1:" + strconv.Itoa(tlsPort) + "/", Insecure: true, Hinted: true},
	}
	if len(got) != len(want) {
		t.Fatalf("found %d: %+v", len(got), got)
	}
	for _, f := range got {
		if f != want[f.Port] {
			t.Errorf("port %d:\n got %+v\nwant %+v", f.Port, f, want[f.Port])
		}
	}
	// Every discovered check passes right away.
	for _, f := range got {
		if r := Run(context.Background(), Check{Kind: f.Kind, Target: f.Target, Insecure: f.Insecure, Timeout: time.Second}); !r.OK {
			t.Errorf("check for %s: %+v", f.Target, r)
		}
	}
}

func TestDiscoverUnreachableIsBounded(t *testing.T) {
	// 192.0.2.0/24 (TEST-NET-1) is never routed: every connect times out.
	d := &Discoverer{Ports: DefaultPorts, DialTimeout: 200 * time.Millisecond}
	start := time.Now()
	got := d.Probe(context.Background(), Target{DeviceID: "x", IPs: []string{"192.0.2.1"}})
	if len(got) != 0 {
		t.Fatalf("found %+v", got)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("took %s", took)
	}
}

// Every Docker host has 172.17.0.1: from Rackward it is the machine Rackward
// runs on, so nothing is looked for there (decision 0135).
func TestTargetsLeaveOutInternalAddresses(t *testing.T) {
	st := &diff.State{Devices: []diff.Device{
		{Device: model.Device{ID: "vm", GuestKind: model.GuestVM, Status: model.StatusUp}, Present: true},
		{Device: model.Device{ID: "only", GuestKind: model.GuestVM, Status: model.StatusUp}, Present: true},
		{Device: model.Device{ID: "ct", GuestKind: model.GuestContainer, Status: model.StatusUp, ParentID: "vm"}, Present: true},
		{Device: model.Device{ID: "lan", GuestKind: model.GuestContainer, Status: model.StatusUp, ParentID: "vm"}, Present: true},
	}, Addresses: []model.Address{
		{DeviceID: "vm", IP: "172.17.0.1", Interface: "docker0"}, {DeviceID: "vm", IP: "172.18.0.1", Interface: "br-0123456789ab"},
		{DeviceID: "vm", IP: "10.0.0.20", Interface: "eth0"}, {DeviceID: "vm", IP: "10.0.0.20"},
		{DeviceID: "only", IP: "172.17.0.1", Interface: "docker0"},
		{DeviceID: "lan", IP: "10.0.0.30", Interface: "docker-lan"}, // a macvlan network its owner named so
	}, Services: []model.Service{{DeviceID: "ct", Port: 8096}}}
	got := map[string]string{}
	for _, x := range Targets(st) {
		got[x.DeviceID] = strings.Join(x.IPs, ",")
	}
	want := map[string]string{"vm": "10.0.0.20", "ct": "10.0.0.20", "lan": "10.0.0.30"}
	if !maps.Equal(got, want) {
		t.Errorf("targets %v, want %v", got, want)
	}
}

// A TLS port that wants a site name (Nginx Proxy Manager's 443) refuses the handshake and answers a plain request with
// a 400. It is HTTPS all the same, whatever a source hinted, and its check passes.
func TestDiscoverTLSThatRefuses(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { return nil, errors.New("no such name") }}
	srv.StartTLS()
	defer srv.Close()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
	defer plain.Close()
	for _, c := range []struct {
		url, hint, proto string
	}{{srv.URL, "", "https"}, {srv.URL, "http", "https"}, {srv.URL, "https", "https"}, {plain.URL, "", "http"}, {plain.URL, "http", "http"}} {
		u, err := url.Parse(c.url)
		if err != nil {
			t.Fatal(err)
		}
		port, _ := strconv.Atoi(u.Port())
		tg := Target{DeviceID: "npm", IPs: []string{"127.0.0.1"}}
		d := &Discoverer{Ports: []Port{{port, "", false}}, DialTimeout: time.Second, HTTPTimeout: 2 * time.Second}
		if c.hint != "" {
			tg.Hints = []Hint{{Port: port, Scheme: c.hint}}
		}
		got := d.Probe(context.Background(), tg)
		if len(got) != 1 || got[0].Protocol != c.proto || got[0].Name != strings.ToUpper(c.proto)+" :"+u.Port() || got[0].Kind != KindHTTP {
			t.Errorf("%s, hint %q: %+v", c.proto, c.hint, got)
			continue
		}
		if r := Run(context.Background(), Check{Kind: got[0].Kind, Target: got[0].Target, Timeout: 2 * time.Second}); !r.OK {
			t.Errorf("%s, hint %q: its check fails: %+v", c.proto, c.hint, r)
		}
	}
}

// A VM with Tailscale answers at its tailnet address too, which sorts first as text (issue #162).
func TestTargetsHomeAddressBeforeVPN(t *testing.T) {
	up := func(id string, kind model.GuestKind, parent string) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: id, Status: model.StatusUp, GuestKind: kind, ParentID: parent}, Present: true}
	}
	st := &diff.State{
		Devices: []diff.Device{up("vm", model.GuestVM, "pve"), up("caddy", model.GuestContainer, "vm"), up("far", model.GuestVM, "pve"), up("wgvm", model.GuestVM, "pve"),
			up("own", model.GuestContainer, "vm")},
		Addresses: []model.Address{
			{DeviceID: "vm", Interface: "tailscale0", IP: "100.64.0.1"}, {DeviceID: "vm", Interface: "eth0", IP: "192.168.77.3"},
			{DeviceID: "far", Interface: "eth0", IP: "100.72.1.1"}, // all it has
			{DeviceID: "wgvm", Interface: "wg0", IP: "10.8.0.2"}, {DeviceID: "wgvm", Interface: "ens18", IP: "10.9.0.2"},
			{DeviceID: "own", Interface: "wg-lan", IP: "10.7.0.2"}, {DeviceID: "own", Interface: "zone", IP: "10.7.1.2"}, // its owner named these networks
		},
		Services: []model.Service{{DeviceID: "caddy", Port: 443, Protocol: "https"}},
	}
	want := map[string][]string{"vm": {"192.168.77.3", "100.64.0.1"}, "caddy": {"192.168.77.3", "100.64.0.1"}, "far": {"100.72.1.1"},
		"wgvm": {"10.9.0.2", "10.8.0.2"}, "own": {"10.7.0.2", "10.7.1.2"}}
	got := Targets(st)
	if len(got) != len(want) {
		t.Fatalf("targets: %+v", got)
	}
	for _, x := range got {
		if !slices.Equal(x.IPs, want[x.DeviceID]) {
			t.Errorf("%s: %v, want %v", x.DeviceID, x.IPs, want[x.DeviceID])
		}
	}
}

// Open at both addresses: the first one is the one that is checked, whatever it sorts like.
func TestDiscoverTakesTheFirstAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "0.0.0.0:0") // both loopback addresses below
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port
	d := Discoverer{Ports: []Port{{Port: port, TCP: true}}}
	for _, ips := range [][]string{{"127.0.0.2", "127.0.0.1"}, {"127.0.0.1", "127.0.0.2"}} {
		got := d.Probe(context.Background(), Target{DeviceID: "x", IPs: ips})
		if len(got) != 1 || got[0].IP != ips[0] {
			t.Errorf("%v: %+v", ips, got)
		}
	}
}
