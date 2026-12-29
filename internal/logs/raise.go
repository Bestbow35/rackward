package logs

import (
	"context"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// sourceFailCount: a source that couldn't be read in this many scans in a row
// raises source_failing (decision 0122). One or two are a restart or a blip.
const sourceFailCount = 3

// raise saves events (each at most once per quiet) and passes them on.
func (l *Loop) raise(ctx context.Context, evs []model.Event, quiet time.Duration) {
	saved, err := l.Store.SaveEventsOnce(ctx, evs, quiet)
	if err != nil {
		if ctx.Err() == nil {
			l.Log.Warn("logs: event not saved", "err", err)
		}
		return
	}
	if len(saved) > 0 && l.Publish != nil {
		l.Publish(saved)
	}
}

// sourceEvents counts each source's failed scans in a row and raises
// source_failing and source_answers. It returns the sources it raised one for.
// Called with mu held.
func (l *Loop) sourceEvents(runs []store.Run) map[string]bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raised := map[string]bool{}
	var evs []model.Event
	var quiet map[string]bool // asked once, and only when something fails
	for _, r := range runs {
		if r.OK {
			l.fails[r.Collector] = 0
		} else {
			l.fails[r.Collector]++
		}
		if !r.OK && l.fails[r.Collector] < sourceFailCount {
			continue
		}
		if r.OK == !l.toldFailing(ctx, r.Collector) {
			continue // fine and nobody was told otherwise, or failing and told
		}
		if !r.OK && l.Quiet != nil {
			if quiet == nil {
				quiet = l.Quiet(ctx)
			}
			if quiet[r.Collector] {
				continue // told later, if it is said that it may not be off after all
			}
		}
		e := model.Event{TS: r.Finished, Subject: "source:" + r.Collector, After: map[string]any{"source": r.Collector}}
		if r.OK {
			e.Kind, e.Summary = model.EventSourceAnswers, fmt.Sprintf("Rackward can read %s again", r.Collector)
		} else {
			e.Kind = model.EventSourceFailing
			e.Summary = fmt.Sprintf("Rackward can't read %s: %s", r.Collector, r.Error)
			e.After["error"] = r.Error
		}
		l.told[r.Collector] = !r.OK
		raised[r.Collector] = true
		evs = append(evs, e)
	}
	if len(evs) > 0 {
		l.raise(ctx, evs, 0)
	}
	return raised
}

// toldFailing: the last event about the source says that it fails. Read from
// the store once, so a restart doesn't tell it again.
func (l *Loop) toldFailing(ctx context.Context, name string) bool {
	if v, ok := l.told[name]; ok {
		return v
	}
	evs, err := l.Store.Events(ctx, store.EventQuery{Subject: "source:" + name, Limit: 1,
		Kinds: []string{string(model.EventSourceFailing), string(model.EventSourceAnswers)}})
	if err != nil {
		l.Log.Warn("logs: source events not read", "err", err)
		return false
	}
	l.told[name] = len(evs) > 0 && evs[0].Kind == model.EventSourceFailing
	return l.told[name]
}
