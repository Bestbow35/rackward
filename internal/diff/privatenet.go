package diff

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/correlate"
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

// tellMachines sets which device each machine of a private network is. Its
// serial number or its MACs say so when the server knows them and they lead to
// one device (a bridge's MAC can be the same on many); then a device that
// reports one of its addresses there; otherwise its name decides, when exactly
// one device and one machine have it. A device that is away counts too: a
// laptop on the road is still that laptop. This only says so on the pages:
// names never merge devices.
func tellMachines(ms []model.NetMachine, st *State) {
	sure := map[string]string{} // machine → device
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
	byHW := hardware(st)
	for i := range ms {
		if id := byHW(&ms[i]); id != "" {
			sure[ms[i].ID] = id
			many[model.MachineName(ms[i].Hostname)]++
			continue
		}
		for _, a := range ms[i].Addresses {
			if id := owner(a); id != "" {
				sure[ms[i].ID] = id
				break
			}
		}
		many[model.MachineName(ms[i].Hostname)]++
	}
	taken := map[string]bool{}
	for _, id := range sure {
		taken[id] = true
	}
	for i := range ms {
		m := &ms[i]
		if m.DeviceID = sure[m.ID]; m.DeviceID != "" {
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

// hardware tells which device has a machine's serial number, or its MACs.
func hardware(st *State) func(*model.NetMachine) string {
	bySerial, byMAC := map[string]string{}, map[string]string{}
	put := func(m map[string]string, k, id string) {
		if was, ok := m[k]; ok && was != id {
			id = "" // two have it: it says nothing
		}
		m[k] = id
	}
	for i := range st.Devices {
		x := &st.Devices[i]
		if k := correlate.SerialKey(x.Serial); k != "" {
			put(bySerial, k, x.ID)
		}
		for _, m := range x.MACs {
			put(byMAC, m, x.ID)
		}
	}
	for _, x := range st.Interfaces {
		if x.MAC != "" {
			put(byMAC, x.MAC, x.DeviceID)
		}
	}
	return func(m *model.NetMachine) string {
		if id := bySerial[correlate.SerialKey(m.Serial)]; id != "" {
			return id
		}
		found := ""
		for _, mac := range m.MACs {
			if id := byMAC[mac]; id != "" {
				if found != "" && found != id {
					return ""
				}
				found = id
			}
		}
		return found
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
