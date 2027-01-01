package diff

import (
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// Deleted Proxmox guests (decision 0048), TrueNAS apps (decision 0124), Docker containers (decisions 0151, 0162) and
// UniFi devices (decision 0128). Everything else that disappears is kept as "gone", but a VM, container or app
// that the system it runs on no longer lists doesn't exist any more: after GoneAfter such cycles it leaves the inventory, with
// its services, checks and whatever ran inside it.
//
// UniFi's switches, access points and gateways (decision 0128) leave the same
// way: a controller keeps listing the ones that are off, so one that is
// missing from its list was removed there.

// listedBy names the system whose guest list decides whether d exists: its
// collector kind and its name. "" = no list decides.
func listedBy(d *model.Device) (kind, name string) {
	switch d.GuestKind {
	case model.GuestVM, model.GuestLXC:
		return "proxmox", "Proxmox"
	case model.GuestApp:
		return "truenas", "TrueNAS"
	case model.GuestContainer:
		if d.Source == "kubernetes" {
			return d.Source, "Kubernetes"
		}
		// Other systems' containers stay as "gone".
		if d.Source == "docker" || manyHosts[d.Source] {
			return d.Source, "Docker"
		}
	}
	return "", ""
}

// manyHosts are the kinds that list the containers of several Docker hosts, and leave out a host that doesn't answer. Such a list decides
// for one host at a time: those it says are whole (Snapshot.GuestLists). A cluster says so when it could list all it runs.
var manyHosts = map[string]bool{"kubernetes": true, "portainer": true, "komodo": true, "arcane": true, "dockhand": true}

// readoptWait: the least time a UniFi or Omada device stays after it was last seen.
// Removing one and adopting it again is a usual repair, and leaving the
// inventory unlinks it from its gear in the rack.
const readoptWait = 15 * time.Minute

// gearKinds are the network controllers whose device list is whole, with their
// names: what they no longer list was removed there.
var gearKinds = map[string]string{"unifi": "UniFi", "omada": "TP-Link Omada"}

// gearLister is the controller source whose device list decides whether a switch,
// access point or gateway exists: the one that reported it itself (cid is its
// correlate ID, "<source>/<key>"). "" = none decides. Cameras and the like
// come from lists that are empty while their app is down: never decided here.
func (d *differ) gearLister(x *model.Device, cid string) string {
	if x.Observed || gearKinds[x.Source] == "" ||
		(x.Kind != model.KindSwitch && x.Kind != model.KindAP && x.Kind != model.KindRouter) {
		return ""
	}
	for _, s := range x.Sources {
		if d.res.Collectors[s] == x.Source && strings.HasPrefix(cid, s+"/") {
			return s
		}
	}
	return ""
}

// unlistedGear are the stored network devices that their controller no longer
// lists: it answered with at least one other, nothing else saw them, and no
// source that knows them failed.
func (d *differ) unlistedGear() map[string]bool {
	listers := map[string]bool{}
	for i := range d.res.Devices {
		c := &d.res.Devices[i]
		if s := d.gearLister(c, c.ID); s != "" {
			listers[s] = true
		}
	}
	out := map[string]bool{}
	for i := range d.prev.Devices {
		p := &d.prev.Devices[i]
		was := p.Device
		was.Kind = p.SourceKind() // not the user's type for it
		if !d.claimed[p.ID] && listers[d.gearLister(&was, p.CorrelateID)] && d.ok(p.Sources) {
			out[p.ID] = true
		}
	}
	return out
}

// forgetAfter: how long a deleted guest's MAC stays known after the last time
// a router or controller mentioned it.
const forgetAfter = 24 * time.Hour

// RemovedMAC is a deleted guest's MAC address. ARP tables and client lists
// keep naming it for a while; that must not bring the guest back as a client.
type RemovedMAC struct {
	MAC    string    `json:"mac"`
	SeenAt time.Time `json:"seen_at"` // deleted, or last mentioned
}

func isProxmoxGuest(d *model.Device) bool {
	return d.GuestKind == model.GuestVM || d.GuestKind == model.GuestLXC
}

// listers are the sources whose guest list can be trusted this cycle: they
// answered, with at least one guest. A token that lost its permission, or a
// NAS whose app service is down, answers with none, and that must not empty
// the inventory unless the source made sure of it (GuestsComplete).
func (d *differ) listers() map[string]bool {
	out := maps.Clone(d.res.GuestsComplete)
	if out == nil {
		out = map[string]bool{}
	}
	for i := range d.res.Devices {
		c := &d.res.Devices[i]
		kind, _ := listedBy(c)
		if c.Observed || kind == "" {
			continue
		}
		for _, s := range c.Sources {
			if d.res.Collectors[s] == kind {
				out[s] = true
			}
		}
	}
	return out
}

// under: p's own source knows it by a key with one of these prefixes.
func under(p *Device, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(x string) bool { return strings.HasPrefix(p.CorrelateID, x) })
}

