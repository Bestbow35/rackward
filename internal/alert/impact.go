package alert

import (
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Blast radius (M22, decision 0037): the dependency graph walked down. If
// this dies, what goes down with it?

// Why a device is hit.
const (
	ImpactRunsOn = "runs_on" // a guest of a dead host
	ImpactCutOff = "cut_off" // every path towards the router goes through dead devices
	ImpactPower  = "power"   // every power feed comes from dead devices
	// A USB device of a dead machine.
	ImpactAttached = "attached"
)

// ImpactDevice is a device that goes down (or loses redundancy).
type ImpactDevice struct {
	ID     string           `json:"id"`
	Name   string           `json:"name"`
	Kind   model.DeviceKind `json:"kind"`
	Guest  bool             `json:"guest,omitempty"`
	Reason string           `json:"reason"`          // runs_on | cut_off | power | attached
	Via    string           `json:"via"`             // the dead device it depended on
	ViaID  string           `json:"via_id"`          //
	Status string           `json:"status"`          // its status now (up | down | gone)
	Still  []string         `json:"still,omitempty"` // degraded: what it still has (names)
}

// ImpactService is a service that goes down.
type ImpactService struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Target     string `json:"target,omitempty"`
}

// Impact is everything a subject takes down.
type Impact struct {
	Subject  string          `json:"subject"`
	Name     string          `json:"name"`
	Devices  []ImpactDevice  `json:"devices"`  // in order of the walk (nearest first)
	Degraded []ImpactDevice  `json:"degraded"` // lose a parent or a feed, keep another
	Services []ImpactService `json:"services"`
	Apps     []string        `json:"apps"` // media apps
	// DeadIDs are the subject's device (if any) and every device that goes
	// down, for callers that add their own consequences (domains).
	DeadIDs []string `json:"-"`
}

// SetPower adds the power feeds the user typed in (M21): device → the
// devices whose readings feed it. A device with several feeds (a dual-PSU
// server) loses power only when all of them do.
func (g *Graph) SetPower(feeds map[string][]string) { g.feeds = feeds }

// PowerFeeders turns power_feed rows (a reading key "kind:<device>/<name>" and
// the fed device) into SetPower's map.
func PowerFeeders(rows [][2]string) map[string][]string {
	out := map[string][]string{}
	for _, r := range rows {
		key, dev := r[0], r[1]
		_, rest, ok := strings.Cut(key, ":")
		if !ok || dev == "" {
			continue
		}
		from, _, _ := strings.Cut(rest, "/")
		if from == "" || from == dev {
			continue
		}
		seen := false
		for _, x := range out[dev] {
			seen = seen || x == from
		}
		if !seen {
			out[dev] = append(out[dev], from)
		}
	}
	return out
}

