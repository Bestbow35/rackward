package diff

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// blockers carries what CrowdSec blocks like routers (decision 0211). Its
// blocklists are counted less often: the last count stays until the next.
func (d *differ) blockers(next *State) {
	for _, b := range d.res.Blockers {
		if b.DeviceID = d.stable(b.DeviceID); d.next[b.DeviceID] == nil {
			b.DeviceID = ""
		}
		if b.Lists == nil {
			if i := slices.IndexFunc(d.prev.Blockers, func(p model.Blocker) bool { return p.Source == b.Source }); i >= 0 {
				b.Lists = d.prev.Blockers[i].Lists
			}
		}
		next.Blockers = append(next.Blockers, b)
	}
	next.Blockers = carry(next.Blockers, d.prev.Blockers, func(b *model.Blocker) string { return b.Source }, d.failedKeeps)
	slices.SortStableFunc(next.Blockers, func(a, b model.Blocker) int { return strings.Compare(a.Source, b.Source) })
}
