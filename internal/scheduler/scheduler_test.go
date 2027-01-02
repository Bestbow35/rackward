package scheduler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// replay is a collector that parses a fixture directory; mutate can edit the
// snapshot (e.g. stop a VM) before it's returned.
type replay struct {
	name, kind, dir string
	mutate          func(*collector.Snapshot)
	err             error
	hang, panics    bool
}

func (r *replay) Name() string { return r.name }
func (r *replay) Kind() string { return r.kind }
func (r *replay) Collect(ctx context.Context) (*collector.Snapshot, error) {
	switch {
	case r.panics:
		panic("boom")
	case r.hang:
		<-ctx.Done()
		return nil, ctx.Err()
	case r.err != nil:
		return nil, r.err
	}
	raw, err := collector.ReadRaw(r.dir)
	if err != nil {
		return nil, err
	}
	p, _ := collector.ParserFor(r.kind)
	s, err := p(r.name, raw)
	if err == nil && r.mutate != nil {
		r.mutate(s)
	}
	return s, err
}

func labCollectors() (u, sw, pve *replay) {
	return &replay{name: "unifi", kind: "unifi", dir: "../../testdata/unifi/unifi-os"},
		&replay{name: "swos", kind: "swos", dir: "../../testdata/swos/2.18"},
		&replay{name: "proxmox", kind: "proxmox", dir: "../../testdata/proxmox/9.2"}
}

func newSched(t *testing.T, cs ...collector.Collector) (*Scheduler, *store.Store) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	return &Scheduler{Collectors: cs, Store: st, Interval: time.Hour, Timeout: 200 * time.Millisecond,
		GoneAfter: 2, Log: log, Now: func() time.Time { now = now.Add(time.Second); return now }}, st
}

func kinds(evs []model.Event) []model.EventKind {
	var out []model.EventKind
	for _, e := range evs {
		out = append(out, e.Kind)
	}
	return out
}

// M2 Done-when, on recorded data: VM stop → guest_stopped within one cycle;
// a pulled cable → link_down after two cycles; no change → zero events.
func TestDoneWhenOnFixtures(t *testing.T) {
	u, sw, pve := labCollectors()
	s, st := newSched(t, u, sw, pve)
	ctx := context.Background()

	c, err := s.RunCycle(ctx)
	if err != nil || len(c.Events) != 1 || c.Events[0].Kind != model.EventBaseline {
		t.Fatalf("baseline: %v %v", kinds(c.Events), err)
	}
	for i := range 2 {
		if c, _ := s.RunCycle(ctx); len(c.Events) != 0 {
			t.Fatalf("no-change cycle %d: %v", i, kinds(c.Events))
		}
	}

	pve.mutate = func(s *collector.Snapshot) { s.Guests[3].Status = model.StatusDown }
	if c, _ := s.RunCycle(ctx); len(c.Events) != 1 || c.Events[0].Kind != model.EventGuestStopped {
		t.Fatalf("stop a VM: %v", kinds(c.Events))
	}
	pve.mutate = nil
	_, _ = s.RunCycle(ctx) // started again

	u.mutate = func(s *collector.Snapshot) {
		var keep []model.Neighbor
		for _, n := range s.Neighbors {
			if n.LocalPort != "Port 17" && n.PortID != "Port 17" {
				keep = append(keep, n)
			}
		}
		s.Neighbors = keep
	}
	if c, _ := s.RunCycle(ctx); len(c.Events) != 0 {
		t.Fatalf("unplug, cycle 1: %v", kinds(c.Events))
	}
	if c, _ := s.RunCycle(ctx); len(c.Events) != 1 || c.Events[0].Kind != model.EventLinkDown {
		t.Fatalf("unplug, cycle 2: %v", kinds(c.Events))
	}

	evs, err := st.Events(ctx, store.EventQuery{})
	if err != nil || len(evs) != 4 { // baseline, stopped, started, link_down
		t.Errorf("stored events: %v %v", kinds(evs), err)
	}
}

