package alert

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// fakeSender counts messages.
type fakeSender struct {
	mu   sync.Mutex
	msgs []string // "url|title"
	fail bool
}

func (f *fakeSender) Send(_ context.Context, url, title, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return io.ErrUnexpectedEOF
	}
	f.msgs = append(f.msgs, url+"|"+title+"\n"+body)
	return nil
}

func (f *fakeSender) titles() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.msgs {
		out = append(out, strings.SplitN(strings.SplitN(m, "|", 2)[1], "\n", 2)[0])
	}
	return out
}

// testLab is a synthetic lab: router ─ switch ═(bond, 2 cables)═ host, and
// five guests on the host with two services each (ten services in all).
type testLab struct {
	t     *testing.T
	ctx   context.Context
	st    *store.Store
	now   time.Time
	state *diff.State
	svc   map[string]store.Service // "guest/name"
	sent  *fakeSender
	loop  *Loop
}

var guestNames = []string{"app", "media", "db", "web", "dns"}

func newLab(t *testing.T, rules ...Rule) *testLab {
	t.Helper()
	ctx := context.Background()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "a.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	l := &testLab{t: t, ctx: ctx, st: st, now: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC),
		svc: map[string]store.Service{}, sent: &fakeSender{}}

	dev := func(id string, kind model.DeviceKind, src string) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Kind: kind, Name: id, Status: model.StatusUp, Source: src,
			Sources: []string{src}}, Present: true, FirstSeen: l.now, LastSeen: l.now}
	}
	s := &diff.State{}
	s.Devices = append(s.Devices, dev("gw-01", model.KindRouter, "unifi"), dev("sw-core-01", model.KindSwitch, "swos"),
		dev("pve-01", model.KindServer, "proxmox"))
	for i, n := range guestNames {
		g := dev(n, model.KindOther, "proxmox")
		g.GuestKind, g.GuestID, g.ParentID = model.GuestLXC, string(rune('1'+i)), "pve-01"
		s.Devices = append(s.Devices, g)
	}
	port := func(dev, name string) model.Interface {
		return model.Interface{DeviceID: dev, Name: name, Kind: model.IfSFPPlus, OperUp: true, Source: "swos"}
	}
	s.Interfaces = []model.Interface{port("gw-01", "Port 1"), port("sw-core-01", "Port1"), port("sw-core-01", "Port13"),
		port("sw-core-01", "Port14"), port("pve-01", "bond0"), port("pve-01", "eno5"), port("pve-01", "eno6")}
	link := func(a, ai, b, bi string, src model.LinkSource) diff.Link {
		ea, eb := model.Endpoint{DeviceID: a, Interface: ai}, model.Endpoint{DeviceID: b, Interface: bi}
		return diff.Link{Link: model.Link{A: ea, B: eb, Source: src, Confidence: 60}, ID: diff.LinkID(ea, eb),
			Status: diff.LinkUp, FirstSeen: l.now, LastSeen: l.now}
	}
	s.Links = []diff.Link{link("gw-01", "Port 1", "sw-core-01", "Port1", model.LinkLLDP),
		link("sw-core-01", "Port13", "pve-01", "bond0", model.LinkLACP),
		link("sw-core-01", "Port14", "pve-01", "bond0", model.LinkLACP)}
	l.state = s
	l.save()

	var found []store.Discovered
	for i, n := range guestNames {
		for j, name := range []string{"HTTP :80", "SSH"} {
			port := []int{80, 22}[j]
			found = append(found, store.Discovered{DeviceID: n, Name: name, Port: port, Protocol: "tcp", Kind: "tcp",
				Target: "10.0.1." + string(rune('1'+i)) + ":" + string(rune('0'+j))})
		}
	}
	if _, err := st.SaveDiscovered(ctx, found, l.now, 60, 5); err != nil {
		t.Fatal(err)
	}
	l.reloadServices()
	var outs []store.Outcome
	for _, v := range l.svc {
		outs = append(outs, store.Outcome{CheckID: v.Check.ID, TS: l.now, OK: true, Status: checks.StatusUp})
	}
	if _, err := st.SaveCheckResults(ctx, outs, nil); err != nil {
		t.Fatal(err)
	}
	l.reloadServices()

	if len(rules) == 0 {
		rules = []Rule{{Name: "services", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}, Cooldown: 10 * time.Minute}}
	}
	l.loop = &Loop{Store: st, Rules: rules, Targets: map[string]string{"ntfy": "ntfy://ntfy.example/topic"},
		Sender: l.sent, GroupWait: 30 * time.Second, RecoveryWait: 10 * time.Minute, Log: quiet,
		Now: func() time.Time { return l.now }}
	l.loop.Trigger = l.cycle // the scheduler runs a cycle when asked
	return l
}

func (l *testLab) save() {
	l.t.Helper()
	if _, err := l.st.SaveCycle(l.ctx, l.state, nil, nil); err != nil {
		l.t.Fatal(err)
	}
}

func (l *testLab) reloadServices() {
	l.t.Helper()
	svcs, err := l.st.Services(l.ctx)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, v := range svcs {
		l.svc[v.DeviceID+"/"+v.Name] = v
	}
}

// cycle stores the current state as a finished collection cycle.
func (l *testLab) cycle() {
	l.t.Helper()
	l.save()
	l.loop.CycleDone(l.now)
}

