package diff

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// storage carries NAS datasets, shares and volumes with their sizes (decision
// 0046) the way backups are carried: a source that reported them this cycle
// replaces its own; one that ran without reporting any (they're read with
// health) or failed keeps its last; a source no longer configured loses them.
// Sizes raise no events.
func (d *differ) storage(next *State) {
	reported := map[string]bool{}
	for _, a := range d.res.Storage {
		reported[a.Source] = true
		a.DeviceID, a.ReadAt = d.stable(a.DeviceID), d.o.Now
		next.Storage = append(next.Storage, a)
	}
	for _, a := range d.prev.Storage {
		_, ran := d.res.Collectors[a.Source]
		if !reported[a.Source] && (ran || d.o.Failed[a.Source]) {
			next.Storage = append(next.Storage, a)
		}
	}
	slices.SortStableFunc(next.Storage, func(a, b model.StorageArea) int { return strings.Compare(a.Key(), b.Key()) })
}
