// Package scheduler runs the collection loop (plan §7): every interval, run
// all collectors in parallel (each under its own timeout), correlate, diff
// against the stored state, write state + events + collector runs in one
// transaction, then publish the events. Cycles never overlap.
// Health (M7) rides on the cycle: a collector reads it when its last read is
// schedule.health old (HealthEvery), and health.Grade applies the thresholds.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/forecast"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Store is what a cycle needs from the database.
type Store interface {
	LoadState(ctx context.Context) (*diff.State, error)
	SaveCycle(ctx context.Context, next *diff.State, events []model.Event, runs []store.Run) ([]model.Event, error)
	StorageDays(ctx context.Context, since time.Time) (map[string][]model.StorageDay, error)
}

// Scheduler runs collection cycles.
type Scheduler struct {
	Collectors []collector.Collector
	// Sources, if set, returns the collectors to run each cycle instead of
	// Collectors (sources added in the UI apply without a restart, 0015).
	Sources   func(ctx context.Context) ([]collector.Collector, error)
	Store     Store
	Interval  time.Duration // between cycle starts
	Timeout   time.Duration // per collector, per cycle
	GoneAfter int           // debounce for device_gone / link_down
	// HealthEvery is how often each collector reads health (disks, pools,
	// storage, backups); 0 = every cycle (rackward cycle). Health is read in
	// the first cycle at or after it's due.
	HealthEvery time.Duration
	// HealthRules are the thresholds health items are graded against.
	HealthRules health.Rules
	Log         *slog.Logger
	// Publish receives each cycle's saved events (SSE, /api/stream). Optional.
	Publish func([]model.Event)
	// Done is called after every saved cycle, events or not, so live views
	// can refresh state that changes without an event (speeds, last seen). Optional.
	Done func(*Cycle)

	Now func() time.Time // for tests; default time.Now

	mu       sync.Mutex           // one cycle at a time
	healthAt map[string]time.Time // collector name → last health read
	meter    meter                // what went through ports since earlier scans
	trigger  chan struct{}
	confirm  atomic.Bool // the next cycle is a person's Scan: repeat it (see Scan)
	// startAgain is how long to wait before each repeat of a start's first
	// cycle while the machine has no network yet (see Run); for tests.
	startAgain []time.Duration
	once       sync.Once
}

// maxScanCycles caps how many cycles one Scan now runs, whatever gone_after_cycles says.
const maxScanCycles = 5

// Cycle is one cycle's outcome.
type Cycle struct {
	Started time.Time
	Took    time.Duration
	Runs    []store.Run
	Events  []model.Event
	Result  *correlate.Result
	Devices int
	Links   int

	noNetwork bool // a source couldn't be read because this machine has no way to its network
}

func (s *Scheduler) init() {
	s.once.Do(func() {
		s.trigger = make(chan struct{}, 1)
		s.healthAt = map[string]time.Time{}
		if s.Log == nil {
			s.Log = slog.Default()
		}
		if s.Now == nil {
			s.Now = time.Now
		}
		if s.startAgain == nil {
			s.startAgain = []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second}
		}
	})
}

// Scan is a person's "Scan now": Trigger, and the cycle it starts is repeated
// GoneAfter times in a row. A device or cable that moved is only taken as gone
// once it's been missing for that many cycles, so a single cycle would still
// show it in its old place next to the new one. Triggers from anywhere else
// (a source saved, an action) stay one cycle.
func (s *Scheduler) Scan() {
	s.init()
	s.confirm.Store(true)
	s.Trigger()
}

// Trigger asks Run for an extra cycle as soon as the current one (if any) ends.
// It can follow the last one by seconds, so what it doesn't see isn't counted
// towards GoneAfter (diff.Options.Early).
func (s *Scheduler) Trigger() {
	s.init()
	select {
	case s.trigger <- struct{}{}:
	default: // one is already queued
	}
}

// Run cycles until ctx is done: one cycle right away, then every Interval.
// Cycles asked for in between don't move that schedule, a person's Scan does.
//
// After a restart of the machine Rackward can be up before the network is, and
// the first cycle then reads nothing. It's repeated after a few seconds
// (startAgain) instead of an Interval later, until a cycle finds the network.
func (s *Scheduler) Run(ctx context.Context) error {
	s.init()
	if len(s.Collectors) == 0 && s.Sources == nil {
		s.Log.Warn("scheduler: no collectors enabled; nothing to discover")
	}
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	early := false // this cycle was asked for ahead of schedule
	starting := s.startAgain
	for {
		cycles := 1
		if s.confirm.Swap(false) {
			cycles, early = min(max(s.GoneAfter, 1), maxScanCycles), false
			t.Reset(s.Interval)
		}
		for range cycles {
			c, err := s.runCycle(ctx, early)
			if err != nil && !errors.Is(err, context.Canceled) {
				s.Log.Error("cycle failed", "err", err)
			}
			if err != nil || !c.noNetwork {
				starting = nil
			}
			if ctx.Err() != nil {
				break
			}
		}
		var again <-chan time.Time
		if len(starting) > 0 {
			s.Log.Info("the network isn't up yet: reading the sources again soon", "in", starting[0])
			again, starting = time.After(starting[0]), starting[1:]
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-again:
			early = true
		case <-t.C:
			early = false
		case <-s.trigger:
			early = true
		}
	}
}