// check records one result for each named service ("app/SSH"), like the
// check loop: three failures → service_down, one success → service_up.
func (l *testLab) check(ok bool, names ...string) {
	l.t.Helper()
	l.reloadServices()
	var outs []store.Outcome
	var evs []model.Event
	for _, n := range names {
		v, found := l.svc[n]
		if !found {
			l.t.Fatalf("no service %s", n)
		}
		prev := checks.State{Status: v.Check.Status, Fails: v.Check.Fails, Since: v.Check.Since}
		res := checks.Result{OK: ok, Detail: "connection refused"}
		if ok {
			res.Detail = "open"
		}
		next, tr := checks.Next(prev, res, l.now)
		outs = append(outs, store.Outcome{CheckID: v.Check.ID, TS: l.now, OK: ok, Detail: res.Detail,
			Status: next.Status, Fails: next.Fails, Since: next.Since})
		e := model.Event{TS: l.now, DeviceID: v.DeviceID, ServiceID: itoa(v.ID), Summary: n}
		switch tr {
		case checks.WentDown:
			e.Kind = model.EventServiceDown
		case checks.CameBackUp:
			e.Kind = model.EventServiceUp
		default:
			continue
		}
		evs = append(evs, e)
	}
	saved, err := l.st.SaveCheckResults(l.ctx, outs, evs)
	if err != nil {
		l.t.Fatal(err)
	}
	l.loop.Events(saved)
	l.loop.ChecksDone()
}

// down fails the named services three times (20 s apart), so they go down.
func (l *testLab) down(names ...string) {
	for range 3 {
		l.check(false, names...)
		l.wait(20 * time.Second)
	}
}

func (l *testLab) up(names ...string) { l.check(true, names...) }

// wait advances the clock in 5 s ticks, stepping the loop each tick.
func (l *testLab) wait(d time.Duration) {
	l.t.Helper()
	for end := l.now.Add(d); l.now.Before(end); {
		l.now = l.now.Add(5 * time.Second)
		if err := l.loop.Step(l.ctx); err != nil {
			l.t.Fatal(err)
		}
	}
}

func (l *testLab) setPorts(up bool, names ...string) {
	for i := range l.state.Interfaces {
		x := &l.state.Interfaces[i]
		for _, n := range names {
			if x.DeviceID+"/"+x.Name == n {
				x.OperUp = up
			}
		}
	}
}

func (l *testLab) setGuest(name string, status model.Status) {
	for i := range l.state.Devices {
		if l.state.Devices[i].ID == name {
			l.state.Devices[i].Status = status
		}
	}
}

func itoa(n int64) string { return ServiceKey(n)[len(keyService):] }

func allServices() []string {
	var out []string
	for _, g := range guestNames {
		out = append(out, g+"/HTTP :80", g+"/SSH")
	}
	return out
}

func (l *testLab) wantSent(n int, contains ...string) {
	l.t.Helper()
	got := l.sent.titles()
	if len(got) != n {
		l.t.Fatalf("sent %d messages, want %d: %q", len(got), n, got)
	}
	for i, c := range contains {
		if !strings.Contains(got[i], c) {
			l.t.Errorf("message %d = %q, want it to contain %q", i, got[i], c)
		}
	}
}

// Done-when 1: stopping one service sends one message; recovery sends one.
func TestOneServiceOneMessage(t *testing.T) {
	l := newLab(t)
	l.down("app/HTTP :80")
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app · HTTP :80 down")
	l.wait(10 * time.Minute) // still down: nothing more
	l.wantSent(1)
	l.up("app/HTTP :80")
	l.wait(30 * time.Second)
	l.wantSent(2, "DOWN", "RESOLVED: app · HTTP :80 down")
	l.wait(10 * time.Minute)
	l.wantSent(2)
}

// Done-when 2: a host with ten services goes away (its switch ports go down,
// its own API stops answering): one message, not eleven. Recovery: one.
func TestHostDownOneMessage(t *testing.T) {
	l := newLab(t, Rule{Name: "services", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}},
		Rule{Name: "infra", Kinds: []string{"link_down", "device_down", "device_gone", "guest_stopped"}, Notify: []string{"ntfy"}})
	l.setPorts(false, "sw-core-01/Port13", "sw-core-01/Port14")
	l.cycle()
	svcs := allServices()
	l.down(svcs[:4]...) // checks are staggered: some go down first…
	l.wait(20 * time.Second)
	l.cycle()
	l.down(svcs[4:]...) // …the rest a little later
	l.wait(time.Minute)
	// Two cycles later the bond's links are debounced down too.
	for i := range l.state.Links[1:] {
		l.state.Links[1+i].Status = diff.LinkDown
	}
	l.cycle()
	var evs []model.Event
	for _, x := range l.state.Links[1:] {
		evs = append(evs, model.Event{TS: l.now, Kind: model.EventLinkDown, DeviceID: "sw-core-01", LinkID: x.ID, Summary: "link down"})
	}
	saved, err := l.st.SaveCheckResults(l.ctx, nil, evs)
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Events(saved)
	l.wait(5 * time.Minute)
	l.wantSent(1, "DOWN: pve-01 unreachable")

	ins, err := l.st.Incidents(l.ctx, store.IncidentQuery{})
	if err != nil || len(ins) != 1 {
		t.Fatalf("incidents = %d (%v), want 1", len(ins), err)
	}
	if got := len(ins[0].Alerts); got != 12 {
		t.Errorf("incident has %d alerts, want 12 (10 services + 2 links)", got)
	}
	for _, a := range ins[0].Alerts {
		switch {
		case isLink(a.Subject) && a.State != store.AlertRoot: // the cables are the cause
			t.Errorf("alert %s: state %s, want root", a.Subject, a.State)
		case isService(a.Subject) && (a.State != store.AlertSuppressed || a.SuppressedBy != "pve-01"):
			t.Errorf("alert %s: state %s suppressed by %q, want suppressed by pve-01", a.Subject, a.State, a.SuppressedBy)
		}
	}

	// Back: ports up, links up, services recover one by one.
	l.setPorts(true, "sw-core-01/Port13", "sw-core-01/Port14")
	for i := range l.state.Links {
		l.state.Links[i].Status = diff.LinkUp
	}
	l.cycle()
	l.wait(10 * time.Second)
	l.wantSent(1) // host back, but its services aren't yet
	for _, s := range svcs {
		l.up(s)
		l.wait(10 * time.Second)
	}
	l.wait(time.Minute)
	l.wantSent(2, "DOWN", "RESOLVED: pve-01 unreachable")
	if !strings.Contains(l.sent.msgs[0], "Affected so far: 4 services:") ||
		!strings.Contains(l.sent.msgs[1], "All 10 services it affected are back too") {
		t.Errorf("message bodies:\n%s\n---\n%s", l.sent.msgs[0], l.sent.msgs[1])
	}
}

