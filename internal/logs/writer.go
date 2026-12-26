package logs

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Saver is the store's log write.
type Saver interface {
	SaveLogs(ctx context.Context, entries []model.LogEntry) ([]model.LogEntry, error)
	LoadState(ctx context.Context) (*diff.State, error)
}

// Writer is the one way entries reach the store: it puts them on devices,
// saves them in batches and publishes what was saved. Record never blocks
// (the API's audit trail and the syslog listener call it); Save is for
// callers that need to know the entries are stored (the event mirror).
type Writer struct {
	Store   Saver
	Log     *slog.Logger
	Publish func([]model.LogEntry) // saved entries, for the live stream; optional

	ch      chan model.LogEntry
	own     chan model.LogEntry // Rackward's own records: a flood from outside can't crowd them out (decision 0131)
	once    sync.Once
	dropped atomic.Int64

	mu       sync.Mutex
	resolver *Resolver
	resAt    time.Time
}

const (
	writerBuffer = 20000
	ownBuffer    = 2000
	batchMax     = 500
	flushEvery   = time.Second
	resolverTTL  = 30 * time.Second
)

func (w *Writer) init() {
	w.once.Do(func() {
		w.ch = make(chan model.LogEntry, writerBuffer)
		w.own = make(chan model.LogEntry, ownBuffer)
		if w.Log == nil {
			w.Log = slog.Default()
		}
	})
}

// Record queues one entry. When the queue is full (the store is stuck or a
// sender floods), the entry is dropped and counted.
func (w *Writer) Record(e model.LogEntry) {
	w.init()
	if e.ReceivedAt.IsZero() {
		e.ReceivedAt = time.Now().UTC()
	}
	ch := w.ch
	if e.Origin == model.OriginRackward {
		ch = w.own
	}
	select {
	case ch <- e:
	default:
		w.dropped.Add(1)
	}
}

func (w *Writer) resolve(ctx context.Context) *Resolver {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.resolver != nil && time.Since(w.resAt) < resolverTTL {
		return w.resolver
	}
	st, err := w.Store.LoadState(ctx)
	if err != nil {
		if w.resolver == nil {
			return NewResolver(nil)
		}
		return w.resolver
	}
	w.resolver, w.resAt = NewResolver(st), time.Now()
	return w.resolver
}

// Refresh drops the cached device index (after a cycle changed it).
func (w *Writer) Refresh() {
	w.mu.Lock()
	w.resAt = time.Time{}
	w.mu.Unlock()
}

// Save resolves devices, stores entries and publishes the saved ones.
func (w *Writer) Save(ctx context.Context, entries []model.LogEntry) ([]model.LogEntry, error) {
	w.init()
	if len(entries) == 0 {
		return nil, nil
	}
	r := w.resolve(ctx)
	for i := range entries {
		entries[i].DeviceID = r.Device(&entries[i])
	}
	saved, err := w.Store.SaveLogs(ctx, entries)
	if err != nil {
		return nil, err
	}
	if w.Publish != nil && len(saved) > 0 {
		w.Publish(saved)
	}
	return saved, nil
}

// Run saves queued entries until ctx ends, then saves what's left.
func (w *Writer) Run(ctx context.Context) {
	w.init()
	t := time.NewTicker(flushEvery)
	defer t.Stop()
	var batch []model.LogEntry
	flush := func(ctx context.Context) {
		if len(batch) == 0 {
			return
		}
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if _, err := w.Save(sctx, batch); err != nil {
			w.Log.Error("logs: entries not saved", "n", len(batch), "err", err)
		}
		batch = nil
	}
	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case e := <-w.own:
					batch = append(batch, e)
				case e := <-w.ch:
					batch = append(batch, e)
				default:
					flush(context.WithoutCancel(ctx))
					return
				}
			}
		case e := <-w.own:
			batch = append(batch, e)
		case e := <-w.ch:
			batch = append(batch, e)
			if len(batch) >= batchMax {
				flush(ctx)
			}
		case <-t.C:
			flush(ctx)
			if n := w.dropped.Swap(0); n > 0 {
				w.Log.Warn("logs: queue full; entries dropped", "dropped", n)
			}
		}
	}
}

// Name is a device's display name as of the last resolve ("" if unknown).
func (w *Writer) Name(id string) string {
	w.mu.Lock()
	r := w.resolver
	w.mu.Unlock()
	if r == nil {
		return ""
	}
	return r.Name(id)
}