// An alert asks for an extra cycle within seconds. It mustn't use up
// gone_after_cycles: a controller that just restarted can still be missing its
// neighbour tables then, and every cable would be reported down.
func TestExtraCycleDoesNotCountAsMissed(t *testing.T) {
	u, sw, pve := labCollectors()
	s, st := newSched(t, u, sw, pve)
	clock := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return clock } // read by the one Run goroutine
	done := make(chan *Cycle, 8)
	s.Done = func(c *Cycle) { done <- c }
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	cycle := func(start func()) []model.EventKind {
		t.Helper()
		start()
		select {
		case c := <-done:
			return kinds(c.Events)
		case <-time.After(60 * time.Second):
			t.Fatal("no cycle")
			return nil
		}
	}
	cycle(func() { go func() { stopped <- s.Run(ctx) }() }) // baseline

	u.mutate = func(s *collector.Snapshot) { s.Neighbors = nil }
	for i := range 3 {
		if got := cycle(s.Trigger); len(got) != 0 {
			t.Fatalf("extra cycle %d: %v", i, got)
		}
	}
	links, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range links.Links {
		if l.Missing != 0 || l.Status != "up" {
			t.Errorf("link %s after extra cycles: missing %d, %s", l.ID, l.Missing, l.Status)
		}
	}

	// A person's Scan still confirms it at once.
	got := cycle(s.Scan)
	got = append(got, cycle(func() {})...)
	if !slices.Contains(got, model.EventLinkDown) {
		t.Errorf("after Scan: %v, want link_down", got)
	}
	cancel()
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Errorf("Run returned %v", err)
	}
}

func TestSlowFailingAndPanickingCollectors(t *testing.T) {
	u, sw, pve := labCollectors()
	slow := &replay{name: "slow", kind: "unifi", hang: true}
	bad := &replay{name: "bad", kind: "unifi", err: errors.New("HTTP 401")}
	crash := &replay{name: "crash", kind: "unifi", panics: true}
	s, st := newSched(t, u, sw, pve, slow, bad, crash)
	c, err := s.RunCycle(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The hanging collector is cut off at its own timeout (200 ms), however
	// long the rest of the cycle takes on a slow (race-enabled) CI runner.
	for _, r := range c.Runs {
		if r.Collector == "slow" && (r.OK || r.Finished.Sub(r.Started) > time.Second) {
			t.Errorf("hanging collector not cut off at its timeout: ok=%v took %s", r.OK, r.Finished.Sub(r.Started))
		}
	}
	if c.Devices < 50 {
		t.Errorf("healthy collectors' data missing: %d devices", c.Devices)
	}
	runs, _ := st.LastRuns(context.Background())
	failed := map[string]string{}
	for _, r := range runs {
		if !r.OK {
			failed[r.Collector] = r.Error
		}
	}
	if len(runs) != 6 || len(failed) != 3 || failed["bad"] != "HTTP 401" {
		t.Errorf("runs: %+v", runs)
	}
}

func TestRunLoopAndTrigger(t *testing.T) {
	var n atomic.Int32
	u, _, _ := labCollectors()
	u.mutate = func(*collector.Snapshot) { n.Add(1) }
	s, _ := newSched(t, u)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for n.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s.Trigger()
	for n.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run returned %v", err)
	}
	if n.Load() < 2 {
		t.Errorf("cycles run: %d (first cycle + trigger)", n.Load())
	}
}

// After a restart the network can come up later than Rackward: the first cycle
// is repeated soon, until a cycle finds the network. Any other failure waits for the schedule.
func TestRunStartsAgainWithoutNetwork(t *testing.T) {
	noNet := fmt.Errorf("GET /status: %w", &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ENETUNREACH)})
	refused := fmt.Errorf("GET /status: %w", &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)})
	noDNS := fmt.Errorf("GET /status: %w", &net.DNSError{Err: "dial udp 10.0.0.1:53: connect: network is unreachable", Name: "api.example.com"})
	noName := fmt.Errorf("GET /status: %w", &net.DNSError{Err: "no such host", Name: "api.example.com", IsNotFound: true})
	for _, c := range []struct {
		name string
		errs []error // per cycle; nil after the last
		want int
	}{
		{"the network comes up", []error{noNet, noNet}, 3},
		{"it never does", []error{noNet, noNet, noNet, noNet, noNet, noNet, noNet, noNet}, 4},
		{"it's lost again later", []error{noNet, nil, noNet}, 2},
		{"names can't be looked up yet", []error{noDNS}, 2},
		{"a name that doesn't exist", []error{noName, noName}, 1},
		{"another failure", []error{refused, refused}, 1},
		{"all well", nil, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			var n atomic.Int32
			s, _ := newSched(t, collectFunc(func() error {
				if i := int(n.Add(1)) - 1; i < len(c.errs) {
					return c.errs[i]
				}
				return nil
			}))
			s.Interval = time.Hour
			s.startAgain = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
			ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
			defer cancel()
			_ = s.Run(ctx)
			if got := int(n.Load()); got != c.want {
				t.Errorf("%d cycles, want %d", got, c.want)
			}
		})
	}
}

