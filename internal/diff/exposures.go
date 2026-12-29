package diff

import (
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/exposure"
	"github.com/Bestbow35/rackward/internal/model"
)

// Exposure is something the internet can reach (M17, decision 0032), with
// its tracking state. The details are recomputed from the state each time;
// only what's needed for events is kept.
type Exposure struct {
	Key      string    `json:"key"`
	Kind     string    `json:"kind"`
	Source   string    `json:"source"`
	Label    string    `json:"label"`
	Since    time.Time `json:"since"`
	LastSeen time.Time `json:"last_seen"`
	Missing  int       `json:"missing_cycles"`
}

// ExposureSubject is an exposure's event subject.
func ExposureSubject(key string) string { return "exposure:" + key }

// Owner returns a function that tells which present device has an address
// (a guest over its host when both list it).
func Owner(devices []Device, addrs []model.Address) func(string) string {
	byID := map[string]*Device{}
	for i := range devices {
		byID[devices[i].ID] = &devices[i]
	}
	own := map[string][]string{}
	add := func(id, ip string) {
		a, err := netip.ParseAddr(ip)
		if d := byID[id]; err != nil || d == nil || !d.Present {
			return
		}
		k := a.Unmap().String()
		if !slices.Contains(own[k], id) {
			own[k] = append(own[k], id)
		}
	}
	for _, a := range addrs {
		add(a.DeviceID, a.IP)
	}
	for i := range devices {
		add(devices[i].ID, devices[i].MgmtIP)
	}
	return func(ip string) string {
		a, err := netip.ParseAddr(ip)
		if err != nil {
			return ""
		}
		ids := own[a.Unmap().String()]
		if len(ids) == 1 {
			return ids[0]
		}
		for _, id := range ids {
			if byID[id].IsGuest() {
				return id
			}
		}
		return ""
	}
}

// exposures tracks what the internet can reach. A new exposure is
// exposure_new when its source was already tracked last cycle (a source read
// for the first time, the very first cycle, or the first cycle after an
// upgrade is inventory, not news); one
// gone for GoneAfter cycles in a row is exposure_gone. A failed source keeps
// its routers' and routes' state (see routers, routes), so its exposures stay.
func (d *differ) exposures(next *State, baseline bool) {
	items := exposure.Collect(next.Routers, next.Routes, Owner(next.Devices, next.Addresses), next.Entrances)
	items = append(items, exposure.Private(next.PrivateNets)...)
	known := map[string]bool{}
	for _, s := range d.prev.ExposureSources {
		known[s] = true
	}
	// A cluster stored before 0143 without its machines' addresses: names recognised as exposed now were so before.
	for i := range d.prev.Clusters {
		if len(d.prev.Clusters[i].Nodes) == 0 {
			delete(known, d.prev.Clusters[i].Source)
		}
	}
	tracked := map[string]bool{}
	for _, r := range next.Routers {
		tracked[r.Source] = true
	}
	for _, r := range next.Routes {
		tracked[r.Source] = true
	}
	for _, n := range next.PrivateNets {
		tracked[n.Source] = true
	}
	next.ExposureSources = sortedKeys(tracked)
	prev := map[string]*Exposure{}
	for i := range d.prev.Exposures {
		prev[d.prev.Exposures[i].Key] = &d.prev.Exposures[i]
	}
	now := map[string]bool{}
	for _, it := range items {
		now[it.Key] = true
		x := Exposure{Key: it.Key, Kind: it.Kind, Source: it.Source, Label: it.Label, Since: d.o.Now, LastSeen: d.o.Now}
		if p := prev[it.Key]; p != nil {
			x.Since = p.Since
		} else if !baseline && known[it.Source] {
			e := model.Event{Kind: model.EventExposureNew, Subject: ExposureSubject(it.Key),
				Summary: reachWord(it.Kind) + ": " + describeExposure(it),
				After:   map[string]any{"kind": it.Kind, "label": it.Label, "source": it.Source}}
			e.DeviceID = d.exposureDevice(it, next)
			d.emit(e)
		}
		next.Exposures = append(next.Exposures, x)
	}
	for _, k := range sortedKeys(prev) {
		if now[k] {
			continue
		}
		p := *prev[k]
		if !tracked[p.Source] {
			continue // its source was removed: not read any more, which says nothing about the internet
		}
		if !d.o.Failed[p.Source] {
			p.Missing++
		}
		if p.Missing < d.o.GoneAfter {
			next.Exposures = append(next.Exposures, p)
			continue
		}
		d.emit(model.Event{Kind: model.EventExposureGone, Subject: ExposureSubject(p.Key),
			Summary: "No longer " + strings.ToLower(reachWord(p.Kind)[:1]) + reachWord(p.Kind)[1:] + ": " + p.Label + " (" + kindWord(p.Kind) + " on " + p.Source + ")",
			Before:  map[string]any{"kind": p.Kind, "label": p.Label, "source": p.Source}})
	}
	slices.SortFunc(next.Exposures, func(a, b Exposure) int { return strings.Compare(a.Key, b.Key) })
}

// exposureDevice is the device an exposure reaches, else the router or proxy.
func (d *differ) exposureDevice(it exposure.Item, next *State) string {
	if it.TargetIP != "" {
		if id := Owner(next.Devices, next.Addresses)(it.TargetIP); id != "" {
			return id
		}
	}
	for _, id := range []string{it.ProxyID, it.RouterID} {
		if id != "" && d.next[id] != nil {
			return id
		}
	}
	return ""
}

func describeExposure(it exposure.Item) string {
	s := it.Label + " (" + kindWord(it.Kind) + " on " + it.Source + ")"
	if it.Kind == exposure.KindDomain {
		s = it.Label + " (" + it.Via + ")"
	}
	return s
}

// reachWord starts the sentence about an exposure: who can reach it.
func reachWord(kind string) string {
	if kind == exposure.KindMesh {
		return "Open to your private network"
	}
	return "Reachable from the internet"
}

func kindWord(k string) string {
	switch k {
	case exposure.KindMesh:
		return "route"
	case exposure.KindForward:
		return "port forward"
	case exposure.KindUPnP:
		return "UPnP mapping"
	case exposure.KindTunnel:
		return "tunnel"
	case exposure.KindVPN:
		return "VPN server"
	case exposure.KindDomain:
		return "proxied name"
	}
	return k
}
