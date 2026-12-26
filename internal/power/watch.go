package power

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/safe"
)

// WatchTimeout bounds one source's watch read.
const WatchTimeout = 5 * time.Second

// quietFor: a source with nothing to watch (an SNMP switch) is asked again
// only after this long.
const quietFor = 10 * time.Minute

// Watch asks every UPS source every Every whether its UPSes' state changed
// (on battery, battery low) and starts a collection cycle when one did, so a
// power cut is recorded within seconds instead of at the next 5-minute
// cycle (decision 0036). It never writes anything itself: the cycle reads
// the UPS fully and diff raises ups_on_battery.
type Watch struct {
	Sources func(ctx context.Context) ([]collector.Collector, error)
	Every   time.Duration
	Trigger func()
	Log     *slog.Logger

	mu    sync.Mutex
	last  map[string]string
	quiet map[string]time.Time
}

// Run watches until ctx is done.
func (w *Watch) Run(ctx context.Context) error {
	if w.Every <= 0 || w.Sources == nil || w.Trigger == nil {
		return nil
	}
	if w.Log == nil {
		w.Log = slog.Default()
	}
	t := time.NewTicker(w.Every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if w.Round(ctx) {
				w.Trigger()
			}
		}
	}
}

// Round asks each source once and reports whether any changed.
func (w *Watch) Round(ctx context.Context) bool {
	srcs, err := w.Sources(ctx)
	if err != nil {
		return false
	}
	if w.Log == nil {
		w.Log = slog.Default()
	}
	w.mu.Lock()
	if w.last == nil {
		w.last, w.quiet = map[string]string{}, map[string]time.Time{}
	}
	w.mu.Unlock()
	var wg sync.WaitGroup
	changed := false
	now := time.Now()
	for _, c := range srcs {
		pw, ok := c.(collector.PowerWatcher)
		if !ok {
			continue
		}
		w.mu.Lock()
		skip := now.Before(w.quiet[c.Name()])
		w.mu.Unlock()
		if skip {
			continue
		}
		wg.Go(func() {
			cctx, cancel := context.WithTimeout(ctx, WatchTimeout)
			defer cancel()
			var fp string
			err := safe.Do(w.Log, "asking "+c.Name(), func() (err error) {
				fp, err = pw.WatchPower(cctx)
				return err
			})
			if err != nil {
				w.Log.Debug("ups watch", "source", c.Name(), "err", err)
				return // unreachable now: the cycle reports it
			}
			w.mu.Lock()
			defer w.mu.Unlock()
			if fp == "" {
				w.quiet[c.Name()] = now.Add(quietFor)
			}
			prev, seen := w.last[c.Name()]
			w.last[c.Name()] = fp
			if seen && prev != fp {
				w.Log.Info("ups state changed: scanning now", "source", c.Name())
				changed = true
			}
		})
	}
	wg.Wait()
	return changed
}
