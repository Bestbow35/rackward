package widgets

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/store"
)

// Read pacing (decision 0065).
const (
	InFlight = 8               // widgets read at once
	IdleRead = 5 * time.Minute // while no browser has Home open
	// watchFor: a page that said it's open counts as open this long.
	watchFor = 2 * time.Minute
)

// Entry is a widget's last read, kept in memory only.
type Entry struct {
	Values []Value   `json:"values"`
	At     time.Time `json:"at"`    // the last good read
	Stale  bool      `json:"stale"` // the last read failed: these are older values
	Error  string    `json:"error,omitempty"`
	Tried  time.Time `json:"-"`
}

// LoopStore lists the widgets to read.
type LoopStore interface {
	HomeWidgets(ctx context.Context) ([]store.HomeWidget, error)
}

// Reader reads one widget (Manager.Read).
type Reader interface {
	Read(ctx context.Context, w store.HomeWidget) ([]Value, error)
}

// Loop reads due widgets and keeps their values.
type Loop struct {
	Store  LoopStore
	Reader Reader
	Config func(w store.HomeWidget) Config // for rendering what's published
	// Publish sends changed widgets to open pages (SSE).
	Publish func([]Rendered)
	Tick    time.Duration // how often due widgets are looked for (default 5 s)
	Log     *slog.Logger
	Now     func() time.Time

	mu      sync.Mutex
	vals    map[int64]*Entry
	watch   atomic.Int64 // unix nanos of the last "Home is open"
	trigger chan struct{}
	once    sync.Once
}

func (l *Loop) init() {
	l.once.Do(func() {
		l.trigger = make(chan struct{}, 1)
		l.vals = map[int64]*Entry{}
		if l.Now == nil {
			l.Now = time.Now
		}
		if l.Tick <= 0 {
			l.Tick = 5 * time.Second
		}
		if l.Log == nil {
			l.Log = slog.Default()
		}
	})
}

// Trigger reads every widget now.
func (l *Loop) Trigger() {
	l.init()
	l.mu.Lock()
	for _, e := range l.vals {
		e.Tried = time.Time{}
	}
	l.mu.Unlock()
	select {
	case l.trigger <- struct{}{}:
	default:
	}
}

// Watching says a browser has Home open. After a quiet spell every widget is
// read now, so the page doesn't show 5-minute-old numbers.
func (l *Loop) Watching() {
	l.init()
	now := l.Now()
	prev := l.watch.Swap(now.UnixNano())
	if now.Sub(time.Unix(0, prev)) > watchFor {
		l.Trigger()
	}
}

func (l *Loop) watching(now time.Time) bool {
	return now.Sub(time.Unix(0, l.watch.Load())) <= watchFor
}

// Values returns a copy of every widget's last read.
func (l *Loop) Values() map[int64]Entry {
	l.init()
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[int64]Entry, len(l.vals))
	for id, e := range l.vals {
		out[id] = *e
	}
	return out
}

// Run reads until ctx ends.
func (l *Loop) Run(ctx context.Context) error {
	l.init()
	t := time.NewTicker(l.Tick)
	defer t.Stop()
	for {
		l.Round(ctx)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		case <-l.trigger:
		}
	}
}

// due says whether a widget should be read now.
func (l *Loop) due(w store.HomeWidget, e *Entry, now time.Time) bool {
	if e == nil || e.Tried.IsZero() {
		return true
	}
	every := time.Duration(max(w.Interval, store.MinWidgetInterval)) * time.Second
	if !l.watching(now) {
		every = max(every, IdleRead)
	}
	return now.Sub(e.Tried) >= every
}

// Round reads every due widget, InFlight at once, ReadTimeout each.
func (l *Loop) Round(ctx context.Context) {
	l.init()
	ws, err := l.Store.HomeWidgets(ctx)
	if err != nil {
		l.Log.Warn("widgets: list", "err", err)
		return
	}
	now := l.Now()
	keep := map[int64]bool{}
	var todo []store.HomeWidget
	l.mu.Lock()
	for _, w := range ws {
		keep[w.ID] = true
		if l.due(w, l.vals[w.ID], now) {
			todo = append(todo, w)
			if l.vals[w.ID] == nil {
				l.vals[w.ID] = &Entry{}
			}
			l.vals[w.ID].Tried = now
		}
	}
	for id := range l.vals {
		if !keep[id] {
			delete(l.vals, id)
		}
	}
	l.mu.Unlock()
	if len(todo) == 0 {
		return
	}
	sem := make(chan struct{}, InFlight)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var changed []Rendered
	for _, w := range todo {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			rctx, cancel := context.WithTimeout(ctx, ReadTimeout)
			defer cancel()
			var vals []Value
			err := safe.Do(l.Log, "reading the widget "+w.Slug, func() (err error) {
				vals, err = l.Reader.Read(rctx, w)
				return err
			})
			r, ok := l.record(w, vals, err)
			if ok {
				mu.Lock()
				changed = append(changed, r)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(changed) > 0 && l.Publish != nil {
		l.Publish(changed)
	}
}

// record keeps a read: good values replace the last ones; a failure keeps
// them, marked stale with the error. ok: what the page shows changed.
func (l *Loop) record(w store.HomeWidget, vals []Value, err error) (Rendered, bool) {
	l.mu.Lock()
	e := l.vals[w.ID]
	if e == nil {
		e = &Entry{}
		l.vals[w.ID] = e
	}
	before := *e
	if err != nil {
		e.Error, e.Stale = err.Error(), true
	} else {
		e.Values, e.At, e.Stale, e.Error = vals, l.Now(), false, ""
	}
	cur := *e
	l.mu.Unlock()
	if err != nil {
		l.Log.Debug("widget read failed", "widget", w.ID, "slug", w.Slug, "err", err)
	}
	changed := before.Stale != cur.Stale || before.Error != cur.Error || !sameValues(before.Values, cur.Values)
	if !changed || l.Config == nil {
		return Rendered{}, false
	}
	return Render(l.Config(w), &cur), true
}

func sameValues(a, b []Value) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Key != b[i].Key || a[i].Error != b[i].Error || !sameAny(a[i].Value, b[i].Value) {
			return false
		}
	}
	return true
}

func sameAny(a, b any) bool {
	switch x := a.(type) {
	case []Item:
		y, ok := b.([]Item)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i].Title != y[i].Title || x[i].Sub != y[i].Sub || (x[i].Progress == nil) != (y[i].Progress == nil) ||
				(x[i].Progress != nil && *x[i].Progress != *y[i].Progress) || x[i].Date != y[i].Date ||
				x[i].Link != y[i].Link || x[i].Tone != y[i].Tone || x[i].Done != y[i].Done {
				return false
			}
		}
		return true
	case Weather, Table:
		return reflect.DeepEqual(a, b) // both hold lists: == would panic
	}
	return a == b
}
