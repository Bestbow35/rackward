package diff

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// UsageState is what a machine used when it was last read (decision 0156).
type UsageState struct {
	model.Usage           // DeviceID = stable device ID
	ReadAt      time.Time `json:"read_at"`
	// Started is when it last started, worked out from how long it runs.
	Started *time.Time `json:"started,omitempty"`
}

// sameStart: two start times this close to each other are the same start (a
// source counts whole seconds, and its answer takes a moment).
const sameStart = 2 * time.Minute

// usage carries what machines use like power: a source that answered replaces
// its own, one that failed keeps its last (marked by ReadAt), one no longer
// configured loses them, and a machine that left the inventory goes with it.
// No events: it changes every time.
func (d *differ) usage(next *State) {
	seen := map[string]bool{}
	was := map[string]*time.Time{}
	for i := range d.prev.Usage {
		was[d.prev.Usage[i].Key()] = d.prev.Usage[i].Started
	}
	for _, u := range d.res.Usage {
		u.DeviceID = d.stable(u.DeviceID)
		if d.next[u.DeviceID] == nil || seen[u.Key()] {
			continue
		}
		seen[u.Key()] = true
		n := UsageState{Usage: u, ReadAt: d.o.Now}
		if u.UptimeS > 0 {
			t := d.o.Now.Add(-time.Duration(u.UptimeS * float64(time.Second))).UTC().Truncate(time.Second)
			if p := was[u.Key()]; p != nil && t.Sub(*p).Abs() < sameStart {
				t = *p
			}
			n.Started = &t
		}
		next.Usage = append(next.Usage, n)
	}
	for _, u := range d.prev.Usage {
		if seen[u.Key()] || !d.o.Failed[u.Source] || d.next[u.DeviceID] == nil {
			continue
		}
		seen[u.Key()] = true
		next.Usage = append(next.Usage, u)
	}
	slices.SortStableFunc(next.Usage, func(a, b UsageState) int { return strings.Compare(a.Key(), b.Key()) })
}

// UsageByDevice is one answer per machine. When several sources read it, the
// system's own figures come first and the machine it runs on fills in the
// rest: a VM's memory seen from outside counts what the VM only caches. For a
// container it's the other way round: inside, it is told its host's. A
// reading is only filled in from one that isn't older than usageTogether, so a
// source that stopped answering doesn't mix its past with another's present.
func (s *State) UsageByDevice() map[string]UsageState {
	boxed := map[string]bool{}
	for i := range s.Devices {
		if d := &s.Devices[i]; d.GuestKind == model.GuestLXC || d.GuestKind == model.GuestContainer {
			boxed[d.ID] = true
		}
	}
	by := map[string][]UsageState{}
	for _, u := range s.Usage {
		by[u.DeviceID] = append(by[u.DeviceID], u)
	}
	out := make(map[string]UsageState, len(by))
	for id, list := range by {
		newest := slices.MaxFunc(list, func(a, b UsageState) int { return a.ReadAt.Compare(b.ReadAt) }).ReadAt
		list = slices.DeleteFunc(list, func(u UsageState) bool { return newest.Sub(u.ReadAt) > usageTogether })
		slices.SortStableFunc(list, func(a, b UsageState) int {
			switch {
			case a.Outside == b.Outside:
				return strings.Compare(a.Source, b.Source)
			case a.Outside != boxed[id]:
				return 1
			}
			return -1
		})
		if boxed[id] {
			for i := range list {
				if !list[i].Outside {
					list[i].Load1 = nil // its host's
				}
			}
		}
		u := list[0]
		for _, x := range list[1:] {
			u.CPUPct, u.CPUs = cmp.Or(u.CPUPct, x.CPUPct), cmp.Or(u.CPUs, x.CPUs)
			u.Load1, u.Started = cmp.Or(u.Load1, x.Load1), cmp.Or(u.Started, x.Started)
			if u.MemUsedPct() == nil && x.MemUsedPct() != nil {
				u.MemUsed, u.MemTotal, u.MemPct = x.MemUsed, cmp.Or(x.MemTotal, u.MemTotal), x.MemPct
				u.Outside = x.Outside
			}
			u.MemTotal = cmp.Or(u.MemTotal, x.MemTotal)
		}
		out[id] = u
	}
	return out
}

// usageTogether: readings this close to each other are of the same moment.
const usageTogether = 10 * time.Minute
