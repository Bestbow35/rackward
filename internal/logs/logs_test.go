package logs

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

type sink struct {
	mu sync.Mutex
	es []model.LogEntry
}

func (s *sink) add(e model.LogEntry) { s.mu.Lock(); s.es = append(s.es, e); s.mu.Unlock() }
func (s *sink) all() []model.LogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.LogEntry(nil), s.es...)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestListenerUDPAndTCP(t *testing.T) {
	addr := freeAddr(t)
	var got sink
	l := &Listener{Addr: addr, Handle: got.add, Allow: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- l.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()

	var u net.Conn
	waitFor(t, "listener", func() bool {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		_ = c.Close()
		u, err = net.Dial("udp", addr)
		return err == nil
	})
	defer u.Close()
	_, _ = u.Write([]byte("<38>Nov 22 10:00:00 host-01 sshd[1]: Accepted password for root from 10.0.0.50 port 2 ssh2"))
	_, _ = u.Write([]byte("<78>Nov 22 10:00:00 host-01 CRON[2]: pam_unix(cron:session): session opened for user root")) // debug: dropped

	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	msg := "<34>1 2026-11-22T10:00:01Z host-02 su - - - FAILED su for root by bob"
	_, _ = fmt.Fprintf(c, "%d %s", len(msg), msg)                                            // octet counting
	_, _ = fmt.Fprint(c, "<13>Nov 22 10:00:02 host-02 kernel: eth0: Link is Down\n")         // newline framing
	_, _ = fmt.Fprint(c, "<13>Nov 22 10:00:03 host-02 kernel: eth0: Link is Up 1000 Mbps\n") // newline framing
	_ = c.Close()

	waitFor(t, "4 entries", func() bool { return len(got.all()) == 4 })
	actions := map[string]model.LogEntry{}
	for _, e := range got.all() {
		actions[e.Action] = e
		if e.Origin != model.OriginSyslog || e.Source != "127.0.0.1" {
			t.Errorf("origin/source: %+v", e)
		}
	}
	for _, a := range []string{"ssh_login", "su_failed", "port_down", "port_up"} {
		if _, ok := actions[a]; !ok {
			t.Errorf("no %s entry: %v", a, actions)
		}
	}
	if actions["su_failed"].Host != "host-02" || actions["su_failed"].Actor != "bob" {
		t.Errorf("5424 over TCP: %+v", actions["su_failed"])
	}
}

func TestListenerAllowAndRate(t *testing.T) {
	var got sink
	l := &Listener{Handle: got.add, Rate: 1, Allow: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }, Loc: time.UTC,
		buckets: map[string]*bucket{}, dropped: map[string]int{}}
	if l.allowed(netip.MustParseAddr("192.0.2.1")) || !l.allowed(netip.MustParseAddr("10.1.2.3")) {
		t.Error("allow list")
	}
	for range 8 { // burst 5×1, clock frozen
		l.handle(netip.MustParseAddr("10.1.2.3"), "<14>Jan  1 00:00:00 h app: x")
	}
	if n := len(got.all()); n != 5 || l.dropped["10.1.2.3"] != 3 {
		t.Errorf("kept %d (want 5), dropped %d", n, l.dropped["10.1.2.3"])
	}
}

func TestResolver(t *testing.T) {
	st := &diff.State{Devices: []diff.Device{
		{Device: model.Device{ID: "dev_pve", Name: "pve-01", Hostname: "pve-01.lab.example", MgmtIP: "10.0.0.3"}},
		{Device: model.Device{ID: "dev_vm", Name: "web", ParentID: "dev_pve", GuestKind: model.GuestVM, GuestID: "101"}},
		{Device: model.Device{ID: "dev_a", Name: "twin"}},
		{Device: model.Device{ID: "dev_b", Name: "twin"}},
	}, Addresses: []model.Address{{DeviceID: "dev_vm", IP: "10.0.0.101"}}}
	r := NewResolver(st)
	for _, c := range []struct {
		e    model.LogEntry
		want string
	}{
		{model.LogEntry{Host: "pve-01", GuestID: "101"}, "dev_vm"},
		{model.LogEntry{Host: "PVE-01.lab.example"}, "dev_pve"},
		{model.LogEntry{HostIP: "10.0.0.101", Host: "pve-01"}, "dev_vm"},
		{model.LogEntry{Host: "10.0.0.3"}, "dev_pve"},
		{model.LogEntry{Host: "twin"}, ""}, // ambiguous
		{model.LogEntry{DeviceID: "dev_gone", Host: "pve-01"}, "dev_pve"},
		{model.LogEntry{Host: "unknown"}, ""},
	} {
		if got := r.Device(&c.e); got != c.want {
			t.Errorf("%+v → %q, want %q", c.e, got, c.want)
		}
	}
	if r.Name("dev_vm") != "web" {
		t.Error("name")
	}
}

