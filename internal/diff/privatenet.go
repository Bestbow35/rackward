package diff

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// privateNets carries them like routers, and notes which known device each
// machine is (decision 0178).
func (d *differ) privateNets(next *State) {
	for _, p := range d.res.PrivateNets {
		if p.DeviceID = d.stable(p.DeviceID); d.next[p.DeviceID] == nil {
			p.DeviceID = ""
		}
		next.PrivateNets = append(next.PrivateNets, p)
	}
	next.PrivateNets = carry(next.PrivateNets, d.prev.PrivateNets, func(p *model.PrivateNet) string { return p.Source }, d.failedKeeps)
	slices.SortStableFunc(next.PrivateNets, func(a, b model.PrivateNet) int { return strings.Compare(a.Source, b.Source) })
	for i := range next.PrivateNets {
		p := &next.PrivateNets[i]
		p.Machines = slices.Clone(p.Machines) // a carried one is prev's
		tellMachines(p.Machines, next)
	}
}

// tellMachines sets which device each machine of a private network is. A
// device that reports one of its addresses there is it; otherwise its name
// decides, when exactly one device and one machine have it. A device that is
// away counts too: a laptop on the road is still that laptop. This only says
// so on the pages: names never merge devices.
func tellMachines(ms []model.NetMachine, st *State) {
	byIP := map[string]string{}
	owner := Owner(st.Devices, st.Addresses)
	named := map[string][]*Device{}
	for i := range st.Devices {
		x := &st.Devices[i]
		if x.GuestKind == model.GuestContainer || x.GuestKind == model.GuestApp {
			continue
		}
		seen := map[string]bool{}
		for _, n := range []string{x.Hostname, x.ReportedName, x.Name} {
			if n = model.MachineName(n); n != "" && !seen[n] {
				seen[n] = true
				named[n] = append(named[n], x)
			}
		}
	}
	many := map[string]int{}
	for i := range ms {
		for _, a := range ms[i].Addresses {
			if id := owner(a); id != "" {
				byIP[ms[i].ID] = id
				break
			}
		}
		many[model.MachineName(ms[i].Hostname)]++
	}
	taken := map[string]bool{}
	for _, id := range byIP {
		taken[id] = true
	}
	for i := range ms {
		m := &ms[i]
		if m.DeviceID = byIP[m.ID]; m.DeviceID != "" {
			continue
		}
		for _, n := range []string{model.MachineName(m.Hostname), model.MachineName(m.Name)} {
			if n == "" || many[n] > 1 {
				continue
			}
			if x := only(named[n]); x != nil && !taken[x.ID] {
				m.DeviceID, taken[x.ID] = x.ID, true
				break
			}
		}
	}
}

// only is the one device of the list, or the one of them that is there.
func only(list []*Device) *Device {
	if len(list) == 1 {
		return list[0]
	}
	var here *Device
	for _, x := range list {
		if x.Present {
			if here != nil {
				return nil
			}
			here = x
		}
	}
	return here
}
