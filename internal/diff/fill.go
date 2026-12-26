package diff

import (
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/forecast"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
)

// fullClears: a warning about running full only goes once the date is this
// many times further away than what raised it, so that it doesn't come and go.
const fullClears = 1.5

// fill works out when an item read now will be full (decision 0133), and
// makes it a warning when that is within FullWithin. It only raises: a source's
// own verdict and the "% full" limits stand.
func (d *differ) fill(p, n *HealthItem) {
	today, ok := n.StorageDay(n.ReadAt)
	if !ok {
		return
	}
	days := slices.Clone(d.o.Fill[today.Key()])
	have := map[time.Time]bool{}
	for _, x := range days {
		have[x.Day] = true
	}
	for _, x := range d.history[today.Key()] { // the source's own, for the days nothing was read here
		if !have[x.Day] {
			days = append(days, x)
		}
	}
	switch {
	case d.o.Fill != nil || len(days) > 0:
		n.Full = forecast.Of(append(days, today))
	case p != nil: // the stored days couldn't be read: as it was, or the warning would clear and come back
		n.Full = p.Full
	}
	if n.Full == nil || d.o.FullWithin <= 0 || n.Status.Rank() >= model.HealthWarning.Rank() {
		return
	}
	within := d.o.FullWithin
	if p != nil && slices.ContainsFunc(p.Reasons, health.IsFullIn) {
		within = time.Duration(float64(within) * fullClears)
	}
	if left := n.Full.FullAt.Sub(n.ReadAt); left <= within {
		n.Status = model.HealthWarning
		n.Reasons = append(slices.Clone(n.Reasons), health.FullIn(left))
	}
}

// storageDays gives what the sources remember of earlier days stable device IDs.
func (d *differ) storageDays(next *State) {
	d.history = map[string][]model.StorageDay{}
	for _, x := range d.res.StorageDays {
		id, ok := d.mapping[x.DeviceID]
		if !ok || d.next[id] == nil {
			continue
		}
		x.DeviceID = id
		d.history[x.Key()] = append(d.history[x.Key()], x)
		next.StorageDays = append(next.StorageDays, x)
	}
}
