package media

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Store is what the media loop needs from the database.
type Store interface {
	LoadState(ctx context.Context) (*diff.State, error)
	Services(ctx context.Context) ([]store.Service, error)
	LoadMedia(ctx context.Context) (*store.MediaState, error)
	SaveMedia(ctx context.Context, st *store.MediaState, events []model.Event) ([]model.Event, error)
	MediaSettings(ctx context.Context) (store.MediaSettings, error)
}

// RoundTimeout bounds one whole round (every app, both phases).
const RoundTimeout = 2 * time.Minute

// Loop reads the media apps every Interval and saves the pipeline.
type Loop struct {
	// Sources returns the apps to read this round (config + UI-added, from the
	// Catalog), so added or edited apps are picked up without a restart.
	Sources  func(ctx context.Context) ([]*Source, error)
	Timeout  time.Duration // per request
	Requests int           // newest requests to follow
	Store    Store
	Interval time.Duration
	Options  Options
	Log      *slog.Logger
	// Publish receives each round's saved events (SSE, alerts). Optional.
	Publish func([]model.Event)
	// Done is called after every saved round. Optional.
	Done func(*store.MediaState)

	once    sync.Once
	trigger chan struct{}
	// refresh: read every library at the next round. libDue: when each app's
	// library is read next (RunRound only).
	refresh atomic.Bool
	libDue  map[string]time.Time

	// While someone looks at the Media page, rounds come every LiveEvery
	// (decision 0121). viewed: when it was last asked for (Unix ns). wake: work
	// out the next round again. started, took, counted, quick: the last round,
	// the last regular one, and which kind this one is (Run and RunRound only).
	viewed  atomic.Int64
	wake    chan struct{}
	started time.Time
	took    time.Duration
	counted time.Time
	quick   bool
}

// LiveEvery is the time between rounds while someone looks at the Media page.
const LiveEvery = 15 * time.Second

// Viewed: someone looks at the Media page now. It says so again after every
// round, so when they leave, rounds go back to the Interval by themselves.
func (l *Loop) Viewed() {
	l.init()
	l.viewed.Store(time.Now().UnixNano())
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// next is when the next round starts: an Interval after the last regular one,
// or sooner while someone looks. Apps that take long to answer get more rest.
func (l *Loop) next(now time.Time) time.Time {
	due := l.counted.Add(l.Interval)
	live := max(LiveEvery, 5*l.took)
	if v := l.viewed.Load(); v == 0 || now.Sub(time.Unix(0, v)) > 3*live {
		return due
	}
	if at := l.started.Add(live); at.Before(due) {
		return at
	}
	return due
}

// libraryRetry: how soon a failed library read is tried again.
const libraryRetry = 5 * time.Minute

func (l *Loop) init() {
	l.once.Do(func() {
		l.trigger, l.wake = make(chan struct{}, 1), make(chan struct{}, 1)
		if l.Log == nil {
			l.Log = slog.Default()
		}
	})
}

// Trigger asks for a round now (an app was added or edited, or the user asked
// to read the libraries again), libraries included.
func (l *Loop) Trigger() {
	l.init()
	l.refresh.Store(true)
	select {
	case l.trigger <- struct{}{}:
	default:
	}
}

// Run reads right away, then every Interval (sooner while someone looks), until ctx is done.
func (l *Loop) Run(ctx context.Context) error {
	l.init()
	for {
		l.started = time.Now()
		if _, _, err := l.RunRound(ctx); err != nil && !errors.Is(err, context.Canceled) {
			l.Log.Error("media round failed", "err", err)
		}
		l.took = time.Since(l.started)
		if err := l.wait(ctx); err != nil {
			return err
		}
	}
}

// wait returns when the next round is due, or has been asked for.
func (l *Loop) wait(ctx context.Context) error {
	for {
		now := time.Now()
		t := time.NewTimer(l.next(now).Sub(now))
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
			return nil
		case <-l.trigger:
			t.Stop()
			return nil
		case <-l.wake: // someone looks: sooner, perhaps
			t.Stop()
		}
	}
}