type collectFunc func() error

func (collectFunc) Name() string { return "late" }
func (collectFunc) Kind() string { return "late" }
func (f collectFunc) Collect(context.Context) (*collector.Snapshot, error) {
	if err := f(); err != nil {
		return nil, err
	}
	return &collector.Snapshot{}, nil
}

// A person's Scan runs gone_after_cycles cycles in a row, so a device that
// moved is confirmed by one click; a plain Trigger stays one cycle.
func TestScanRunsGoneAfterCycles(t *testing.T) {
	var n atomic.Int32
	u, _, _ := labCollectors()
	u.mutate = func(*collector.Snapshot) { n.Add(1) }
	s, _ := newSched(t, u)
	s.GoneAfter = 3
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	waitFor := func(want int32) {
		t.Helper()
		// A cycle takes a second or two under the race detector; a loaded CI runner needs far longer.
		// The wait ends as soon as the count is reached, so a generous limit costs nothing.
		for deadline := time.Now().Add(60 * time.Second); n.Load() < want && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		if n.Load() != want {
			t.Fatalf("cycles run: %d, want %d", n.Load(), want)
		}
	}
	waitFor(1) // the first cycle
	s.Trigger()
	waitFor(2) // one for a plain trigger
	s.Scan()
	waitFor(5) // three for a scan
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run returned %v", err)
	}
	if n.Load() != 5 {
		t.Errorf("cycles run: %d, want 5", n.Load())
	}
}

// Publish gets only cycles with events; Done gets every saved cycle.
func TestPublishAndDoneHooks(t *testing.T) {
	u, sw, pve := labCollectors()
	s, _ := newSched(t, u, sw, pve)
	var published, done int
	s.Publish = func(evs []model.Event) { published += len(evs) }
	s.Done = func(c *Cycle) { done++ }
	for range 2 {
		if _, err := s.RunCycle(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if published != 1 || done != 2 {
		t.Errorf("published %d events (want the 1 baseline), done %d cycles (want 2)", published, done)
	}
}

// Health is read on the first cycle, then again only once schedule.health
// has passed; a cycle in between keeps the stored health (no events).
func TestHealthReadWhenDue(t *testing.T) {
	u, sw, pve := labCollectors()
	var due []bool
	probe := &dueProbe{replay: pve, seen: &due}
	s, st := newSched(t, u, sw, probe)
	s.Interval, s.HealthEvery = time.Minute, 3*time.Minute
	base := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	cycleAt := func(at time.Duration) *Cycle {
		t.Helper()
		s.Now = func() time.Time { return base.Add(at) }
		c, err := s.RunCycle(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for i := 0; i < 5; i++ {
		c := cycleAt(time.Duration(i) * time.Minute)
		if i > 0 && len(c.Events) != 0 {
			t.Errorf("cycle %d: events %v", i, kinds(c.Events))
		}
	}
	// Due at 0, then at 3 min (less up to 30 s slack for start jitter).
	if want := []bool{true, false, false, true, false}; fmt.Sprint(due) != fmt.Sprint(want) {
		t.Errorf("health due per cycle = %v, want %v", due, want)
	}
	state, err := st.LoadState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Two running VMs whose guest agent is off say so (decision 0091); the rest is the node's own.
	var unseen, rest int
	for _, h := range state.Health {
		if h.Kind == model.HealthFilesystem && h.Status == model.HealthUnknown {
			unseen++
		} else {
			rest++
		}
	}
	if rest != 21 || unseen != 2 {
		t.Errorf("stored health = %d and %d unseen VMs, want the recording's 21 and 2 kept between reads", rest, unseen)
	}
}

// dueProbe records whether each run was asked to read health, and drops
// the health from its snapshot when it wasn't (like a real collector).
type dueProbe struct {
	*replay
	seen *[]bool
}

func (d *dueProbe) Collect(ctx context.Context) (*collector.Snapshot, error) {
	due := collector.HealthDue(ctx, d.Name())
	*d.seen = append(*d.seen, due)
	s, err := d.replay.Collect(ctx)
	if err == nil && !due {
		s.Health, s.HealthRead = nil, nil
	}
	return s, err
}
