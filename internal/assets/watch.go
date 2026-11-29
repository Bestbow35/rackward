package assets

import (
	"context"
	"log/slog"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// SettingWindow is the setting that holds the warning window in days.
const SettingWindow = "assets.warranty_days"

// WatchStore is what Watch reads and writes.
type WatchStore interface {
	Assets(ctx context.Context) ([]store.Asset, error)
	Setting(ctx context.Context, key string) (string, bool, error)
	SaveWarrantyEvents(ctx context.Context, marks []store.WarrantyMark) ([]model.Event, error)
}

// Watch announces warranties (warranty_ending): at start, every Every (an
// hour by default) and soon after Trigger (an asset was saved).
type Watch struct {
	Store   WatchStore
	Every   time.Duration
	Publish func([]model.Event) // the saved events: live stream, alerts, log
	Log     *slog.Logger
	Now     func() time.Time

	kick chan struct{}
}

func (w *Watch) init() {
	if w.kick == nil {
		w.kick = make(chan struct{}, 1)
	}
}

// Trigger asks for a check soon.
func (w *Watch) Trigger() {
	if w == nil {
		return
	}
	w.init()
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// Check raises the events that are due now and publishes them.
func (w *Watch) Check(ctx context.Context) ([]model.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	list, err := w.Store.Assets(ctx)
	if err != nil {
		return nil, err
	}
	window := DefaultWarrantyDays
	if v, ok, err := w.Store.Setting(ctx, SettingWindow); err != nil {
		return nil, err
	} else if ok {
		window = Window(v)
	}
	evs, err := w.Store.SaveWarrantyEvents(ctx, Due(list, now, window))
	if err != nil {
		return nil, err
	}
	if len(evs) > 0 && w.Publish != nil {
		w.Publish(evs)
	}
	return evs, nil
}

// Run checks until ctx ends.
func (w *Watch) Run(ctx context.Context) error {
	w.init()
	every := w.Every
	if every <= 0 {
		every = time.Hour
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if _, err := w.Check(ctx); err != nil && ctx.Err() == nil && w.Log != nil {
			w.Log.Warn("assets: warranty check", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		case <-w.kick:
			// a burst of saves is one check
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
	}
}