type fakeReader struct {
	name  string
	since []time.Time
	raw   collector.Raw
}

func (f *fakeReader) Name() string                                         { return f.name }
func (f *fakeReader) Kind() string                                         { return "fake" }
func (f *fakeReader) Collect(context.Context) (*collector.Snapshot, error) { return nil, nil }
func (f *fakeReader) FetchLogs(_ context.Context, since time.Time) (collector.Raw, error) {
	f.since = append(f.since, since)
	return f.raw, nil
}
func (f *fakeReader) ParseLogs(collector.Raw) ([]model.LogEntry, error) {
	return []model.LogEntry{
		{TS: time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC), Category: model.LogLogin, Action: "login", Message: "a", Key: "1", Host: "pve-01"},
		{TS: time.Date(2026, 11, 22, 9, 5, 0, 0, time.UTC), Category: model.LogTask, Action: "task", Message: "b", Key: "2"},
	}, nil
}

func TestLoop(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	st := &diff.State{Devices: []diff.Device{{Device: model.Device{ID: "dev_pve", Name: "pve-01", Kind: model.KindServer}, Present: true,
		FirstSeen: now, LastSeen: now}}}
	// Events to mirror: a port going up and down 6 times, and a service down.
	var evs []model.Event
	for i := range 6 {
		k := model.EventPortDown
		if i%2 == 1 {
			k = model.EventPortUp
		}
		evs = append(evs, model.Event{TS: now.Add(time.Duration(i) * time.Minute), Kind: k, DeviceID: "dev_pve",
			Subject: "port:dev_pve/eno1", Summary: "port x: pve-01 eno1"})
	}
	evs = append(evs, model.Event{TS: now, Kind: model.EventServiceDown, Summary: "service down: web"})
	if _, err := s.SaveCycle(ctx, st, evs, nil); err != nil {
		t.Fatal(err)
	}
	var published sink
	w := &Writer{Store: s, Publish: func(es []model.LogEntry) {
		for _, e := range es {
			published.add(e)
		}
	}}
	rd := &fakeReader{name: "src"}
	l := &Loop{Store: s, Writer: w, Now: func() time.Time { return now },
		Sources: func(context.Context) ([]collector.Collector, error) { return []collector.Collector{rd}, nil }}
	l.init()
	l.mirror(ctx)
	l.mirror(ctx) // the port_flapping event the first round raised
	wctx, cancel := context.WithCancel(ctx)
	wdone := make(chan struct{})
	go func() { defer close(wdone); w.Run(wctx) }()
	rd.raw = collector.Raw{"_missing.txt": []byte("journal: needs Sys.Syslog\n")}
	l.readSources(ctx)
	l.readSources(ctx)
	if p := l.ReadErrors()["src"]; p != "missing:journal: needs Sys.Syslog" {
		t.Errorf("a part that can't be read should stay listed after later reads, got %q", p)
	}
	l.CycleDone([]store.Run{{Collector: "src", OK: false, Error: "timeout", Finished: now}})
	l.CycleDone([]store.Run{{Collector: "src", OK: false, Error: "timeout", Finished: now}}) // still failing: no second entry
	l.CycleDone([]store.Run{{Collector: "src", OK: true, Finished: now.Add(time.Minute)}})
	waitFor(t, "flapping + source entries", func() bool {
		es, _ := s.Logs(ctx, store.LogQuery{Categories: []string{"port", "system"}})
		n := 0
		for _, e := range es {
			if e.Action == "port_flapping" || e.Action == "source_failed" || e.Action == "source_ok" {
				n++
			}
		}
		return n == 3
	})
	cancel()
	<-wdone

	all, _ := s.Logs(ctx, store.LogQuery{})
	by := map[string]int{}
	for _, e := range all {
		by[e.Action]++
	}
	if by["port_down"] != 3 || by["port_up"] != 3 || by["service_down"] != 1 || by["port_flapping"] != 1 ||
		by["login"] != 1 || by["task"] != 1 || by["source_failed"] != 1 || by["source_ok"] != 1 {
		t.Errorf("entries by action: %v", by)
	}
	// The source's entries went on the device its host names, and the second
	// read started where the first one ended (less the overlap).
	es, _ := s.Logs(ctx, store.LogQuery{Origins: []string{"fake"}})
	for _, e := range es {
		if e.Action == "login" && e.DeviceID != "dev_pve" {
			t.Errorf("login not on its device: %+v", e)
		}
		if e.Source != "src" {
			t.Errorf("source: %+v", e)
		}
	}
	if len(rd.since) != 2 || !rd.since[0].Equal(now.Add(-24*time.Hour-2*time.Minute)) ||
		!rd.since[1].Equal(time.Date(2026, 11, 22, 9, 3, 0, 0, time.UTC)) {
		t.Errorf("read windows: %v", rd.since)
	}
	if len(published.all()) == 0 {
		t.Error("nothing published")
	}
	// Mirroring again adds nothing (events are stored once).
	l2 := &Loop{Store: s, Writer: w}
	l2.init()
	l2.lastEv = 0
	l2.mirror(ctx)
	if again, _ := s.Logs(ctx, store.LogQuery{}); len(again) != len(all) {
		t.Errorf("re-mirror added %d", len(again)-len(all))
	}
}

