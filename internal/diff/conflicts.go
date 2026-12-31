package diff

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Conflict is an address two or more devices carried in the same cycle (M16,
// decision 0031), with its tracking state.
type Conflict struct {
	IP        string    `json:"ip"`
	DeviceIDs []string  `json:"device_ids"` // sorted
	Since     time.Time `json:"since"`
	LastSeen  time.Time `json:"last_seen"`
	Missing   int       `json:"missing_cycles"` // cycles in a row without it
}

// ConflictSubject is an IP conflict's event subject.
func ConflictSubject(ip string) string { return "ip:" + ip }

// SharedAddresses returns every countable address (model.CountableIP) that two
// or more of the given devices carry, with their IDs sorted. A device's
// management IP counts as one of its addresses.
func SharedAddresses(devices []Device, addrs []model.Address, counts func(*Device) bool) map[string][]string {
	byID := map[string]*Device{}
	for i := range devices {
		if counts(&devices[i]) {
			byID[devices[i].ID] = &devices[i]
		}
	}
	holders := map[string]map[string]bool{}
	add := func(id, ip, iface string) {
		a, err := netip.ParseAddr(ip)
		if byID[id] == nil || err != nil || !model.CountableIP(a, iface) {
			return
		}
		k := a.Unmap().String()
		if holders[k] == nil {
			holders[k] = map[string]bool{}
		}
		holders[k][id] = true
	}
	for _, a := range addrs {
		add(a.DeviceID, a.IP, a.Interface)
	}
	for id, d := range byID {
		add(id, d.MgmtIP, "")
	}
	out := map[string][]string{}
	for ip, ids := range holders {
		if len(ids) > 1 {
			out[ip] = sortedKeys(ids)
		}
	}
	return out
}

// conflicts finds addresses carried by two or more devices seen this cycle
// (and not reported down: a stopped VM's configured address isn't on the
// network). A new one is ip_conflict at once (two devices reporting the same
// address is positive evidence); one that's gone for GoneAfter cycles in a
// row is ip_conflict_cleared. A cycle in which a source of one of its devices
// failed doesn't count as a cycle without it.
func (d *differ) conflicts(next *State) {
	now := SharedAddresses(next.Devices, next.Addresses, func(x *Device) bool {
		return x.Present && x.LastSeen.Equal(d.o.Now) && x.Status != model.StatusDown
	})
	// A virtual address is meant to be on more than one device (decision 0208).
	maps.DeleteFunc(now, func(ip string, _ []string) bool { return d.prev.VirtualIPs[ip] })
	prev := map[string]*Conflict{}
	for i := range d.prev.Conflicts {
		prev[d.prev.Conflicts[i].IP] = &d.prev.Conflicts[i]
	}
	for _, ip := range sortedKeys(now) {
		ids := now[ip]
		if p := prev[ip]; p != nil {
			next.Conflicts = append(next.Conflicts, Conflict{IP: ip, DeviceIDs: ids, Since: p.Since, LastSeen: d.o.Now})
			continue
		}
		next.Conflicts = append(next.Conflicts, Conflict{IP: ip, DeviceIDs: ids, Since: d.o.Now, LastSeen: d.o.Now})
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = d.nameOf(id)
		}
		d.emit(model.Event{Kind: model.EventIPConflict, DeviceID: ids[0], Subject: ConflictSubject(ip),
			Summary: fmt.Sprintf("IP conflict: %s is used by %s", ip, joinNames(names)),
			After:   map[string]any{"ip": ip, "devices": ids, "names": names}})
	}
	for _, ip := range sortedKeys(prev) {
		if _, still := now[ip]; still {
			continue
		}
		p := *prev[ip]
		if d.prev.VirtualIPs[ip] {
			d.cleared(p, "it is a virtual IP")
			continue
		}
		var live []string
		for _, id := range p.DeviceIDs {
			if d.next[id] != nil {
				live = append(live, id)
			}
		}
		if len(live) < 2 {
			d.cleared(p, "a device was removed")
			continue
		}
		failed := false
		for _, id := range live {
			if !d.ok(d.next[id].Sources) {
				failed = true
			}
		}
		if !failed {
			p.Missing++
		}
		if p.Missing >= d.o.GoneAfter {
			d.cleared(p, "")
			continue
		}
		next.Conflicts = append(next.Conflicts, p)
	}
	slices.SortFunc(next.Conflicts, func(a, b Conflict) int { return strings.Compare(a.IP, b.IP) })
}

func (d *differ) cleared(p Conflict, why string) {
	s := fmt.Sprintf("IP conflict cleared: %s is no longer shared", p.IP)
	if why != "" {
		s += " (" + why + ")"
	}
	dev := ""
	if len(p.DeviceIDs) > 0 && d.next[p.DeviceIDs[0]] != nil {
		dev = p.DeviceIDs[0]
	}
	d.emit(model.Event{Kind: model.EventIPConflictCleared, DeviceID: dev, Subject: ConflictSubject(p.IP), Summary: s,
		Before: map[string]any{"ip": p.IP, "devices": p.DeviceIDs}})
}

func (d *differ) nameOf(id string) string {
	if x := d.next[id]; x != nil {
		return label(&x.Device)
	}
	return id
}

func joinNames(names []string) string {
	n := append([]string(nil), names...)
	sort.Strings(n)
	switch len(n) {
	case 0:
		return ""
	case 1:
		return n[0]
	}
	return strings.Join(n[:len(n)-1], ", ") + " and " + n[len(n)-1]
}