// RunCycle performs one collection cycle and returns what it did.
func (s *Scheduler) RunCycle(ctx context.Context) (*Cycle, error) {
	return s.runCycle(ctx, false)
}

func (s *Scheduler) runCycle(ctx context.Context, early bool) (*Cycle, error) {
	s.init()
	s.mu.Lock()
	defer s.mu.Unlock()

	start := s.Now().UTC()
	c := &Cycle{Started: start}
	cs := s.Collectors
	if s.Sources != nil {
		var err error
		if cs, err = s.Sources(ctx); err != nil {
			return nil, fmt.Errorf("sources: %w", err)
		}
	}
	due := s.healthDue(cs, start)
	results := collector.RunAll(collector.WithHealth(ctx, func(n string) bool { return due[n] }), cs, s.Timeout)
	if err := ctx.Err(); err != nil {
		return nil, err // shutting down: don't record a half-cancelled cycle
	}

	failed := map[string]bool{}
	var snaps []*collector.Snapshot
	for _, r := range results {
		run := store.Run{Collector: r.Collector.Name(), Started: start, Finished: start.Add(r.Took), OK: r.Err == nil}
		if r.Err != nil {
			failed[r.Collector.Name()] = true
			run.Error = r.Err.Error()
			c.noNetwork = c.noNetwork || noNetwork(r.Err)
			s.Log.Error("collector failed", "collector", r.Collector.Name(), "took", r.Took.Round(time.Millisecond), "err", r.Err)
		} else {
			r.Snapshot.CollectedAt = start
			if due[r.Collector.Name()] {
				s.healthAt[r.Collector.Name()] = start
			}
			health.Grade(r.Snapshot.Health, s.HealthRules, start)
			snaps = append(snaps, r.Snapshot)
			run.Counts = map[string]int{
				"devices": len(r.Snapshot.Devices), "interfaces": len(r.Snapshot.Interfaces),
				"neighbors": len(r.Snapshot.Neighbors), "fdb": len(r.Snapshot.FDB), "guests": len(r.Snapshot.Guests),
				"warnings": len(r.Snapshot.Warnings),
			}
			if len(r.Snapshot.HealthRead) > 0 {
				run.Counts["health"] = len(r.Snapshot.Health)
			}
			for _, w := range r.Snapshot.Warnings {
				s.Log.Warn(w, "collector", r.Collector.Name())
			}
		}
		c.Runs = append(c.Runs, run)
	}

	prev, err := s.Store.LoadState(ctx)
	if err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	s.meter.since(snaps, start)
	// What the user added by hand (M8) joins the cycle from the stored state.
	c.Result = correlate.CorrelateWith(snaps, diff.ManualInput(prev))
	next, events := diff.Diff(prev, c.Result, diff.Options{Now: start, GoneAfter: s.GoneAfter, Failed: failed, Early: early,
		BackupMaxAge: s.HealthRules.BackupMaxAge, Fill: s.fill(ctx, c.Result, start), FullWithin: s.HealthRules.FullWarn()})
	saved, err := s.Store.SaveCycle(ctx, next, events, c.Runs)
	if err != nil {
		return nil, fmt.Errorf("save cycle: %w", err)
	}
	c.Events, c.Took = saved, s.Now().Sub(start)
	for _, d := range next.Devices {
		if d.Present {
			c.Devices++
		}
	}
	for _, l := range next.Links {
		if l.Status == diff.LinkUp {
			c.Links++
		}
	}
	for _, e := range saved {
		s.Log.Info("event", "kind", e.Kind, "summary", e.Summary)
	}
	s.Log.Info("cycle done", "took", c.Took.Round(time.Millisecond), "collectors", len(results),
		"failed", len(failed), "devices", c.Devices, "links", c.Links, "events", len(saved))
	if s.Publish != nil && len(saved) > 0 {
		s.Publish(saved)
	}
	if s.Done != nil {
		s.Done(c)
	}
	return c, nil
}

// noNetwork says whether a read failed the way it does while the machine has no
// network: no way to the address, or no answer about its name. A name that
// doesn't exist is an answer.
func noNetwork(err error) bool {
	var dns *net.DNSError
	return errors.Is(err, syscall.ENETUNREACH) || (errors.As(err, &dns) && !dns.IsNotFound)
}

// fill is how full everything was lately (decision 0133), read only when
// something's health was. When it can't be, the forecasts stay as they were.
func (s *Scheduler) fill(ctx context.Context, res *correlate.Result, now time.Time) map[string][]model.StorageDay {
	if len(res.HealthRead) == 0 {
		return nil
	}
	days, err := s.Store.StorageDays(ctx, now.Add(-forecast.Window))
	if err != nil {
		s.Log.Warn("how full storages were can't be read: forecasts stay as they were", "err", err)
		return nil
	}
	return days
}

// healthDue says which collectors read health this cycle: those whose last
// read is HealthEvery old, less a little slack (cycle start times jitter).
func (s *Scheduler) healthDue(cs []collector.Collector, now time.Time) map[string]bool {
	slack := min(30*time.Second, s.Interval/2)
	due := map[string]bool{}
	for _, c := range cs {
		last, ok := s.healthAt[c.Name()]
		if s.HealthEvery <= 0 || !ok || now.Sub(last) >= s.HealthEvery-slack {
			due[c.Name()] = true
		}
	}
	return due
}