func TestFromEvent(t *testing.T) {
	e := FromEvent(model.Event{ID: 9, Kind: model.EventPortSpeed, DeviceID: "d", Summary: "port speed changed: sw 1 1 Gbps → 100 Mbps",
		Before: map[string]any{"speed_mbps": float64(1000)}, After: map[string]any{"speed_mbps": float64(100)}})
	if e.Category != model.LogPort || e.Severity != model.SevWarning || e.Action != "port_slower" || e.EventID != 9 ||
		e.Message != "Port speed changed: sw 1 1 Gbps → 100 Mbps" {
		t.Errorf("slower port: %+v", e)
	}
	if e := FromEvent(model.Event{Kind: model.EventHealthDegraded, Summary: "x"}); e.Category != model.LogHealth || e.Severity != model.SevError {
		t.Errorf("health: %+v", e)
	}
	if e := FromEvent(model.Event{Kind: "something_new", Summary: "x"}); e.Category != model.LogSystem {
		t.Errorf("unknown kind: %+v", e)
	}
	for k := range eventClasses {
		_ = k
	}
}

// Lines no rule knows are kept only at MinLevel and up; known ones always.
func TestListenerMinLevel(t *testing.T) {
	var got sink
	l := &Listener{Handle: got.add, MinLevel: model.SevNotice, Loc: time.UTC, Now: time.Now,
		Rate: 1000, buckets: map[string]*bucket{}, dropped: map[string]int{}}
	ip := netip.MustParseAddr("10.0.0.7")
	for _, line := range []string{
		"<14>Nov 23 11:00:00 h app[1]: just chatting",                                         // unknown, info: dropped
		"<13>Nov 23 11:00:00 h app[1]: worth a look",                                          // unknown, notice: kept
		"<14>Nov 23 11:00:00 h app[1]: ERROR could not reach the database",                    // unknown, printed ERROR: kept
		"<86>Nov 23 11:00:00 h sshd[1]: Accepted password for root from 10.0.0.5 port 1 ssh2", // known: kept
	} {
		l.handle(ip, line)
	}
	if n := len(got.all()); n != 3 {
		t.Errorf("kept %d of 4, want 3: %+v", n, got.all())
	}
}

