package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

var t0 = time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)

func labResult(t *testing.T) *correlate.Result {
	t.Helper()
	var snaps []*collector.Snapshot
	for _, f := range []struct{ kind, dir string }{
		{"unifi", "../../testdata/unifi/unifi-os"}, {"swos", "../../testdata/swos/2.18"}, {"proxmox", "../../testdata/proxmox/9.2"},
	} {
		raw, err := collector.ReadRaw(f.dir)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := collector.ParserFor(f.kind)
		s, err := p(f.kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		snaps = append(snaps, s)
	}
	return correlate.Correlate(snaps)
}

// labStore is a database holding one cycle of the recorded lab.
func labStore(t *testing.T) (*store.Store, *diff.State) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: t0, GoneAfter: 2})
	if _, err := st.SaveCycle(context.Background(), next, evs, []store.Run{{Collector: "unifi", Started: t0, Finished: t0, OK: true}}); err != nil {
		t.Fatal(err)
	}
	return st, next
}

func apiServer(t *testing.T, d Deps) *httptest.Server {
	t.Helper()
	if d.Log == nil {
		d.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if d.Store == nil {
		d.Store = fakeStore{}
	}
	if d.Web == nil {
		d.Web = site
	}
	srv := httptest.NewServer(New(d))
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, c *http.Client, method, url, body string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func decode[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("decode: %v\n%s", err, body)
	}
	return v
}

func jarClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func TestPasswordAuth(t *testing.T) {
	st, _ := labStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash}})
	c := jarClient(t)

	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Fatalf("topology without login: %d", resp.StatusCode)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/stream", ""); resp.StatusCode != 401 {
		t.Fatalf("stream without login: %d", resp.StatusCode)
	}
	_, body := do(t, c, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.Authenticated || s.Mode != AuthPassword {
		t.Errorf("session before login: %+v", s)
	}
	if resp, _ := do(t, c, "POST", srv.URL+"/api/login", `{"password":"wrong"}`); resp.StatusCode != 401 {
		t.Errorf("wrong password: %d", resp.StatusCode)
	}
	resp, _ := do(t, c, "POST", srv.URL+"/api/login", `{"password":"correct horse"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	ck := resp.Cookies()[0]
	if !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode || ck.Name != sessionCookie {
		t.Errorf("cookie flags: %+v", ck)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 200 {
		t.Errorf("topology after login: %d", resp.StatusCode)
	}
	if resp, _ := do(t, c, "POST", srv.URL+"/api/logout", "{}"); resp.StatusCode != 200 {
		t.Errorf("logout: %d", resp.StatusCode)
	}
	// The old token is dead on the server too, not just dropped by the browser.
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/topology", "", "Cookie", sessionCookie+"="+ck.Value); resp.StatusCode != 401 {
		t.Errorf("token after logout: %d", resp.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	srv := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash}})
	for i := range loginFailLimit {
		if resp, _ := do(t, nil, "POST", srv.URL+"/api/login", `{"password":"nope"}`); resp.StatusCode != 401 {
			t.Fatalf("attempt %d: %d", i, resp.StatusCode)
		}
	}
	resp, _ := do(t, nil, "POST", srv.URL+"/api/login", `{"password":"correct horse"}`)
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Errorf("after %d failures even the right password must wait: %d", loginFailLimit, resp.StatusCode)
	}
}

func TestSessionExpiry(t *testing.T) {
	a := newAuth(AuthConfig{Mode: AuthPassword, SessionTTL: time.Hour})
	now := t0
	a.now = func() time.Time { return now }
	valid := func(tok string) bool { _, _, ok := a.findSession(tok); return ok }
	tok, _, err := a.newSession(0, "cred", a.cfg.SessionTTL)
	if err != nil || !valid(tok) {
		t.Fatal("fresh session must be valid")
	}
	now = now.Add(time.Hour)
	if valid(tok) {
		t.Error("session must expire after its TTL")
	}
}

func TestProxyAuth(t *testing.T) {
	st, _ := labStore(t)
	loop := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthProxy, ProxyHeader: "Remote-User", TrustedProxies: loop}})
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/devices", ""); resp.StatusCode != 401 {
		t.Errorf("no header: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/devices", "", "Remote-User", "alice"); resp.StatusCode != 200 {
		t.Errorf("header from a trusted proxy: %d", resp.StatusCode)
	}
	_, body := do(t, nil, "GET", srv.URL+"/api/session", "", "Remote-User", "alice")
	if s := decode[sessionInfo](t, body); !s.Authenticated || s.User != "alice" {
		t.Errorf("session: %+v", s)
	}
	// The header is ignored from anyone who isn't a trusted proxy.
	untrusted := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthProxy, ProxyHeader: "Remote-User",
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.9/32")}}})
	if resp, _ := do(t, nil, "GET", untrusted.URL+"/api/devices", "", "Remote-User", "alice"); resp.StatusCode != 401 {
		t.Errorf("header from an untrusted address: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/login", `{"password":"x"}`); resp.StatusCode != 400 {
		t.Errorf("password login in proxy mode: %d", resp.StatusCode)
	}
}

func TestUnknownAuthModeLocksAPI(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st}) // zero AuthConfig
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Errorf("an unset auth mode must not open the API: %d", resp.StatusCode)
	}
}

func TestCrossOriginWritesRefused(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	resp, _ := do(t, nil, "PUT", srv.URL+"/api/layout", `{"positions":[]}`,
		"Origin", "http://evil.example", "Sec-Fetch-Site", "cross-site")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site PUT: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/layout", `{"positions":[]}`, "Sec-Fetch-Site", "same-origin"); resp.StatusCode != 200 {
		t.Errorf("same-origin PUT: %d", resp.StatusCode)
	}
}

func TestLinkEndDistinguishesBondAndMember(t *testing.T) {
	ix := &index{ifaces: map[string]*model.Interface{
		"sw/uplink": {Name: "uplink", Kind: model.IfBond},
		"sw/p1":     {Name: "p1", Kind: model.IfSFPPlus, BondParent: "uplink"},
	}}
	member := ix.end(model.Endpoint{DeviceID: "sw", Interface: "p1", Bond: "uplink"})
	if member.IsBond || member.Bond != "uplink" || member.Interface != "p1" {
		t.Errorf("physical member: %+v", member)
	}
	bond := ix.end(model.Endpoint{DeviceID: "sw", Interface: "uplink"})
	if !bond.IsBond || bond.Bond != "" || bond.Interface != "uplink" {
		t.Errorf("aggregate only: %+v", bond)
	}
	if ix.end(model.Endpoint{DeviceID: "sw", Interface: "bond0"}).IsBond {
		t.Error("an interface name alone cannot identify an aggregate")
	}
}

func TestTopologyOnRecordedLab(t *testing.T) {
	st, next := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	_, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
	top := decode[Topology](t, body)

	byID := map[string]Node{}
	for _, n := range top.Nodes {
		if _, dup := byID[n.ID]; dup {
			t.Errorf("node %s twice", n.ID)
		}
		byID[n.ID] = n
		if n.Position != nil {
			t.Errorf("%s has a position before anyone placed it", n.Name)
		}
	}
	stored := map[string]*diff.Device{}
	for i := range next.Devices {
		stored[next.Devices[i].ID] = &next.Devices[i]
	}
	hosts := 0
	for _, n := range top.Nodes {
		d := stored[n.ID]
		if d.IsGuest() {
			t.Errorf("guest %s is a map node (guests are counted on their host)", n.Name)
		}
		if n.Guests != nil && n.Guests.Total > 0 {
			hosts++
		}
	}
	if hosts == 0 {
		t.Error("the Proxmox host should carry a guest count")
	}
	// Every stored link between shown devices is on the map, and only those.
	want := 0
	for _, l := range next.Links {
		if _, a := byID[l.A.DeviceID]; a {
			if _, b := byID[l.B.DeviceID]; b {
				want++
			}
		}
	}
	if len(top.Links) != want || want == 0 {
		t.Errorf("links on the map: %d, want %d", len(top.Links), want)
	}
	sources := map[model.LinkSource]int{}
	fast := 0
	for _, l := range top.Links {
		sources[l.Source]++
		if l.SpeedMbps >= 10000 {
			fast++
		}
		// A label is empty exactly when the port isn't known.
		for _, e := range []End{l.A, l.B} {
			if (e.Label == "") != (e.Interface == "") {
				t.Errorf("link %s end %s: label %q for interface %q", l.ID, e.DeviceID, e.Label, e.Interface)
			}
		}
	}
	if sources[model.LinkLLDP] == 0 || sources[model.LinkLACP] == 0 || sources[model.LinkFDB] == 0 {
		t.Errorf("expected lldp, lacp and fdb links on the recorded lab: %v", sources)
	}
	if fast == 0 {
		t.Error("the 10G links (SFP+, bonds) should report ≥ 10000 Mb/s")
	}
	if top.LastCycle == nil || !top.LastCycle.Equal(t0) {
		t.Errorf("last_cycle = %v", top.LastCycle)
	}
}

func TestDevicesAndDetail(t *testing.T) {
	st, next := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	_, body := do(t, nil, "GET", srv.URL+"/api/devices?kind=switch", "")
	list := decode[struct{ Devices []DeviceDTO }](t, body)
	if len(list.Devices) == 0 {
		t.Fatal("no switches")
	}
	for _, d := range list.Devices {
		if d.Kind != model.KindSwitch {
			t.Errorf("kind filter leaked %s", d.Kind)
		}
	}
	var host *diff.Device
	for i := range next.Devices {
		if next.Devices[i].IsGuest() {
			host = nil
			for j := range next.Devices {
				if next.Devices[j].ID == next.Devices[i].ParentID {
					host = &next.Devices[j]
				}
			}
			break
		}
	}
	if host == nil {
		t.Fatal("no guest host in the recorded lab")
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/devices/"+host.ID, "")
	det := decode[DeviceDetail](t, body)
	if len(det.Guests) == 0 || len(det.Interfaces) == 0 || len(det.Links) == 0 {
		t.Errorf("host detail: %d guests, %d interfaces, %d links", len(det.Guests), len(det.Interfaces), len(det.Links))
	}
	for _, l := range det.Links {
		if l.Local.DeviceID != host.ID || l.RemoteName == "" {
			t.Errorf("link seen from the host: %+v", l)
		}
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/devices/dev_nope", ""); resp.StatusCode != 404 {
		t.Errorf("unknown device: %d", resp.StatusCode)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/events?limit=5", "")
	evs := decode[struct{ Events []EventDTO }](t, body)
	if len(evs.Events) != 1 || evs.Events[0].Kind != model.EventBaseline {
		t.Errorf("events: %+v", evs)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/events?limit=0", ""); resp.StatusCode != 400 {
		t.Errorf("bad limit: %d", resp.StatusCode)
	}
}

func TestLayoutSavedAndServed(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	_, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
	id := decode[Topology](t, body).Nodes[0].ID
	resp, body := do(t, nil, "PUT", srv.URL+"/api/layout",
		`{"positions":[{"device_id":"`+id+`","x":120,"y":-40},{"device_id":"dev_gone","x":1,"y":1}]}`)
	if resp.StatusCode != 200 || !strings.Contains(body, `"saved":1`) || !strings.Contains(body, "dev_gone") {
		t.Fatalf("save: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/topology", "")
	for _, n := range decode[Topology](t, body).Nodes {
		if n.ID == id && (n.Position == nil || n.Position.X != 120 || n.Position.Y != -40) {
			t.Errorf("position not served back: %+v", n.Position)
		}
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/layout", `not json`); resp.StatusCode != 400 {
		t.Errorf("bad body: %d", resp.StatusCode)
	}

	// A pin remembers its access point; "clear" forgets the place.
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/layout", `{"positions":[{"device_id":"`+id+`","x":5,"y":6,"anchor":"dev_ap"}]}`); resp.StatusCode != 200 {
		t.Fatalf("pin: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/topology", "")
	for _, n := range decode[Topology](t, body).Nodes {
		if n.ID == id && (n.Anchor != "dev_ap" || n.Position == nil) {
			t.Errorf("anchor not served back: %+v", n)
		}
	}
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/layout", `{"positions":[],"clear":["`+id+`"]}`); resp.StatusCode != 200 {
		t.Fatalf("clear: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/topology", "")
	for _, n := range decode[Topology](t, body).Nodes {
		if n.ID == id && (n.Position != nil || n.Anchor != "") {
			t.Errorf("not cleared: %+v", n)
		}
	}
}

func TestScanAndCollectors(t *testing.T) {
	st, _ := labStore(t)
	n := 0
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Trigger: func() { n++ },
		Collectors: []CollectorInfo{{Name: "unifi", Kind: "unifi"}, {Name: "sw", Kind: "swos"}}})
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/scan", "{}"); resp.StatusCode != http.StatusAccepted || n != 1 {
		t.Errorf("scan: %d, triggered %d", resp.StatusCode, n)
	}
	// With a Scan, that is what a person's scan queues, not the trigger.
	scans := 0
	srv2 := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Trigger: func() { n++ }, Scan: func() { scans++ }})
	if resp, _ := do(t, nil, "POST", srv2.URL+"/api/scan", "{}"); resp.StatusCode != http.StatusAccepted || n != 1 || scans != 1 {
		t.Errorf("scan with Scan: %d, triggered %d, scanned %d", resp.StatusCode, n, scans)
	}
	_, body := do(t, nil, "GET", srv.URL+"/api/collectors", "")
	cs := decode[struct{ Collectors []CollectorStatus }](t, body)
	if len(cs.Collectors) != 2 || cs.Collectors[0].LastRun == nil || cs.Collectors[1].LastRun != nil {
		t.Errorf("collectors: %s", body)
	}
}

// readSSE returns the next SSE message (type, id, data) from r.
func readSSE(t *testing.T, r *bufio.Reader) (kind, id, data string) {
	t.Helper()
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("stream: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "" && kind != "":
			return kind, id, data
		case strings.HasPrefix(line, "event: "):
			kind = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "id: "):
			id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func openStream(t *testing.T, url string, hdr ...string) (*bufio.Reader, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return bufio.NewReader(resp.Body), func() { cancel(); resp.Body.Close() }
}

func TestStreamDeliversEventsAndCycles(t *testing.T) {
	st, _ := labStore(t)
	b := NewBroker()
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Broker: b})
	r, done := openStream(t, srv.URL+"/api/stream")
	defer done()
	if k, _, _ := readSSE(t, r); k != msgHello {
		t.Fatalf("first message %q", k)
	}
	b.PublishEvents([]model.Event{{ID: 41, TS: t0, Kind: model.EventLinkDown, Summary: "cable pulled"}})
	k, id, data := readSSE(t, r)
	if k != msgEvents || id != "41" || !strings.Contains(data, "cable pulled") {
		t.Errorf("events message: %q %q %q", k, id, data)
	}
	b.PublishCycle(&scheduler.Cycle{Started: t0, Devices: 3, Links: 2})
	if k, _, data := readSSE(t, r); k != msgCycle || !strings.Contains(data, `"devices":3`) {
		t.Errorf("cycle message: %q %q", k, data)
	}
}

func TestStreamReplaysMissedEvents(t *testing.T) {
	st, _ := labStore(t) // holds event 1 (the baseline)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	if _, err := st.SaveCycle(context.Background(), mustState(t, st), []model.Event{{TS: t0, Kind: model.EventLinkUp, Summary: "new cable"}}, nil); err != nil {
		t.Fatal(err)
	}
	// A browser that reconnects after event 1 gets event 2, not the baseline again.
	r, done := openStream(t, srv.URL+"/api/stream", "Last-Event-ID", "1")
	defer done()
	readSSE(t, r) // hello
	k, id, data := readSSE(t, r)
	if k != msgEvents || id != "2" || !strings.Contains(data, "new cable") || strings.Contains(data, "baseline") {
		t.Errorf("replay: %q %q %q", k, id, data)
	}
}

func mustState(t *testing.T, st *store.Store) *diff.State {
	t.Helper()
	s, err := st.LoadState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}