// RunRound reads every app once, builds the pipeline and saves it.
func (l *Loop) RunRound(ctx context.Context) (*store.MediaState, []model.Event, error) {
	l.init()
	start := time.Now()
	if l.quick = !l.refresh.Load() && start.Before(l.counted.Add(l.Interval)); !l.quick {
		l.counted = start
	}
	srcs, err := l.Sources(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(srcs) == 0 {
		prev, err := l.Store.LoadMedia(ctx)
		if err != nil || len(prev.Apps) == 0 {
			return nil, nil, err // nothing configured, nothing stored: nothing to do
		}
	}
	f, err := NewFetcher(srcs, l.Timeout, l.Requests, l.Log)
	if err != nil {
		return nil, nil, err
	}
	f.Library = l.dueLibraries(ctx, srcs, start)
	rctx, cancel := context.WithTimeout(ctx, RoundTimeout)
	defer cancel()
	raw, err := f.Fetch(rctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err() // shutting down: record nothing
		}
		return nil, nil, fmt.Errorf("read media apps: %w", err)
	}
	snap, err := Parse(raw)
	if err != nil {
		return nil, nil, err
	}
	st, evs, err := l.Save(ctx, snap, start)
	if err == nil {
		l.readLibraries(ctx, snap, start)
	}
	return st, evs, err
}

// dueLibraries names the apps whose library is read this round: all of them
// after a Trigger, else those whose time has come. None when switched off.
func (l *Loop) dueLibraries(ctx context.Context, srcs []*Source, now time.Time) map[string]bool {
	refresh := l.refresh.Swap(false)
	set, err := l.Store.MediaSettings(ctx)
	if err != nil {
		l.Log.Warn("media: settings not read; libraries skipped this round", "err", err)
		return nil
	}
	if set.LibraryOff {
		l.libDue = nil // switched on again: read at once
		return nil
	}
	out := map[string]bool{}
	for _, s := range srcs {
		if hasLibrary(s.Kind) && (refresh || !now.Before(l.libDue[s.Name])) {
			out[s.Name] = true
		}
	}
	return out
}

// readLibraries schedules the next read of each library just attempted. An app
// that was down wasn't attempted: it stays due.
func (l *Loop) readLibraries(ctx context.Context, snap *Snapshot, start time.Time) {
	if len(snap.Libraries) == 0 {
		return
	}
	set, err := l.Store.MediaSettings(ctx)
	if err != nil {
		return
	}
	if l.libDue == nil {
		l.libDue = map[string]time.Time{}
	}
	every := time.Duration(set.LibraryMinutes) * time.Minute
	for _, lib := range snap.Libraries {
		wait := every
		if lib.Error != "" {
			wait = min(every, libraryRetry)
			l.Log.Warn("media: library not read", "app", lib.App, "err", lib.Error)
		}
		l.libDue[lib.App] = start.Add(wait)
	}
}

// Save builds the next state from a snapshot and stores it.
func (l *Loop) Save(ctx context.Context, snap *Snapshot, start time.Time) (*store.MediaState, []model.Event, error) {
	prev, err := l.Store.LoadMedia(ctx)
	if err != nil {
		return nil, nil, err
	}
	inv, err := l.Store.LoadState(ctx)
	if err != nil {
		return nil, nil, err
	}
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return nil, nil, err
	}
	o := l.Options
	o.Quick = l.quick
	next, events := Build(snap, prev, Inventory{State: inv, Services: svcs}, o)
	saved, err := l.Store.SaveMedia(ctx, next, events)
	if err != nil {
		return nil, nil, fmt.Errorf("save media: %w", err)
	}
	down, stuck := 0, 0
	for _, a := range next.Apps {
		if a.Status == "down" {
			down++
		}
	}
	for _, r := range next.Requests {
		if r.Stuck {
			stuck++
		}
	}
	for _, e := range saved {
		l.Log.Info("event", "kind", e.Kind, "summary", e.Summary)
	}
	l.Log.Debug("media round", "apps", len(next.Apps), "down", down, "requests", len(next.Requests), "stuck", stuck,
		"events", len(saved), "took", time.Since(start).Round(time.Millisecond))
	if l.Publish != nil && len(saved) > 0 {
		l.Publish(saved)
	}
	if l.Done != nil {
		l.Done(next)
	}
	return next, saved, nil
}