// An address failing 5 times in 10 minutes raises one login_failures, once an
// hour; older attempts (a first read's backfill) and other addresses don't.
func TestLoginFailures(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	st := &diff.State{Devices: []diff.Device{{Device: model.Device{ID: "dev_web", Name: "web-01", Kind: model.KindServer}, Present: true,
		FirstSeen: now, LastSeen: now}}}
	if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
		t.Fatal(err)
	}
	fail := func(at time.Time, remote, actor string) model.LogEntry {
		return model.LogEntry{TS: at, Origin: model.OriginSyslog, Source: "10.0.0.20", Category: model.LogAccess, Action: "ssh_failed",
			Severity: model.SevWarning, Outcome: model.OutcomeFailure, DeviceID: "dev_web", Host: "web-01", App: "sshd",
			Actor: actor, Remote: remote, Message: "Failed password"}
	}
	var entries []model.LogEntry
	for i := range 4 { // 4 in the window from .9, plus 2 from an hour ago: not enough
		entries = append(entries, fail(now.Add(-time.Duration(i)*time.Minute), "10.0.0.9", "root"))
	}
	entries = append(entries, fail(now.Add(-time.Hour), "10.0.0.9", "root"), fail(now.Add(-time.Hour-time.Minute), "10.0.0.9", "root"))
	for i := range 3 { // 3 from .8: not enough
		entries = append(entries, fail(now.Add(-time.Duration(i)*time.Minute), "10.0.0.8", "admin"))
	}
	if _, err := s.SaveLogs(ctx, entries); err != nil {
		t.Fatal(err)
	}
	var published []model.Event
	l := &Loop{Store: s, Writer: &Writer{Store: s}, Now: func() time.Time { return now },
		Publish: func(evs []model.Event) { published = append(published, evs...) }}
	l.init()
	l.loginFailures(ctx)
	if len(published) != 0 {
		t.Fatalf("under the limit: %+v", published)
	}
	// A fifth try, as another user, on another host the resolver didn't place.
	other := fail(now.Add(-30*time.Second), "10.0.0.9", "admin")
	other.DeviceID, other.Host = "", "db-01"
	if _, err := s.SaveLogs(ctx, []model.LogEntry{other}); err != nil {
		t.Fatal(err)
	}
	l.loginFailures(ctx)
	if len(published) != 1 {
		t.Fatalf("want one event, got %+v", published)
	}
	e := published[0]
	if e.Kind != model.EventLoginFailures || e.Subject != "login:10.0.0.9" || e.DeviceID != "" || e.ID == 0 ||
		e.Summary != "5 failed logins from 10.0.0.9 on 2 devices (db-01, web-01) in 10 minutes, as admin, root" {
		t.Errorf("event: %+v", e)
	}
	// Still over the limit a minute later: no second event within the hour.
	now = now.Add(time.Minute)
	l.loginFailures(ctx)
	if len(published) != 1 {
		t.Errorf("a second event within the hour: %+v", published[1:])
	}
	// The mirrored entry is a security warning, and isn't counted as a failed login itself.
	if m := FromEvent(e); m.Category != model.LogSecurity || m.Severity != model.SevWarning || m.Remote != "" {
		t.Errorf("mirror: %+v", m)
	}
	// One device only: the event is on it.
	g := store.LoginFailures{Remote: "10.0.0.7", N: 7, Devices: []string{"dev_web"}, Names: []string{"web-01"}}
	if e := LoginFailuresEvent(g, now, 10*time.Minute); e.DeviceID != "dev_web" || e.Summary != "7 failed logins from 10.0.0.7 on web-01 in 10 minutes" {
		t.Errorf("one device: %+v", e)
	}
}

// A source that can't be read raises one event after three scans in a row, and
// one when it answers again; a restart in between doesn't tell it twice.
func TestSourceFailing(t *testing.T) {
	s := openStore(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	var got []string
	start := func() *Loop {
		return &Loop{Store: s, Writer: &Writer{Store: s}, Publish: func(evs []model.Event) {
			for _, e := range evs {
				got = append(got, string(e.Kind)+" "+e.Summary)
			}
		}}
	}
	l := start()
	scan := func(ok bool) {
		now = now.Add(5 * time.Minute)
		r := store.Run{Collector: "nas", OK: ok, Finished: now}
		if !ok {
			r.Error = "401 unauthorized"
		}
		l.CycleDone([]store.Run{r, {Collector: "sw-core-01", OK: true, Finished: now}})
	}
	want := func(when string, w ...string) {
		t.Helper()
		if !slices.Equal(got, w) {
			t.Fatalf("%s: %q, want %q", when, got, w)
		}
	}
	scan(true)
	scan(false)
	scan(false)
	scan(true)
	scan(false)
	scan(false)
	want("two failures in a row, twice")
	scan(false)
	failing := "source_failing Rackward can't read nas: 401 unauthorized"
	want("third failure", failing)
	scan(false)
	l = start()
	for range 4 {
		scan(false)
	}
	want("still failing after a restart", failing)
	l = start()
	scan(true)
	scan(true)
	want("answers again", failing, "source_answers Rackward can read nas again")
}

// A source of a machine that may be off (decision 0190) says nothing while it can't be read; when that is taken back it does.
func TestSourceThatMayBeOff(t *testing.T) {
	s := openStore(t)
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	n, quiet := 0, true
	l := &Loop{Store: s, Writer: &Writer{Store: s}, Publish: func(evs []model.Event) { n += len(evs) },
		Quiet: func(context.Context) map[string]bool { return map[string]bool{"nas": quiet} }}
	for range 5 {
		now = now.Add(5 * time.Minute)
		l.CycleDone([]store.Run{{Collector: "nas", Error: "timeout", Finished: now}})
	}
	if n != 0 {
		t.Errorf("%d events about a NAS that may be off", n)
	}
	quiet = false
	l.CycleDone([]store.Run{{Collector: "nas", Error: "timeout", Finished: now.Add(time.Minute)}})
	if n != 1 {
		t.Errorf("%d events after it was taken back, want 1", n)
	}
}
