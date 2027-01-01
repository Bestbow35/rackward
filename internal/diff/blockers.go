package diff

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// blockers carries what CrowdSec blocks like routers (decision 0211), and
// marks what is the user's own. Its blocklists are counted less often: the
// last count stays until the next.
func (d *differ) blockers(next *State) {
	whose := BlockedOwner(next)
	for _, b := range d.res.Blockers {
		if b.DeviceID = d.stable(b.DeviceID); d.next[b.DeviceID] == nil {
			b.DeviceID = ""
		}
		was := d.prevBlocker(b.Source)
		if b.Lists == nil && was != nil {
			b.Lists = was.Lists
		}
		b.Blocked = slices.Clone(b.Blocked)
		at := map[string]bool{}
		for i := range b.Blocked {
			x := &b.Blocked[i]
			at[x.Value] = true
			ids, wan := whose(x)
			x.Own = x.Private() || wan || len(ids) > 0 || ownBefore(was, x.Value)
		}
		// Beyond MaxBlocked the older ones are cut off, which doesn't let them in.
		if was != nil && b.Total > len(b.Blocked) {
			for _, x := range was.Blocked {
				if x.Own && !at[x.Value] && x.Until.After(d.o.Now) {
					b.Blocked = append(b.Blocked, x)
				}
			}
		}
		next.Blockers = append(next.Blockers, b)
	}
	next.Blockers = carry(next.Blockers, d.prev.Blockers, func(b *model.Blocker) string { return b.Source }, d.failedKeeps)
	slices.SortStableFunc(next.Blockers, func(a, b model.Blocker) int { return strings.Compare(a.Source, b.Source) })
}

func (d *differ) prevBlocker(source string) *model.Blocker {
	for i := range d.prev.Blockers {
		if d.prev.Blockers[i].Source == source {
			return &d.prev.Blockers[i]
		}
	}
	return nil
}

func ownBefore(b *model.Blocker, value string) bool {
	return b != nil && slices.ContainsFunc(b.Blocked, func(x model.Blocked) bool { return x.Own && x.Value == value })
}

// BlockedSubject is the subject of events about a blocked address.
func BlockedSubject(value string) string { return "blocked:" + value }

// ownBlocked says when one of the user's own addresses is blocked, also at the
// first read (a problem, not inventory), and when it no longer is. A source
// that failed keeps its blocks; one that was removed says nothing.
func (d *differ) ownBlocked(next *State) {
	whose := BlockedOwner(next)
	describe := func(x *model.Blocked) (string, string) {
		ids, wan := whose(x)
		switch {
		case len(ids) > 3:
			return fmt.Sprintf("%s, %s and %d more (%s)", d.nameOf(ids[0]), d.nameOf(ids[1]), len(ids)-2, x.Value), ids[0]
		case len(ids) > 0:
			names := make([]string, len(ids))
			for i, id := range ids {
				names[i] = d.nameOf(id)
			}
			return joinNames(names) + " (" + x.Value + ")", ids[0]
		case wan:
			return "your own internet address (" + x.Value + ")", ""
		}
		return x.Value + " in your network", ""
	}
	for i := range next.Blockers {
		b := &next.Blockers[i]
		was := d.prevBlocker(b.Source)
		for j := range b.Blocked {
			x := &b.Blocked[j]
			if !x.Own || ownBefore(was, x.Value) {
				continue
			}
			who, id := describe(x)
			why := x.Scenario
			if x.ByHand {
				why = "by hand"
			}
			s := "CrowdSec blocks " + who + " for another " + roughly(x.Until.Sub(d.o.Now))
			if why != "" {
				s += ": " + why
			}
			d.emit(model.Event{Kind: model.EventOwnBlocked, DeviceID: id, Subject: BlockedSubject(x.Value), Summary: s,
				After: map[string]any{"address": x.Value, "source": b.Source, "until": x.Until}})
		}
		if was == nil {
			continue
		}
		for j := range was.Blocked {
			x := &was.Blocked[j]
			if x.Own && !ownBefore(b, x.Value) {
				who, id := describe(x)
				d.emit(model.Event{Kind: model.EventOwnUnblocked, DeviceID: id, Subject: BlockedSubject(x.Value),
					Summary: "CrowdSec no longer blocks " + who, Before: map[string]any{"address": x.Value, "source": b.Source}})
			}
		}
	}
}

func roughly(left time.Duration) string {
	switch {
	case left < time.Hour:
		return fmt.Sprintf("%d min", max(1, int(left.Round(time.Minute).Minutes())))
	case left < 48*time.Hour:
		return fmt.Sprintf("%d h", int(left.Round(time.Hour).Hours()))
	}
	return fmt.Sprintf("%d days", int(left.Hours()/24+0.5))
}

// BlockedOwner returns a function that tells which present devices a blocked
// address or range covers, and whether it covers the address of the user's
// internet connection.
func BlockedOwner(st *State) func(*model.Blocked) (ids []string, wan bool) {
	if len(st.Devices) == 0 {
		return func(*model.Blocked) ([]string, bool) { return nil, false }
	}
	var wans []netip.Addr
	for _, r := range st.Routers {
		for _, n := range r.Networks {
			if a, err := netip.ParseAddr(n.Address); err == nil && n.Role == model.RoleWAN {
				wans = append(wans, a.Unmap())
			}
		}
	}
	owner := Owner(st.Devices, st.Addresses)
	return func(x *model.Blocked) (ids []string, wan bool) {
		p, ok := x.Prefix()
		if !ok {
			return nil, false
		}
		wan = slices.ContainsFunc(wans, p.Contains)
		if x.Scope == model.BlockIP {
			if id := owner(x.Value); id != "" {
				ids = []string{id}
			}
			return ids, wan
		}
		for i := range st.Devices {
			if a, err := netip.ParseAddr(st.Devices[i].MgmtIP); err == nil && st.Devices[i].Present && p.Contains(a.Unmap()) {
				ids = append(ids, st.Devices[i].ID)
			}
		}
		return ids, wan
	}
}
