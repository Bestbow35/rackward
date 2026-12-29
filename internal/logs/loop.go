package logs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/store"
)

// Store is what the loop needs from the database.
type Store interface {
	Saver
	LastMirroredEvent(ctx context.Context) (int64, error)
	EventsAfter(ctx context.Context, id int64, limit int) ([]model.Event, error)
	LatestLog(ctx context.Context, origin, source string) (time.Time, error)
	CountLogs(ctx context.Context, subject string, actions []string, from time.Time) (int, error)
	FailedLogins(ctx context.Context, from time.Time, minN int) ([]store.LoginFailures, error)
	SaveEventsOnce(ctx context.Context, evs []model.Event, quiet time.Duration) ([]model.Event, error)
	Events(ctx context.Context, q store.EventQuery) ([]model.Event, error)
	PruneLogs(ctx context.Context, before time.Time, maxRows int) (int64, error)
}

// Loop keeps the log catalog filled (decision 0021):
//   - every event is copied in as it's saved (and on start, any not yet copied);
//   - sources that can read their own logs (collector.LogReader) are read every Interval;
//   - a port going up and down again and again raises a port_flapping event;
//   - a source that stops answering, or answers again, gets an entry, and after
//     3 scans without an answer a source_failing event (decision 0122);
//   - an address that keeps failing to log in raises a login_failures event;
//   - entries past Retention, or beyond MaxEntries, are pruned hourly.
type Loop struct {
	Store  Store
	Writer *Writer
	// Sources returns the collectors to read logs from (those that implement
	// collector.LogReader are used).
	Sources func(ctx context.Context) ([]collector.Collector, error)
	// Quiet, when set, names the sources that may be unreadable: what they read may be off (decision 0190).
	Quiet      func(ctx context.Context) map[string]bool
	Interval   time.Duration // between source reads (default 1m)
	Timeout    time.Duration // per source read (default 30s)
	Backfill   time.Duration // a source's first read goes back this far (default 24h)
	Retention  time.Duration // default 90 days
	MaxEntries int           // 0 = no cap
	Log        *slog.Logger
	Now        func() time.Time
	// Publish gets the events the loop raises (login_failures, port_flapping,
	// source_failing): live stream,
	// alerts, log.
	Publish func([]model.Event)

	kick    chan struct{}
	ready   chan struct{} // closed after the first discovery cycle: devices exist to put entries on
	readyOn sync.Once
	once    sync.Once
	mu      sync.Mutex
	since   map[string]time.Time // source name → next read starts here
	failing map[string]string    // source name → why its log read fails (logged once)
	runOK   map[string]bool      // collector name → its last discovery run was ok
	fails   map[string]int       // collector name → failed runs in a row
	told    map[string]bool      // collector name → source_failing was raised (filled from the store)
	lastEv  int64
}

// Flapping: this many port up/down entries for one port within flapWindow.
const (
	flapCount  = 6
	flapWindow = 30 * time.Minute
)

func (l *Loop) init() {
	l.once.Do(func() {
		l.kick = make(chan struct{}, 1)
		l.ready = make(chan struct{})
		l.since, l.failing, l.runOK = map[string]time.Time{}, map[string]string{}, map[string]bool{}
		l.fails, l.told = map[string]int{}, map[string]bool{}
		if l.Log == nil {
			l.Log = slog.Default()
		}
		if l.Now == nil {
			l.Now = time.Now
		}
		if l.Interval <= 0 {
			l.Interval = time.Minute
		}
		if l.Timeout <= 0 {
			l.Timeout = 30 * time.Second
		}
		if l.Backfill <= 0 {
			l.Backfill = 24 * time.Hour
		}
		if l.Retention <= 0 {
			l.Retention = 90 * 24 * time.Hour
		}
	})
}

