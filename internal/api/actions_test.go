package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/actions"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// asleep is the recorded lab with one physical machine switched off.
func asleep(t *testing.T) (*store.Store, diff.Device) {
	t.Helper()
	st, state, _ := showcaseStore(t)
	for i, d := range state.Devices {
		if d.IsGuest() || len(d.MACs) == 0 || (d.Kind != model.KindServer && d.Kind != model.KindClient && d.Kind != model.KindNAS) {
			continue
		}
		state.Devices[i].Present, state.Devices[i].Status = false, model.StatusDown
		if _, err := st.SaveCycle(context.Background(), state, nil, nil); err != nil {
			t.Fatal(err)
		}
		return st, state.Devices[i]
	}
	t.Fatal("no physical machine in the recording")
	return nil, diff.Device{}
}

type logbook struct {
	mu sync.Mutex
	es []model.LogEntry
}

func (l *logbook) add(e model.LogEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.es = append(l.es, e)
}

// actions are the entries about actions.
func (l *logbook) actions() []model.LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []model.LogEntry
	for _, e := range l.es {
		if strings.HasPrefix(e.Action, "action_") {
			out = append(out, e)
		}
		if e.Action == "api_post" && e.Attrs["path"] == "/api/actions" {
			out = append(out, e) // must not happen: one entry per attempt
		}
	}
	return out
}