// Guests stopping one after another (a host shutting down cleanly), then the
// host going away: one message for all of it.
func TestHostShutdownGuestByGuest(t *testing.T) {
	l := newLab(t)
	svcs := allServices()
	l.setGuest("app", model.StatusDown)
	l.cycle()
	l.wait(30 * time.Second)
	l.down(svcs[0:2]...)
	l.setGuest("media", model.StatusDown)
	l.cycle()
	l.down(svcs[2:4]...)
	l.wait(10 * time.Second)
	// The host's API is gone now (Proxmox fails: guest state is stale), and so
	// is its uplink.
	l.setPorts(false, "sw-core-01/Port13", "sw-core-01/Port14")
	l.cycle()
	l.down(svcs[4:]...)
	l.wait(5 * time.Minute)
	l.wantSent(1, "DOWN: LXC app stopped") // sent before the rest showed up…
	ins, err := l.st.Incidents(l.ctx, store.IncidentQuery{})
	if err != nil || len(ins) != 1 || ins[0].Title != "pve-01 unreachable" {
		t.Fatalf("incidents %+v (%v), want one, now titled after the host", ins, err)
	}

	l.setPorts(true, "sw-core-01/Port13", "sw-core-01/Port14")
	l.setGuest("app", model.StatusUp)
	l.setGuest("media", model.StatusUp)
	l.cycle()
	l.up(svcs...)
	l.wait(time.Minute)
	l.wantSent(2, "DOWN", "RESOLVED: pve-01 unreachable") // …and the recovery names the real cause
	if !strings.Contains(l.sent.msgs[1], `First reported as "LXC app stopped"`) {
		t.Errorf("recovery body: %s", l.sent.msgs[1])
	}
}

// A stopped VM: its rule-matched guest_stopped is the root, its services'
// alerts are suppressed by it.
func TestGuestStoppedSuppressesItsServices(t *testing.T) {
	l := newLab(t, Rule{Name: "all", Kinds: []string{"service_down", "guest_stopped"}, Notify: []string{"ntfy"}})
	l.setGuest("db", model.StatusDown)
	l.cycle()
	saved, err := l.st.SaveCheckResults(l.ctx, nil, []model.Event{{TS: l.now, Kind: model.EventGuestStopped, DeviceID: "db", Summary: "db stopped"}})
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Events(saved)
	l.down("db/HTTP :80", "db/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: LXC db stopped")
	l.setGuest("db", model.StatusUp)
	l.cycle()
	l.wait(10 * time.Second)
	l.wantSent(1) // started, but its services are still down
	l.up("db/HTTP :80", "db/SSH")
	l.wait(10 * time.Second)
	l.wantSent(2, "DOWN", "RESOLVED: LXC db stopped")
}