// listedGuest: p is a guest of a source in listers, so that source's list
// decides whether p still exists.
func (d *differ) listedGuest(p *Device, listers map[string]bool) bool {
	kind, _ := listedBy(&p.Device)
	if manyHosts[kind] {
		return under(p, d.res.GuestLists)
	}
	return p.Source != correlate.ManualSource && kind != "" &&
		slices.ContainsFunc(p.Sources, func(s string) bool { return listers[s] && d.res.Collectors[s] == kind })
}

// otherGuest: c has p's guest ID but is a different guest (Proxmox hands a
// deleted guest's ID to the next one): another name and none of p's MACs. A
// rename or a new network card alone is the same guest.
func otherGuest(p *Device, c *model.Device) bool {
	was := p.SourceName() // not the user's name for it
	if !isProxmoxGuest(&p.Device) || !isProxmoxGuest(c) || was == "" || c.Name == "" || was == c.Name {
		return false
	}
	if slices.Contains(p.ManualFields, "macs") {
		return false // the user's value: nothing to compare against
	}
	return len(p.MACs) > 0 && len(c.MACs) > 0 &&
		!slices.ContainsFunc(c.MACs, func(m string) bool { return slices.Contains(p.MACs, m) })
}

// forgotten: an observed record that only names deleted guests' MACs.
func (d *differ) forgotten(c *model.Device) bool {
	if !c.Observed || len(c.MACs) == 0 {
		return false
	}
	for _, m := range c.MACs {
		if !slices.ContainsFunc(d.prev.Removed, func(r RemovedMAC) bool { return r.MAC == m }) {
			return false
		}
	}
	return true
}

// unlisted handles the guests and gear their system no longer lists: counted
// for GoneAfter cycles (at once when another guest has taken the ID), then
// removed. Gear shows as gone, without an event, until readoptWait is over. Another source still naming the guest's address changes nothing,
// and neither does a failing one (the deleted guest may have been a source).
func (d *differ) unlisted(gone, gear, replaced map[string]bool) {
	removed := map[string]string{} // ID → why
	for i := range d.prev.Devices {
		p := d.prev.Devices[i]
		if !gone[p.ID] && !gear[p.ID] {
			continue
		}
		p.Missing, p.Unlisted = p.Missing+1, true
		if gear[p.ID] {
			p.Present = p.Present && p.Missing < d.o.GoneAfter
			if p.Missing < d.o.GoneAfter || d.o.Now.Sub(p.LastSeen) < readoptWait {
				d.next[p.ID] = &p
			} else {
				removed[p.ID] = "deleted from " + gearKinds[p.Source]
			}
			continue
		}
		if !replaced[p.ID] && p.Missing < d.o.GoneAfter {
			d.next[p.ID] = &p
			continue
		}
		_, system := listedBy(&p.Device)
		removed[p.ID] = "deleted from " + system
	}
	// What ran inside them (a Docker VM's containers) went with them, unless
	// a source reported it this cycle.
	for again := true; again; {
		again = false
		for i := range d.prev.Devices {
			p := &d.prev.Devices[i]
			if _, done := removed[p.ID]; done || !p.IsGuest() || p.Source == correlate.ManualSource || d.full[p.ID] {
				continue
			}
			if _, ok := removed[p.ParentID]; ok {
				removed[p.ID], again = "removed with the guest it ran in", true
			}
		}
	}
	if len(removed) == 0 {
		return
	}
	// Described before anything is dropped, so a host's name is still there.
	for i := range d.prev.Devices {
		p := &d.prev.Devices[i]
		why, ok := removed[p.ID]
		if !ok {
			continue
		}
		d.emit(model.Event{Kind: model.EventDeviceRemoved, DeviceID: p.ID,
			Summary: d.describe(p) + " " + why,
			Before:  map[string]any{"kind": p.Kind, "name": p.Name, "guest_id": p.GuestID, "macs": p.MACs}})
		if gear[p.ID] {
			continue // plugged in again, it is a device like any other
		}
		for _, m := range p.MACs {
			d.removedMACs = append(d.removedMACs, RemovedMAC{MAC: m, SeenAt: d.o.Now})
		}
	}
	for id := range removed {
		delete(d.next, id)
		delete(d.full, id)
	}
	d.prev = without(d.prev, removed)
}