func loggedIn(t *testing.T, d Deps) (string, *http.Client) {
	t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	d.Auth = AuthConfig{Mode: AuthPassword, PasswordHash: hash}
	srv := apiServer(t, d)
	c := jarClient(t)
	if resp, _ := do(t, c, http.MethodPost, srv.URL+"/api/login", `{"password":"correct horse"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	return srv.URL, c
}

type packets struct {
	mu sync.Mutex
	n  int
	to []netip.AddrPort
}

func wolRunner(p *packets, c config.Actions) *actions.Runner {
	return actions.New(c, actions.Options{Version: "v1.0.0",
		Send: func(_ context.Context, to netip.AddrPort, _ []byte) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.n++
			p.to = append(p.to, to)
			return nil
		},
		Networks: func() []netip.Prefix { return nil }})
}

// M26's Done-when, on the recorded lab: a fresh install offers nothing;
// with Wake-on-LAN enabled the machine that's off can be woken by someone
// signed in, and the log says who did it.
func TestWakeOnLANThroughTheAPI(t *testing.T) {
	st, pc := asleep(t)
	subject := "device:" + pc.ID
	body := `{"subject":"` + subject + `","kind":"wol","verb":"wake"}`
	var sent packets

	// A fresh install: no runner at all, and one built from a default config.
	for _, runner := range []ActionRunner{nil, wolRunner(&sent, config.Actions{})} {
		log := &logbook{}
		url, c := loggedIn(t, Deps{Data: st, Actions: runner, Audit: log.add})
		for _, s := range []string{subject, "rackward", "app:qbittorrent"} {
			if resp, b := do(t, c, http.MethodGet, url+"/api/actions?subject="+s, ""); resp.StatusCode != http.StatusOK ||
				strings.TrimSpace(b) != `{"actions":[]}` {
				t.Errorf("fresh install, %s: %d %s", s, resp.StatusCode, b)
			}
		}
		if resp, b := do(t, c, http.MethodPost, url+"/api/actions", body); resp.StatusCode != http.StatusForbidden || sent.n != 0 {
			t.Errorf("fresh install ran it: %d %s", resp.StatusCode, b)
		}
		if es := log.actions(); len(es) != 1 || es[0].Outcome != model.OutcomeFailure || es[0].Actor != "admin" {
			t.Errorf("a refused attempt is logged once: %+v", es)
		}
	}

	on := config.Actions{Enabled: true, WoL: config.ActionWoL{Enabled: true, Broadcast: []string{"10.9.9.255"}}}
	// Without a login nothing is possible, whatever server.auth says.
	log := &logbook{}
	open := apiServer(t, Deps{Data: st, Actions: wolRunner(&sent, on), Auth: AuthConfig{Mode: AuthNone}, Audit: log.add})
	anon := jarClient(t)
	if _, b := do(t, anon, http.MethodGet, open.URL+"/api/actions?subject="+subject, ""); strings.TrimSpace(b) != `{"actions":[]}` {
		t.Errorf("auth none offers: %s", b)
	}
	if resp, _ := do(t, anon, http.MethodPost, open.URL+"/api/actions", body); resp.StatusCode != http.StatusForbidden || sent.n != 0 {
		t.Errorf("auth none ran it: %d", resp.StatusCode)
	}

	log = &logbook{}
	scans := 0
	url, c := loggedIn(t, Deps{Data: st, Actions: wolRunner(&sent, on), Audit: log.add, Trigger: func() { scans++ }})
	visitor := jarClient(t)
	if resp, _ := do(t, visitor, http.MethodGet, url+"/api/actions?subject="+subject, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("logged out list: %d", resp.StatusCode)
	}
	if resp, _ := do(t, visitor, http.MethodPost, url+"/api/actions", body); resp.StatusCode != http.StatusUnauthorized || sent.n != 0 {
		t.Errorf("logged out run: %d", resp.StatusCode)
	}
	_, b := do(t, c, http.MethodGet, url+"/api/actions?subject="+subject, "")
	list := decode[ActionList](t, b)
	if len(list.Actions) != 1 || list.Actions[0].Kind != "wol" || list.Actions[0].Target != pc.Name {
		t.Fatalf("offered: %s", b)
	}
	resp, b := do(t, c, http.MethodPost, url+"/api/actions", body)
	if resp.StatusCode != http.StatusOK || sent.n == 0 || !strings.Contains(b, "magic packet sent") || scans != 1 {
		t.Fatalf("wake: %d %s, %d packets, %d scans", resp.StatusCode, b, sent.n, scans)
	}
	es := log.actions()
	if len(es) != 1 {
		t.Fatalf("one entry per attempt: %+v", es)
	}
	e := es[0]
	if e.Actor != "admin" || e.Remote != "127.0.0.1" || e.DeviceID != pc.ID || e.Subject != pc.Name || e.Category != model.LogConfig ||
		e.Outcome != model.OutcomeSuccess || !strings.Contains(e.Message, "Wake") || e.Origin != model.OriginRackward {
		t.Errorf("log entry: %+v", e)
	}
	// Cross-origin requests never reach it.
	n := sent.n
	req, _ := http.NewRequest(http.MethodPost, url+"/api/actions", strings.NewReader(body))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if resp, err := c.Do(req); err != nil || resp.StatusCode != http.StatusForbidden || sent.n != n {
		t.Errorf("cross-origin: %v %v", resp, err)
	}
}

// stubRunner offers one dangerous action and records what's run.
type stubRunner struct {
	mu      sync.Mutex
	ran     []actions.Action
	fail    error
	hold    chan struct{} // non-nil: Run waits for it
	started chan struct{}
	cancels bool // Run's context could be cancelled by the caller
}

func (s *stubRunner) Enabled() bool { return true }

func (s *stubRunner) Offer(subject string, _ actions.Inventory) []actions.Action {
	if subject != "app:thing" {
		return nil
	}
	return []actions.Action{{Kind: "port_cycle", Verb: "cycle", Arg: "Port 5", Label: "Power-cycle Port 5", Target: "sw-core-01",
		Via: "UniFi unifi", Dangerous: true}}
}

func (s *stubRunner) Run(ctx context.Context, a actions.Action) (actions.Result, error) {
	s.mu.Lock()
	s.ran = append(s.ran, a)
	s.cancels = ctx.Done() != nil
	hold, started, fail := s.hold, s.started, s.fail
	s.mu.Unlock()
	if hold != nil {
		close(started)
		<-hold
	}
	return actions.Result{Message: "done"}, fail
}

func TestDangerousActions(t *testing.T) {
	st, _, _ := showcaseStore(t)
	stub := &stubRunner{}
	log := &logbook{}
	url, c := loggedIn(t, Deps{Data: st, Actions: stub, Audit: log.add})
	post := func(body string) (int, string) {
		resp, b := do(t, c, http.MethodPost, url+"/api/actions", body)
		return resp.StatusCode, b
	}
	body := func(confirm string) string {
		return `{"subject":"app:thing","kind":"port_cycle","verb":"cycle","arg":"Port 5","confirm":"` + confirm + `"}`
	}
	for _, wrong := range []string{"", "sw-core", "SW-CORE-01"} {
		if code, b := post(body(wrong)); code != http.StatusBadRequest || !strings.Contains(b, "sw-core-01") {
			t.Errorf("confirm %q: %d %s", wrong, code, b)
		}
	}
	// Another port than offered, another subject, junk.
	for want, q := range map[int]string{
		http.StatusConflict:   `{"subject":"app:thing","kind":"port_cycle","verb":"cycle","arg":"Port 6","confirm":"sw-core-01"}`,
		http.StatusBadRequest: `{"subject":"everything","kind":"port_cycle","verb":"cycle"}`,
	} {
		if code, b := post(q); code != want {
			t.Errorf("%s: %d %s", q, code, b)
		}
	}
	if len(stub.ran) != 0 {
		t.Fatalf("ran: %+v", stub.ran)
	}
	if code, b := post(body("sw-core-01")); code != http.StatusOK {
		t.Fatalf("confirmed: %d %s", code, b)
	}
	if len(stub.ran) != 1 || stub.cancels {
		t.Errorf("run once, not tied to the request: %d, cancellable %v", len(stub.ran), stub.cancels)
	}

	// One at a time per target.
	stub.hold, stub.started = make(chan struct{}), make(chan struct{})
	first := make(chan int)
	go func() {
		code, _ := post(body("sw-core-01"))
		first <- code
	}()
	<-stub.started
	if code, b := post(body("sw-core-01")); code != http.StatusConflict || !strings.Contains(b, "still running") {
		t.Errorf("second while running: %d %s", code, b)
	}
	close(stub.hold)
	if code := <-first; code != http.StatusOK {
		t.Errorf("first: %d", code)
	}

	stub.hold, stub.fail = nil, errors.New("the controller refused")
	if code, b := post(body("sw-core-01")); code != http.StatusBadGateway || !strings.Contains(b, "controller refused") {
		t.Errorf("failure: %d %s", code, b)
	}
	es := log.actions()
	last := es[len(es)-1]
	if last.Outcome != model.OutcomeFailure || last.Severity != model.SevWarning || !strings.Contains(last.Message, "controller refused") {
		t.Errorf("failed entry: %+v", last)
	}
	// Three refused confirms, one unavailable, one ran, one busy, one ran, one failed.
	if len(es) != 8 {
		t.Errorf("%d entries: %+v", len(es), es)
	}
}