// A guest that may be off (decision 0141): said while the alert is open, it closes without a "resolved"; said before, it
// never alerts. The switch taken back, it alerts again.
func TestGuestThatMayBeOff(t *testing.T) {
	l := newLab(t, Rule{Name: "all", Kinds: []string{"service_down", "guest_stopped"}, Notify: []string{"ntfy"}})
	stop := func() {
		t.Helper()
		l.now = l.now.Add(time.Hour) // past the cooldown
		l.setGuest("db", model.StatusDown)
		l.cycle()
		saved, err := l.st.SaveCheckResults(l.ctx, nil, []model.Event{{TS: l.now, Kind: model.EventGuestStopped, DeviceID: "db", Summary: "db stopped"}})
		if err != nil {
			t.Fatal(err)
		}
		l.loop.Events(saved)
		l.down("db/HTTP :80", "db/SSH")
		l.wait(2 * time.Minute)
	}
	start := func() {
		l.setGuest("db", model.StatusUp)
		l.cycle()
		l.up("db/HTTP :80", "db/SSH")
		l.wait(time.Minute)
	}
	fine := func(on bool) {
		t.Helper()
		if err := l.st.SetFineOff(l.ctx, []string{"db"}, on); err != nil {
			t.Fatal(err)
		}
	}
	open := func() int {
		t.Helper()
		in, err := l.st.Incidents(l.ctx, store.IncidentQuery{Open: true, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		return len(in)
	}
	stop()
	l.wantSent(1, "DOWN: LXC db stopped")
	fine(true)
	l.wait(10 * time.Second)
	l.wantSent(1) // closed, and nothing sent about it
	if n := open(); n != 0 {
		t.Errorf("%d alerts still open", n)
	}
	start()
	stop()
	l.wantSent(1)
	if n := open(); n != 0 {
		t.Errorf("%d alerts open about a guest that may be off", n)
	}
	start()
	fine(false)
	stop()
	l.wantSent(2, "", "DOWN: LXC db stopped")
}

// A problem that clears before its message is due sends nothing at all.
func TestFlapSendsNothing(t *testing.T) {
	l := newLab(t)
	l.down("web/SSH")
	l.wait(5 * time.Second)
	l.up("web/SSH")
	l.wait(5 * time.Minute)
	l.wantSent(0)
}

// Cooldown: the second outage of the same service within the cooldown waits
// for it, and is dropped if it clears first.
func TestCooldownDelaysRepeats(t *testing.T) {
	l := newLab(t)
	l.down("dns/SSH")
	l.wait(time.Minute)
	l.up("dns/SSH")
	l.wait(time.Minute)
	l.wantSent(2)
	l.down("dns/SSH") // again, inside the 10 min cooldown
	l.wait(2 * time.Minute)
	l.wantSent(2)
	l.up("dns/SSH")
	l.wait(time.Minute)
	l.wantSent(2) // cleared before the cooldown ended: nothing
	l.down("dns/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(2) // cooldown from the first message still running…
	l.wait(10 * time.Minute)
	l.wantSent(3, "DOWN", "RESOLVED", "DOWN") // …then it goes out, since it's still down
}

// A service that doesn't come back with its host alerts on its own after
// recovery_wait.
func TestStillDownAfterRecoveryWait(t *testing.T) {
	l := newLab(t)
	svcs := allServices()
	l.setPorts(false, "sw-core-01/Port13", "sw-core-01/Port14")
	l.cycle()
	l.down(svcs...)
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: pve-01 unreachable")
	l.setPorts(true, "sw-core-01/Port13", "sw-core-01/Port14")
	l.cycle()
	l.up(svcs[1:]...)
	l.wait(11 * time.Minute)
	l.wantSent(3, "DOWN", "RESOLVED: pve-01", "DOWN: app · HTTP :80 down")
}

// Two targets on one rule: each gets the message once.
func TestEachTargetOnce(t *testing.T) {
	l := newLab(t, Rule{Name: "r", Kinds: []string{"service_down"}, Notify: []string{"ntfy", "tg"}},
		Rule{Name: "r2", Kinds: []string{"service_down"}, Notify: []string{"tg"}})
	l.loop.Targets["tg"] = "telegram://token@telegram?chats=1"
	l.down("app/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(2)
}

// A message that can't be sent is tried again for as long as the problem lasts
// (decision 0131), not only a few times.
func TestSendRetriesWhileTheProblemLasts(t *testing.T) {
	l := newLab(t)
	l.sent.fail = true
	l.down("app/SSH")
	l.wait(20 * time.Minute)
	ns, err := l.st.Notifications(l.ctx, 10)
	if err != nil || len(ns) != 1 {
		t.Fatalf("notifications %d (%v)", len(ns), err)
	}
	if n := ns[0]; n.State != store.NotifyQueued || n.Attempts < 4 || n.Attempts > 8 || n.Error == "" {
		t.Errorf("notification = %s after %d attempts (%q), want still queued after 4–8", n.State, n.Attempts, n.Error)
	}
	l.sent.fail = false
	l.wait(20 * time.Minute)
	l.wantSent(1, "DOWN: app · SSH down")
}

// A recovery message isn't tried forever.
func TestRecoveryGivesUpAfterADay(t *testing.T) {
	l := newLab(t)
	l.down("app/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(1)
	l.sent.fail = true
	l.check(true, "app/SSH")
	l.wait(time.Minute)
	last := func() store.Notification {
		ns, err := l.st.Notifications(l.ctx, 10)
		if err != nil || len(ns) != 2 {
			t.Fatalf("notifications %d (%v)", len(ns), err)
		}
		return ns[0]
	}
	if n := last(); n.Kind != store.NotifyRecovery || n.State != store.NotifyQueued {
		t.Fatalf("after a minute: %s %s", n.Kind, n.State)
	}
	for range 50 {
		l.now = l.now.Add(31 * time.Minute)
		if err := l.loop.Step(l.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := last(); n.State != store.NotifyFailed {
		t.Errorf("after a day: %s, %d attempts", n.State, n.Attempts)
	}
}

func TestRetryIn(t *testing.T) {
	var got []int
	for n := 1; n <= 9; n++ {
		got = append(got, int(retryIn(n).Minutes()))
	}
	if want := []int{1, 1, 2, 4, 8, 16, 30, 30, 30}; !slices.Equal(got, want) {
		t.Errorf("pauses = %v, want %v", got, want)
	}
}

// failingStore fails its next reads of the inventory.
type failingStore struct {
	Store
	fails int
}

func (s *failingStore) LoadState(ctx context.Context) (*diff.State, error) {
	if s.fails > 0 {
		s.fails--
		return nil, errors.New("disk I/O error")
	}
	return s.Store.LoadState(ctx)
}

// An error while matching keeps the event for the next step (decision 0131).
func TestEventSurvivesAnError(t *testing.T) {
	l := newLab(t)
	if err := l.loop.Step(l.ctx); err != nil {
		t.Fatal(err)
	}
	l.loop.Store = &failingStore{Store: l.st, fails: 1}
	l.check(false, "app/SSH")
	l.check(false, "app/SSH")
	l.check(false, "app/SSH") // service_down
	if err := l.loop.Step(l.ctx); err == nil {
		t.Fatal("the failing read wasn't met")
	}
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app · SSH down")
}

// An event saved just before a restart still alerts, once; one from long ago
// doesn't, and neither does history on the first start with this cursor.
func TestEventSurvivesARestart(t *testing.T) {
	l := newLab(t)
	if err := l.loop.Begin(l.ctx); err != nil {
		t.Fatal(err)
	}
	restart := func() {
		old := l.loop
		l.loop = &Loop{Store: l.st, Rules: old.Rules, Targets: old.Targets, Sender: l.sent, GroupWait: old.GroupWait,
			RecoveryWait: old.RecoveryWait, Log: old.Log, Now: old.Now, Trigger: l.cycle}
		if err := l.loop.Begin(l.ctx); err != nil {
			t.Fatal(err)
		}
	}
	l.check(false, "app/SSH")
	l.check(false, "app/SSH")
	l.check(false, "app/SSH") // service_down saved, and no step before the stop
	restart()
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app · SSH down")
	restart()
	l.wait(2 * time.Minute)
	l.wantSent(1)

	l.check(false, "media/SSH")
	l.check(false, "media/SSH")
	l.check(false, "media/SSH")
	l.now = l.now.Add(48 * time.Hour)
	restart()
	l.wait(2 * time.Minute)
	l.wantSent(1)
}

func TestFirstStartIgnoresHistory(t *testing.T) {
	l := newLab(t)
	l.check(false, "app/SSH")
	l.check(false, "app/SSH")
	l.check(false, "app/SSH")
	l.loop.oldest = 0 // published to nobody: it happened before this version ran
	if err := l.loop.Begin(l.ctx); err != nil {
		t.Fatal(err)
	}
	l.wait(2 * time.Minute)
	l.wantSent(0)
}

func TestNoticeOncePerEvent(t *testing.T) {
	l := newLab(t, Rule{Name: "new", Kinds: []string{"device_new"}, Notify: []string{"ntfy"}},
		Rule{Name: "new2", Kinds: []string{"device_new"}, Notify: []string{"ntfy"}})
	saved, err := l.st.SaveCheckResults(l.ctx, nil, []model.Event{{TS: l.now, Kind: model.EventDeviceNew, DeviceID: "web", Summary: "new device web"}})
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Events(saved)
	l.wait(10 * time.Second)
	l.wantSent(1, "new device web")
}

// A roam is a notice a rule has to ask for: one message when it does, none from a rule for other kinds.
func TestWiFiRoamedNotice(t *testing.T) {
	if !IsNotice(model.EventWiFiRoamed) {
		t.Fatal("wifi_roamed is not a notice kind")
	}
	l := newLab(t, Rule{Name: "roams", Kinds: []string{"wifi_roamed"}, Notify: []string{"ntfy"}},
		Rule{Name: "others", Kinds: []string{"device_new", "ip_changed", "link_moved"}, Notify: []string{"ntfy"}})
	saved, err := l.st.SaveCheckResults(l.ctx, nil, []model.Event{{TS: l.now, Kind: model.EventWiFiRoamed, DeviceID: "web",
		Subject: "wifi:web", Summary: "phone-01 moved from ap-hall to ap-office"}})
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Events(saved)
	l.wait(10 * time.Second)
	l.wantSent(1, "phone-01 moved from ap-hall to ap-office")
}

func TestTestMessage(t *testing.T) {
	l := newLab(t)
	if err := l.loop.Test(l.ctx, "ntfy"); err != nil {
		t.Fatal(err)
	}
	if err := l.loop.Test(l.ctx, "nope"); err == nil {
		t.Fatal("unknown target accepted")
	}
	l.wantSent(1, "Rackward test")
}

func TestRuleFilters(t *testing.T) {
	l := newLab(t)
	g := l.graph()
	e := model.Event{Kind: model.EventServiceDown, DeviceID: "app", ServiceID: itoa(l.svc["app/SSH"].ID)}
	for _, c := range []struct {
		r    Rule
		want bool
	}{
		{Rule{Kinds: []string{"service_down"}}, true},
		{Rule{Kinds: []string{"link_down"}}, false},
		{Rule{Kinds: []string{"service_down"}, Device: []string{"ap*"}}, true},
		{Rule{Kinds: []string{"service_down"}, Device: []string{"pve-*"}}, true}, // the guest's host
		{Rule{Kinds: []string{"service_down"}, Device: []string{"media"}}, false},
		{Rule{Kinds: []string{"service_down"}, Service: []string{"ssh"}}, true},
		{Rule{Kinds: []string{"service_down"}, Service: []string{"http*"}}, false},
	} {
		if got := c.r.Matches(e, g); got != c.want {
			t.Errorf("%+v matches = %v, want %v", c.r, got, c.want)
		}
	}
}

func (l *testLab) graph() *Graph {
	st, err := l.st.LoadState(l.ctx)
	if err != nil {
		l.t.Fatal(err)
	}
	svcs, err := l.st.Services(l.ctx)
	if err != nil {
		l.t.Fatal(err)
	}
	med, err := l.st.LoadMedia(l.ctx)
	if err != nil {
		l.t.Fatal(err)
	}
	return NewGraph(st, svcs, med, l.now)
}

func TestRootWalk(t *testing.T) {
	l := newLab(t)
	ssh := ServiceKey(l.svc["app/SSH"].ID)
	if got := l.graph().chain(ssh); strings.Join(got, " ") != ssh+" device:app device:pve-01 device:sw-core-01 device:gw-01" {
		t.Fatalf("chain = %v", got)
	}
	// One of two bond cables down: still reachable.
	l.setPorts(false, "sw-core-01/Port13")
	l.save()
	if f := l.graph().Check("device:pve-01"); f.Down {
		t.Fatalf("one cable down → %+v", f)
	}
	l.setPorts(false, "sw-core-01/Port14")
	l.save()
	f := l.graph().Root(ssh)
	if f.Key != "device:pve-01" || !f.Down || !strings.Contains(f.Cause, "sw-core-01 Port13, Port14") || len(f.Covers) != 2 {
		t.Fatalf("root = %+v", f)
	}
	// The switch itself offline: it is the root, higher up.
	l.state.Devices[1].Status = model.StatusDown
	l.save()
	if f := l.graph().Root(ssh); f.Key != "device:sw-core-01" {
		t.Fatalf("root = %+v, want the switch", f)
	}
}

func TestDark(t *testing.T) {
	l := newLab(t)
	// Every check on one guest failing: that guest is not answering…
	for _, n := range []string{"app/HTTP :80", "app/SSH"} {
		l.check(false, n)
	}
	g := l.graph()
	if f := g.Check("device:app"); !f.Down || !strings.Contains(f.Title, "not answering") {
		t.Fatalf("app = %+v", f)
	}
	// …but its host is not blamed for one guest.
	if f := g.Check("device:pve-01"); f.Down {
		t.Fatalf("host = %+v", f)
	}
	l.check(false, allServices()...)
	if f := l.graph().Check("device:pve-01"); !f.Down || !strings.Contains(f.Cause, "all 10 services") {
		t.Fatalf("host = %+v", f)
	}
}

// Containers in a VM count for the host too, as one place with their VM.
func TestDarkNestedGuests(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	dev := func(id, parent string, k model.GuestKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: id, ParentID: parent, GuestKind: k, Status: model.StatusUp, Source: "proxmox"}, Present: true}
	}
	devs := []diff.Device{dev("pve", "", ""), dev("vm1", "pve", model.GuestVM), dev("vm2", "pve", model.GuestVM),
		dev("ctr1", "vm1", model.GuestContainer), dev("ctr2", "vm1", model.GuestContainer)}
	for _, c := range []struct {
		name string
		up   map[string]bool // the devices with a check, and whether it answers
		off  string          // a stopped guest
		down []string
	}{
		{"a container in one VM answers", map[string]bool{"vm1": false, "vm2": false, "ctr1": true}, "", nil},
		{"the host and both containers fail", map[string]bool{"pve": false, "ctr1": false, "ctr2": false}, "", []string{"pve", "vm1"}},
		{"only one VM's containers fail", map[string]bool{"ctr1": false, "ctr2": false}, "", []string{"vm1"}},
		{"both VMs fail", map[string]bool{"vm2": false, "ctr1": false}, "", []string{"pve"}},
		{"the one that answers is in a stopped VM", map[string]bool{"pve": false, "vm2": false, "ctr1": true}, "vm1", []string{"pve", "vm1"}},
	} {
		st := &diff.State{Devices: slices.Clone(devs)}
		for i := range st.Devices {
			if st.Devices[i].ID == c.off {
				st.Devices[i].Status = model.StatusDown
			}
		}
		var svcs []store.Service
		for _, d := range devs {
			ok, has := c.up[d.ID]
			if !has {
				continue
			}
			v := store.Service{ID: int64(len(svcs) + 1), DeviceID: d.ID, Name: d.ID, Port: 80, DevicePresent: true}
			v.Check.ID, v.Check.Enabled, v.Check.LastTS, v.Check.LastOK, v.Check.Status = v.ID, true, now, ok, checks.StatusUp
			if !ok {
				v.Check.Status = checks.StatusDown
			}
			svcs = append(svcs, v)
		}
		g := NewGraph(st, svcs, nil, now)
		for _, d := range []string{"pve", "vm1"} {
			if got, want := g.Check(DeviceKey(d)).Down, slices.Contains(c.down, d); got != want {
				t.Errorf("%s: %s down = %v, want %v", c.name, d, got, want)
			}
		}
		// What decides is asked again first: everything on the host, from any of its guests.
		if host, ids := g.related(DeviceKey("ctr1")); host != "pve" || len(ids) != len(svcs) {
			t.Errorf("%s: checked again: %s %v, want all %d", c.name, host, ids, len(svcs))
		}
	}
}

// A guest alerts, and then its whole host fails: one incident, one message,
// also when the guest is a container in a VM.
func TestHostFailsAfterItsGuest(t *testing.T) {
	for _, nested := range []bool{false, true} {
		l := newLab(t)
		if nested { // web and db are containers in the VM app
			for i := range l.state.Devices {
				switch d := &l.state.Devices[i]; d.ID {
				case "app":
					d.GuestKind = model.GuestVM
				case "web", "db":
					d.GuestKind, d.ParentID = model.GuestContainer, "app"
				}
			}
			l.cycle()
		}
		l.down("web/HTTP :80", "web/SSH")
		l.wait(40 * time.Second)
		l.down("app/HTTP :80", "app/SSH", "media/HTTP :80", "media/SSH", "db/HTTP :80", "db/SSH", "dns/HTTP :80", "dns/SSH")
		l.wait(3 * time.Minute)
		ins, err := l.st.Incidents(l.ctx, store.IncidentQuery{})
		if err != nil {
			t.Fatal(err)
		}
		if len(ins) != 1 || ins[0].Key != DeviceKey("pve-01") {
			t.Errorf("nested %v: incidents %+v", nested, ins)
		}
		l.wantSent(1, "web not answering")
	}
}

func TestRedact(t *testing.T) {
	url := "telegram://123456:SECRETTOKEN@telegram?chats=42"
	msg := `failed to send: Post "https://api.telegram.org/bot123456:SECRETTOKEN/sendMessage": dial tcp: timeout; ` + url
	got := Redact(msg, url)
	if strings.Contains(got, "SECRET") || strings.Contains(got, "123456") {
		t.Fatalf("token survived: %s", got)
	}
	if Service(url) != "telegram" || Service("generic+https://x/y") != "generic" {
		t.Fatal("Service()")
	}
	if err := ValidateURL("ntfy://ntfy.sh/topic"); err != nil {
		t.Errorf("ntfy: %v", err)
	}
	if err := ValidateURL("nosuch://x"); err == nil || strings.Contains(err.Error(), "nosuch://x") {
		t.Errorf("unknown service: %v", err)
	}
}

// An immediate rule (a critical service) sends as soon as service_down is
// recorded: no fresh look, no group wait. A default rule matching the same
// event doesn't send it twice.
func TestImmediateRule(t *testing.T) {
	l := newLab(t,
		Rule{Name: "critical", Kinds: []string{"service_down"}, Device: []string{"media"}, Notify: []string{"ntfy"}, Immediate: true},
		Rule{Name: "services", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}})
	for range 2 {
		l.check(false, "media/HTTP :80")
		l.now = l.now.Add(20 * time.Second)
	}
	l.check(false, "media/HTTP :80") // third failure → service_down
	if err := l.loop.Step(l.ctx); err != nil {
		t.Fatal(err)
	}
	l.wantSent(1, "DOWN: media · HTTP :80 down") // the same step: nothing waited
	l.wait(5 * time.Minute)
	l.wantSent(1)
	l.up("media/HTTP :80")
	l.wait(10 * time.Second)
	l.wantSent(2, "DOWN", "RESOLVED")

	// A service no immediate rule covers still waits for the fresh look + group wait.
	l.down("app/SSH")
	l.wantSent(2)
	l.wait(time.Minute)
	l.wantSent(3, "DOWN", "RESOLVED", "DOWN: app · SSH down")
}

// Immediate still uses dependency suppression on what is stored: a host
// already known to be cut off is blamed, not the critical service.
func TestImmediateRuleStillSuppressed(t *testing.T) {
	l := newLab(t, Rule{Name: "critical", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}, Immediate: true})
	l.setPorts(false, "sw-core-01/Port13", "sw-core-01/Port14")
	l.cycle()
	l.down(allServices()...)
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: pve-01 unreachable")
}

// saveMedia stores a media pipeline (as the media loop would) with events.
func (l *testLab) saveMedia(st *store.MediaState, evs ...model.Event) {
	l.t.Helper()
	for i := range evs {
		evs[i].TS = l.now
	}
	saved, err := l.st.SaveMedia(l.ctx, st, evs)
	if err != nil {
		l.t.Fatal(err)
	}
	l.loop.Events(saved)
}

// M6b Done-when: stopping one stage of the media stack raises one alert, not
// one per stuck request, and its recovery one message.
func TestMediaStageDownOneMessage(t *testing.T) {
	l := newLab(t,
		Rule{Name: "services", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}},
		Rule{Name: "media", Kinds: []string{"media_stage_down", "media_request_stuck"}, Notify: []string{"ntfy"}})
	web := l.svc["media/HTTP :80"]
	pipeline := func(status string, stuck bool) *store.MediaState {
		st := &store.MediaState{At: l.now, Apps: []store.MediaApp{
			{Name: "seerr", Kind: "seerr", Status: "up", Health: "ok", DeviceID: "web"},
			{Name: "radarr", Kind: "radarr", Status: status, Health: map[string]string{"up": "ok", "down": "down"}[status],
				DeviceID: "media", ServiceID: web.ID, Since: l.now}}}
		for i := range 5 {
			r := store.MediaRequest{App: "seerr", ID: i + 1, Type: "movie", Title: fmt.Sprintf("Title %d", i), Stage: "searching",
				StageApp: "radarr", Since: l.now, Stuck: stuck}
			if status == "down" {
				r.Blocked = "radarr"
			}
			st.Requests = append(st.Requests, r)
		}
		return st
	}
	l.saveMedia(pipeline("up", false))
	l.wait(time.Minute)

	// Radarr stopped: its port's check fails, the media loop sees it down…
	l.down("media/HTTP :80")
	l.saveMedia(pipeline("down", false), model.Event{Kind: model.EventMediaStageDown, Subject: "app:radarr",
		DeviceID: "media", ServiceID: itoa(web.ID), Summary: "radarr (radarr) is down"})
	l.wait(2 * time.Minute)
	// …and once it has been down a while, every request waiting on it is stuck.
	var evs []model.Event
	for i := range 5 {
		evs = append(evs, model.Event{Kind: model.EventMediaRequestStuck, Subject: fmt.Sprintf("request:seerr/%d", i+1),
			DeviceID: "media", Summary: "stuck"})
	}
	l.saveMedia(pipeline("down", true), evs...)
	l.wait(5 * time.Minute)
	l.wantSent(1, "DOWN: media · HTTP :80 down")
	ins, err := l.st.Incidents(l.ctx, store.IncidentQuery{})
	if err != nil || len(ins) != 1 || len(ins[0].Alerts) != 7 {
		t.Fatalf("incidents %d (%v); want 1 with 7 alerts (service, stage, 5 requests)", len(ins), err)
	}

	// Back: the port answers, the stage is up, the requests move again.
	l.up("media/HTTP :80")
	l.saveMedia(pipeline("up", false), model.Event{Kind: model.EventMediaStageUp, Subject: "app:radarr", DeviceID: "media",
		Summary: "radarr is answering again"})
	l.wait(time.Minute)
	l.wantSent(2, "DOWN", "RESOLVED")
}

// A check on another address of a media app (a router's port forward that
// leads to it) fails with the app: it joins the app's incident.
func TestMediaAliasServiceJoinsApp(t *testing.T) {
	l := newLab(t, Rule{Name: "services", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}})
	web, fwd := l.svc["media/HTTP :80"], l.svc["web/HTTP :80"] // web's :80 plays the forward to media's
	app := store.MediaApp{Name: "radarr", Kind: "radarr", Status: "up", Health: "ok", DeviceID: "media", ServiceID: web.ID,
		Aliases: []string{"10.0.1.14:80"}, AliasServices: []int64{fwd.ID}}
	l.saveMedia(&store.MediaState{At: l.now, Apps: []store.MediaApp{app}})
	l.down("media/HTTP :80", "web/HTTP :80")
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: media · HTTP :80 down")
	l.up("media/HTTP :80", "web/HTTP :80")
	l.wait(time.Minute)
	l.wantSent(2, "DOWN", "RESOLVED")
}

// Targets added in the app: stored sealed, used for sending, listed without URL.
func TestTargetsAddedInTheApp(t *testing.T) {
	l := newLab(t, Rule{Name: "services", Kinds: []string{"service_down"}, Notify: []string{"phone"}})
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Box, l.loop.TargetStore = box, l.st
	const url = "generic+https://hooks.example/very-secret-token"
	if err := l.loop.SaveTarget(l.ctx, "phone", url); err != nil {
		t.Fatal(err)
	}
	if err := l.loop.SaveTarget(l.ctx, "ntfy", url); !errors.Is(err, ErrTargetFromConfig) {
		t.Fatalf("replace a config target: %v", err)
	}
	if err := l.loop.SaveTarget(l.ctx, "bad", "nosuch://x"); err == nil {
		t.Fatal("unknown service accepted")
	}
	var stored string
	if err := l.st.DB().QueryRowContext(l.ctx, `SELECT url FROM alert_target WHERE name = 'phone'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "very-secret-token") {
		t.Fatalf("stored in clear: %s", stored)
	}
	list := l.loop.TargetList(l.ctx)
	if len(list) != 2 || list[1].Name != "phone" || list[1].From != FromUI || list[1].Service != "generic" {
		t.Fatalf("targets = %+v", list)
	}
	l.down("app/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app · SSH down")
	if !strings.HasPrefix(l.sent.msgs[0], url+"|") {
		t.Fatalf("sent to %q", strings.SplitN(l.sent.msgs[0], "|", 2)[0])
	}
	if err := l.loop.RemoveTarget(l.ctx, "phone"); err != nil {
		t.Fatal(err)
	}
}

// No targets at all is an empty list, not nil: the API sends it as [] and the
// alerts page reads its length (a nil here blanked the page).
func TestTargetListEmptyIsNotNil(t *testing.T) {
	var l Loop
	list := l.TargetList(context.Background())
	if list == nil || len(list) != 0 {
		t.Fatalf("TargetList() = %#v, want an empty, non-nil list", list)
	}
}

// Rules made in the app (decision 0027): validated, used for sending like a
// config rule, listed with their origin; a config rule's name can't be taken,
// and a target can't be removed while an app rule sends to it.
func TestRulesAddedInTheApp(t *testing.T) {
	l := newLab(t, Rule{Name: "from-config", Kinds: []string{"device_down"}, Notify: []string{"ntfy"}})
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Box, l.loop.TargetStore, l.loop.RuleStore = box, l.st, l.st
	if err := l.loop.SaveTarget(l.ctx, "phone", "generic+https://hooks.example/token"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []RuleInfo{
		{Name: "x", Kinds: []string{"service_down"}, Notify: []string{"nobody"}}, // unknown target
		{Name: "x", Kinds: []string{"service_up"}, Notify: []string{"phone"}},    // recovery kind
		{Name: "x", Notify: []string{"phone"}},                                   // no kinds
		{Name: "x", Kinds: []string{"service_down"}, Notify: []string{"phone"}, CooldownS: 3 * 86400},
	} {
		if err := l.loop.SaveRule(l.ctx, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := l.loop.SaveRule(l.ctx, RuleInfo{Name: "from-config", Kinds: []string{"service_down"}, Notify: []string{"phone"}}); !errors.Is(err, ErrRuleFromConfig) {
		t.Errorf("config name: %v", err)
	}
	if err := l.loop.SaveRule(l.ctx, RuleInfo{Name: "Services down", Kinds: []string{"service_down"}, Notify: []string{"phone"}}); err != nil {
		t.Fatal(err)
	}
	list := l.loop.RuleList(l.ctx)
	if len(list) != 2 || list[0].From != FromConfig || list[1].Name != "Services down" || list[1].From != FromUI {
		t.Fatalf("rules = %+v", list)
	}
	l.down("app/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app · SSH down")
	if err := l.loop.RemoveTarget(l.ctx, "phone"); !errors.Is(err, ErrTargetInUse) {
		t.Errorf("remove a target in use: %v", err)
	}
	if err := l.loop.RemoveRule(l.ctx, "Services down"); err != nil {
		t.Fatal(err)
	}
	if err := l.loop.RemoveTarget(l.ctx, "phone"); err != nil {
		t.Errorf("remove the target after its rule: %v", err)
	}
}

// A removed device resolves its incident without claiming it came back.
func TestRecoveryMessageForARemovedDevice(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	in := &store.Incident{Title: "db-01 stopped", Roots: []string{DeviceKey("dev_gone")}, OpenedAt: now, ClearedAt: now}
	_, body := recoveryMessage(in, NewGraph(&diff.State{}, nil, nil, now), "", now)
	if !strings.Contains(body, "Removed from the inventory") || strings.Contains(body, "Back after") {
		t.Errorf("body = %q", body)
	}
}