// EventsSaved asks the loop to copy new events now (scheduler.Publish).
func (l *Loop) EventsSaved() {
	l.init()
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// CycleDone notes each source's discovery run: a source that starts failing
// gets an error entry, one that recovers an info entry.
func (l *Loop) CycleDone(runs []store.Run) {
	l.init()
	l.readyOn.Do(func() { close(l.ready) })
	l.mu.Lock()
	defer l.mu.Unlock()
	raised := l.sourceEvents(runs)
	for _, r := range runs {
		if raised[r.Collector] {
			l.runOK[r.Collector] = r.OK
			continue // its event is copied into the log
		}
		was, seen := l.runOK[r.Collector]
		l.runOK[r.Collector] = r.OK
		if seen && was == r.OK || !seen && r.OK {
			continue
		}
		e := model.LogEntry{TS: r.Finished, Origin: model.OriginRackward, Category: model.LogSystem, App: "rackward",
			Source: r.Collector, Subject: "source:" + r.Collector}
		if r.OK {
			e.Action, e.Severity, e.Outcome = "source_ok", model.SevInfo, model.OutcomeSuccess
			e.Message = fmt.Sprintf("Source %s answers again", r.Collector)
		} else {
			e.Action, e.Severity, e.Outcome = "source_failed", model.SevError, model.OutcomeFailure
			e.Message = fmt.Sprintf("Source %s can't be read: %s", r.Collector, r.Error)
		}
		l.Writer.Record(e)
	}
}

// Run works until ctx ends.
func (l *Loop) Run(ctx context.Context) error {
	l.init()
	if id, err := l.Store.LastMirroredEvent(ctx); err == nil {
		l.lastEv = id
	}
	l.mirror(ctx)
	l.prune(ctx)
	read := time.NewTicker(l.Interval)
	defer read.Stop()
	mirror := time.NewTicker(5 * time.Second)
	defer mirror.Stop()
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	logins := time.NewTicker(loginFailEvery)
	defer logins.Stop()
	// The first read waits for the first cycle (or one interval), so its
	// entries land on devices that exist.
	first := time.NewTimer(l.Interval)
	defer first.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.ready:
	case <-first.C:
	}
	l.readSources(ctx)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-l.kick:
			l.mirror(ctx)
		case <-mirror.C:
			l.mirror(ctx)
		case <-read.C:
			l.readSources(ctx)
		case <-prune.C:
			l.prune(ctx)
		case <-logins.C:
			l.loginFailures(ctx)
		}
	}
}

// mirror copies events not yet in the log, oldest first, in pages.
func (l *Loop) mirror(ctx context.Context) {
	for ctx.Err() == nil {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		evs, err := l.Store.EventsAfter(c, l.lastEv, 500)
		cancel()
		if err != nil {
			l.Log.Warn("logs: events not read", "err", err)
			return
		}
		if len(evs) == 0 {
			return
		}
		entries := make([]model.LogEntry, 0, len(evs))
		for _, e := range evs {
			entries = append(entries, FromEvent(e))
		}
		c, cancel = context.WithTimeout(ctx, 10*time.Second)
		saved, err := l.Writer.Save(c, entries)
		cancel()
		if err != nil {
			l.Log.Warn("logs: events not copied", "err", err)
			return
		}
		l.lastEv = evs[len(evs)-1].ID
		l.flapping(ctx, saved)
		if len(evs) < 500 {
			return
		}
	}
}

// flapping raises one event when a port keeps going up and down.
func (l *Loop) flapping(ctx context.Context, saved []model.LogEntry) {
	seen := map[string]bool{}
	for _, e := range saved {
		if e.Action != string(model.EventPortDown) && e.Action != string(model.EventPortUp) || e.Subject == "" || seen[e.Subject] {
			continue
		}
		seen[e.Subject] = true
		from := e.TS.Add(-flapWindow)
		n, err := l.Store.CountLogs(ctx, e.Subject, []string{string(model.EventPortDown), string(model.EventPortUp)}, from)
		if err != nil || n < flapCount {
			continue
		}
		if done, err := l.Store.CountLogs(ctx, e.Subject, []string{"port_flapping"}, from); err != nil || done > 0 {
			continue
		}
		port := e.Subject[strings.LastIndexByte(e.Subject, '/')+1:]
		msg := strings.TrimPrefix(strings.TrimPrefix(e.Message, "Port up: "), "Port down: ")
		if i := strings.Index(msg, " at "); i > 0 {
			msg = msg[:i]
		}
		l.raise(ctx, []model.Event{{TS: e.TS, Kind: model.EventPortFlapping, DeviceID: e.DeviceID, Subject: e.Subject,
			Summary: fmt.Sprintf("Port flapping: %s went up and down %d times in %d minutes", msg, n, int(flapWindow.Minutes())),
			After:   map[string]any{"port": port, "changes": n}}}, flapWindow)
	}
}