// Impact is what goes down when key does: a device (device:<id>) or a
// service (service:<id>).
func (g *Graph) Impact(key string) Impact {
	im := Impact{Subject: key, Name: g.Name(key), Devices: []ImpactDevice{}, Degraded: []ImpactDevice{},
		Services: []ImpactService{}, Apps: []string{}}
	deadSvc := map[int64]bool{}
	dead := map[string]bool{}
	switch {
	case isDevice(key):
		id := deviceOf(key)
		if g.dev[id] == nil {
			return im
		}
		dead[id] = true
		im.DeadIDs = append(im.DeadIDs, id)
		im.Devices, im.Degraded = g.spread(dead)
		if im.Devices == nil {
			im.Devices = []ImpactDevice{}
		}
		if im.Degraded == nil {
			im.Degraded = []ImpactDevice{}
		}
		for _, d := range im.Devices {
			im.DeadIDs = append(im.DeadIDs, d.ID)
		}
		for _, did := range im.DeadIDs {
			for _, v := range g.svcsOf[did] {
				deadSvc[v.ID] = true
			}
		}
	case isService(key):
		if g.svc[serviceOf(key)] == nil {
			return im
		}
		deadSvc[serviceOf(key)] = true
	default:
		return im
	}
	for id := range deadSvc {
		if isService(key) && id == serviceOf(key) {
			continue
		}
		v := g.svc[id]
		im.Services = append(im.Services, ImpactService{ID: v.ID, Name: v.Name, DeviceID: v.DeviceID,
			DeviceName: g.devName(v.DeviceID), Target: v.Check.Target})
	}
	sort.Slice(im.Services, func(i, j int) bool {
		a, b := im.Services[i], im.Services[j]
		if a.DeviceName != b.DeviceName {
			return a.DeviceName < b.DeviceName
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	for name, a := range g.apps {
		if dead[a.DeviceID] || deadSvc[a.ServiceID] {
			im.Apps = append(im.Apps, name)
		}
	}
	sort.Strings(im.Apps)
	return im
}

// spread grows the dead set until nothing changes. It returns the devices
// that went down (in the order they did, nearest first) and those that lost
// some, but not all, of their parents or power feeds.
func (g *Graph) spread(dead map[string]bool) (down, degraded []ImpactDevice) {
	ids := make([]string, 0, len(g.dev))
	for id := range g.dev {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { // nearest the router first, then by name
		di, oki := g.dist[ids[i]]
		dj, okj := g.dist[ids[j]]
		if oki != okj {
			return oki
		}
		if di != dj {
			return di < dj
		}
		return g.devName(ids[i]) < g.devName(ids[j])
	})
	hit := func(id, reason, via string) {
		dead[id] = true
		d := g.dev[id]
		down = append(down, ImpactDevice{ID: id, Name: g.devName(id), Kind: d.Kind, Guest: d.IsGuest(), Reason: reason,
			Via: g.devName(via), ViaID: via, Status: g.status(id)})
	}
	for changed := true; changed; {
		changed = false
		for _, id := range ids {
			if dead[id] {
				continue
			}
			d := g.dev[id]
			if d.IsGuest() {
				if d.ParentID != "" && dead[d.ParentID] {
					hit(id, ImpactRunsOn, d.ParentID)
					changed = true
				}
				continue
			}
			if h := g.attachedTo(id); h != "" && dead[h] {
				hit(id, ImpactAttached, h)
				changed = true
			} else if via, all := allDead(g.parents[id], dead); all {
				hit(id, ImpactCutOff, via)
				changed = true
			} else if via, all := allDead(g.feeds[id], dead); all {
				hit(id, ImpactPower, via)
				changed = true
			}
		}
	}
	for _, id := range ids {
		if dead[id] || g.dev[id].IsGuest() {
			continue
		}
		for _, set := range []struct {
			reason string
			from   []string
		}{{ImpactCutOff, g.parents[id]}, {ImpactPower, g.feeds[id]}} {
			var lost, kept []string
			for _, p := range set.from {
				if dead[p] {
					lost = append(lost, p)
				} else {
					kept = append(kept, g.devName(p))
				}
			}
			if len(lost) > 0 && len(kept) > 0 {
				d := g.dev[id]
				degraded = append(degraded, ImpactDevice{ID: id, Name: g.devName(id), Kind: d.Kind, Reason: set.reason,
					Via: g.devName(lost[0]), ViaID: lost[0], Status: g.status(id), Still: kept})
				break
			}
		}
	}
	return down, degraded
}

// allDead: from is non-empty and every one of them is dead; via is the first.
func allDead(from []string, dead map[string]bool) (string, bool) {
	if len(from) == 0 {
		return "", false
	}
	for _, p := range from {
		if !dead[p] {
			return "", false
		}
	}
	return from[0], true
}

func (g *Graph) status(id string) string {
	d := g.dev[id]
	switch {
	case d == nil:
		return ""
	case !d.Present:
		return "gone"
	}
	return string(d.Status)
}

// Hops is how many links a device is from the nearest router (ok false: not
// connected to one, or a guest).
func (g *Graph) Hops(id string) (int, bool) {
	n, ok := g.dist[id]
	return n, ok
}

// Parents are a device's neighbours one hop closer to a router.
func (g *Graph) Parents(id string) []string { return g.parents[id] }