// without is st without the removed devices' rows, so nothing carries them
// into the next state. st is not changed.
func without(st *State, removed map[string]string) *State {
	is := func(id string) bool { _, ok := removed[id]; return ok }
	out := *st
	out.Devices = slices.DeleteFunc(slices.Clone(st.Devices), func(x Device) bool { return is(x.ID) })
	out.Interfaces = slices.DeleteFunc(slices.Clone(st.Interfaces), func(x model.Interface) bool { return is(x.DeviceID) })
	out.Addresses = slices.DeleteFunc(slices.Clone(st.Addresses), func(x model.Address) bool { return is(x.DeviceID) })
	out.Services = slices.DeleteFunc(slices.Clone(st.Services), func(x model.Service) bool { return is(x.DeviceID) })
	// Their links go quietly: device_removed says it.
	out.Links = slices.DeleteFunc(slices.Clone(st.Links), func(x Link) bool { return is(x.A.DeviceID) || is(x.B.DeviceID) })
	out.Configs = slices.DeleteFunc(slices.Clone(st.Configs), func(x ConfigState) bool { return is(x.DeviceID) })
	out.Routes = slices.Clone(st.Routes)
	for i := range out.Routes {
		if is(out.Routes[i].DeviceID) {
			out.Routes[i].DeviceID = ""
		}
	}
	out.Routers = slices.Clone(st.Routers)
	for i := range out.Routers {
		if is(out.Routers[i].DeviceID) {
			out.Routers[i].DeviceID = ""
		}
	}
	out.DNS = slices.Clone(st.DNS)
	for i := range out.DNS {
		if is(out.DNS[i].DeviceID) {
			out.DNS[i].DeviceID = ""
		}
	}
	return &out
}

// remember carries the deleted guests' MACs: until a source reports one as a
// device of its own again, or nothing has mentioned it for forgetAfter.
func (d *differ) remember(next *State, before []RemovedMAC) {
	own, seen := map[string]bool{}, map[string]bool{}
	for _, c := range d.res.Devices {
		for _, m := range c.MACs {
			seen[m] = true
			own[m] = own[m] || !c.Observed
		}
	}
	keep := map[string]time.Time{}
	for _, r := range before {
		if seen[r.MAC] {
			r.SeenAt = d.o.Now
		}
		if !own[r.MAC] && d.o.Now.Sub(r.SeenAt) <= forgetAfter {
			keep[r.MAC] = r.SeenAt
		}
	}
	for _, r := range d.removedMACs {
		// Not one that a device reported this cycle also has.
		if !own[r.MAC] {
			keep[r.MAC] = r.SeenAt
		}
	}
	for m, at := range keep {
		next.Removed = append(next.Removed, RemovedMAC{MAC: m, SeenAt: at})
	}
	sort.Slice(next.Removed, func(i, j int) bool { return strings.Compare(next.Removed[i].MAC, next.Removed[j].MAC) < 0 })
}