// readSources reads every log-capable source at once, each under Timeout.
func (l *Loop) readSources(ctx context.Context) {
	if l.Sources == nil {
		return
	}
	cs, err := l.Sources(ctx)
	if err != nil {
		l.Log.Warn("logs: sources not listed", "err", err)
		return
	}
	var wg sync.WaitGroup
	for _, c := range cs {
		lr, ok := c.(collector.LogReader)
		if !ok {
			continue
		}
		wg.Go(func() {
			_ = safe.Do(l.Log, "reading the log of "+lr.Name(), func() error { l.readSource(ctx, lr); return nil })
		})
	}
	wg.Wait()
}

func (l *Loop) readSource(ctx context.Context, lr collector.LogReader) {
	name, kind := lr.Name(), lr.Kind()
	l.mu.Lock()
	since, ok := l.since[name]
	l.mu.Unlock()
	now := l.Now().UTC()
	if !ok {
		if t, err := l.Store.LatestLog(ctx, kind, name); err == nil && !t.IsZero() {
			since = t
		} else {
			since = now.Add(-l.Backfill)
		}
	}
	if floor := now.Add(-l.Backfill); since.Before(floor) {
		since = floor // after a long stop, don't go further back than a first read
	}
	c, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	// Read a little before the last entry: sources write some entries late.
	raw, err := lr.FetchLogs(c, since.Add(-2*time.Minute))
	var entries []model.LogEntry
	if err == nil {
		entries, err = lr.ParseLogs(raw)
	}
	l.mu.Lock()
	prev := l.failing[name]
	if err != nil {
		l.failing[name] = err.Error()
	} else {
		delete(l.failing, name)
	}
	l.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil && prev != err.Error() {
			l.Log.Warn("logs: source log not read", "source", name, "err", err)
		}
		return
	}
	// A part the credentials can't read stays listed (setup panel) and is logged once.
	if note := strings.TrimSpace(string(raw["_missing.txt"])); note != "" {
		if prev != "missing:"+note {
			l.Log.Info("logs: part of a source's log isn't readable with its credentials", "source", name, "note", note)
		}
		l.mu.Lock()
		l.failing[name] = "missing:" + note
		l.mu.Unlock()
	}
	latest := since
	for i := range entries {
		entries[i].Origin, entries[i].Source = kind, name
		entries[i].ReceivedAt = now
		if entries[i].TS.After(latest) {
			latest = entries[i].TS
		}
	}
	sc, scancel := context.WithTimeout(ctx, 20*time.Second)
	defer scancel()
	if _, err := l.Writer.Save(sc, entries); err != nil {
		l.Log.Warn("logs: source log not saved", "source", name, "err", err)
		return
	}
	l.mu.Lock()
	l.since[name] = latest
	l.mu.Unlock()
}

// ReadErrors lists sources whose log read fails, for the setup panel.
func (l *Loop) ReadErrors() map[string]string {
	l.init()
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]string{}
	for k, v := range l.failing {
		out[k] = v
	}
	return out
}

// Sources that read logs, by name, with the last read time.
func (l *Loop) LastReads() map[string]time.Time {
	l.init()
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]time.Time{}
	for k, v := range l.since {
		out[k] = v
	}
	return out
}

func (l *Loop) prune(ctx context.Context) {
	c, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	n, err := l.Store.PruneLogs(c, l.Now().Add(-l.Retention), l.MaxEntries)
	if err != nil {
		l.Log.Warn("logs: prune failed", "err", err)
		return
	}
	if n > 0 {
		l.Log.Info("logs: pruned", "entries", n)
	}
}
