package alert

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Keys name the things alerts are about: service:<id>, device:<id>, link:<id>.
const (
	keyService = "service:"
	keyDevice  = "device:"
	keyLink    = "link:"
	keyApp     = "app:"     // a media app (M6b)
	keyRequest = "request:" // a media request: request:<seerr app>/<id>
	keyHealth  = "health:"  // a disk / pool / storage / backup: health:<device id>/<kind>/<name> (M7)
)

// ServiceKey, DeviceKey and LinkKey build subject keys.
func ServiceKey(id int64) string { return keyService + strconv.FormatInt(id, 10) }
func DeviceKey(id string) string { return keyDevice + id }
func LinkKey(id string) string   { return keyLink + id }
func isDevice(key string) bool   { return strings.HasPrefix(key, keyDevice) }
func deviceOf(key string) string { return strings.TrimPrefix(key, keyDevice) }
func isService(key string) bool  { return strings.HasPrefix(key, keyService) }
func serviceOf(key string) int64 {
	n, _ := strconv.ParseInt(strings.TrimPrefix(key, keyService), 10, 64)
	return n
}
func isLink(key string) bool      { return strings.HasPrefix(key, keyLink) }
func linkOf(key string) string    { return strings.TrimPrefix(key, keyLink) }
func isApp(key string) bool       { return strings.HasPrefix(key, keyApp) }
func appOf(key string) string     { return strings.TrimPrefix(key, keyApp) }
func isRequest(key string) bool   { return strings.HasPrefix(key, keyRequest) }
func requestOf(key string) string { return strings.TrimPrefix(key, keyRequest) }
func isHealth(key string) bool    { return strings.HasPrefix(key, keyHealth) }

// healthDevice is the device a health key belongs to (device IDs have no "/").
func healthDevice(key string) string {
	id, _, _ := strings.Cut(strings.TrimPrefix(key, keyHealth), "/")
	return id
}

// SubjectOf is the key of what an event is about.
func SubjectOf(e model.Event) string {
	switch {
	case e.Subject != "":
		return e.Subject
	case e.ServiceID != "":
		return keyService + e.ServiceID
	case e.LinkID != "":
		return LinkKey(e.LinkID)
	case e.DeviceID != "":
		return DeviceKey(e.DeviceID)
	}
	return ""
}

// staleLink: a down link last seen longer ago than this no longer counts as
// part of the path to a device (the cable was probably moved for good).
const staleLink = 24 * time.Hour

// Graph is the stored inventory seen as dependencies (plan §8): a service
// depends on its device, a guest on its host, a device on its uplink towards
// the router, and on the device at the other end of it.
type Graph struct {
	now     time.Time
	dev     map[string]*diff.Device
	guests  map[string][]string // host → guest IDs
	ifaces  map[string]*model.Interface
	links   map[string]*diff.Link
	linksOf map[string][]*diff.Link // non-guest device → its links
	svc     map[int64]*store.Service
	svcsOf  map[string][]*store.Service
	dist    map[string]int      // hops from the nearest router
	parents map[string][]string // neighbours one hop closer to a router
	apps    map[string]*store.MediaApp
	reqs    map[string]*store.MediaRequest
	aliasOf map[int64]string            // a service at another address of an app (a port forward) → the app
	health  map[string]*diff.HealthItem // health key → item (M7)
	feeds   map[string][]string         // device → the devices that power it (M21 feeds; blast radius only)
	owner   func(string) string         // address → the device that has it
	doorOf  map[string]int64            // cluster or proxy device → the service that answers its names (decisions 0143, 0169)
	via     map[int64]string            // a proxied name's service → its proxy's device (decision 0169)
	off     map[string]bool             // off, and may be (decision 0141): neither they nor what runs on them are a problem
}

// NewGraph indexes a stored state, its services and the media pipeline (nil = none).
func NewGraph(st *diff.State, svcs []store.Service, med *store.MediaState, now time.Time) *Graph {
	g := &Graph{now: now, dev: map[string]*diff.Device{}, guests: map[string][]string{},
		ifaces: map[string]*model.Interface{}, links: map[string]*diff.Link{}, linksOf: map[string][]*diff.Link{},
		svc: map[int64]*store.Service{}, svcsOf: map[string][]*store.Service{}, dist: map[string]int{},
		parents: map[string][]string{}, apps: map[string]*store.MediaApp{}, reqs: map[string]*store.MediaRequest{},
		aliasOf: map[int64]string{}, doorOf: map[string]int64{}, via: map[int64]string{}, health: map[string]*diff.HealthItem{}}
	if st == nil {
		st = &diff.State{}
	}
	g.off = st.OffOnPurpose()
	g.owner = diff.Owner(st.Devices, st.Addresses)
	for i := range st.Health {
		h := &st.Health[i]
		g.health[diff.HealthSubject(h.DeviceID, &h.Health)] = h
	}
	if med != nil {
		for i := range med.Apps {
			g.apps[med.Apps[i].Name] = &med.Apps[i]
			for _, id := range med.Apps[i].AliasServices {
				g.aliasOf[id] = med.Apps[i].Name
			}
		}
		for i := range med.Requests {
			g.reqs[med.Requests[i].Key()] = &med.Requests[i]
		}
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		g.dev[d.ID] = d
	}
	for _, d := range st.Devices {
		if d.IsGuest() && d.ParentID != "" {
			g.guests[d.ParentID] = append(g.guests[d.ParentID], d.ID)
		}
	}
	for i := range st.Interfaces {
		x := &st.Interfaces[i]
		g.ifaces[x.DeviceID+"/"+x.Name] = x
	}
	for i := range st.Links {
		l := &st.Links[i]
		g.links[l.ID] = l
		if l.A.DeviceID == l.B.DeviceID {
			continue
		}
		g.linksOf[l.A.DeviceID] = append(g.linksOf[l.A.DeviceID], l)
		g.linksOf[l.B.DeviceID] = append(g.linksOf[l.B.DeviceID], l)
	}
	for i := range svcs {
		v := &svcs[i]
		g.svc[v.ID] = v
		if v.DeviceID != "" {
			g.svcsOf[v.DeviceID] = append(g.svcsOf[v.DeviceID], v)
		}
	}
	for i := range st.Clusters {
		for _, ip := range st.Clusters[i].Entrances {
			app := st.ClusterPort(ip, 443)
			for _, v := range g.svcsOf[app] {
				if g.doorOf[st.Clusters[i].DeviceID] == 0 && v.Port == 443 && v.Source != store.ServiceName {
					g.doorOf[st.Clusters[i].DeviceID] = v.ID
				}
			}
		}
	}
	g.proxies(st, svcs)
	g.tree()
	return g
}

// proxies notes which names go through which reverse proxy, and the service at each proxy's own port 443 (decision 0169).
func (g *Graph) proxies(st *diff.State, svcs []store.Service) {
	proxy := map[string]string{} // host → the proxy's device
	for i := range st.Routes {
		if r := &st.Routes[i]; r.Enabled && !r.Tunnel() && r.Proxy != model.ProxyKubernetes && r.DeviceID != "" && proxy[strings.ToLower(r.Host)] == "" {
			proxy[strings.ToLower(r.Host)] = r.DeviceID
		}
	}
	for i := range svcs {
		v := &svcs[i]
		if v.Source != store.ServiceName {
			continue
		}
		host, _, _ := strings.Cut(v.Name, "/")
		if d := g.dev[v.DeviceID]; d != nil && d.PortNote != model.PortNoteCluster && proxy[host] != "" {
			g.via[v.ID] = proxy[host]
		}
	}
	used := map[string]bool{}
	for _, id := range g.via {
		used[id] = true
	}
	for i := range svcs {
		v := &svcs[i]
		if v.Source == store.ServiceName || v.Port != 443 {
			continue
		}
		// The proxy may be a container that answers at its host's address, which is the one its source knows.
		for _, id := range []string{v.DeviceID, g.owner(checks.TargetHost(v.Check.Target))} {
			if used[id] && g.doorOf[id] == 0 {
				g.doorOf[id] = v.ID
			}
		}
	}
}

// front is the device whose way in a name goes through: its proxy, or its app's cluster. "" = v is no name.
func (g *Graph) front(v *store.Service) string {
	if v.Source != store.ServiceName {
		return ""
	}
	if p := g.via[v.ID]; p != "" {
		return p
	}
	if d := g.dev[v.DeviceID]; d != nil {
		return d.ParentID
	}
	return ""
}

// tree finds each device's distance from the nearest router (over links that
// are up or were seen recently) and its parents: neighbours one hop closer.
func (g *Graph) tree() {
	var queue []string
	for id, d := range g.dev {
		if d.Kind == model.KindRouter && !d.IsGuest() {
			g.dist[id] = 0
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, l := range g.linksOf[id] {
			if !g.onPath(l) {
				continue
			}
			o := l.A.DeviceID
			if o == id {
				o = l.B.DeviceID
			}
			if d := g.dev[o]; d == nil || d.IsGuest() {
				continue
			}
			if _, seen := g.dist[o]; !seen {
				g.dist[o] = g.dist[id] + 1
				queue = append(queue, o)
			}
			if g.dist[o] == g.dist[id]+1 && !slices.Contains(g.parents[o], id) {
				g.parents[o] = append(g.parents[o], id)
			}
		}
	}
	for id := range g.parents {
		sort.Strings(g.parents[id])
	}
}

func (g *Graph) onPath(l *diff.Link) bool {
	return l.Status == diff.LinkUp || g.now.Sub(l.LastSeen) < staleLink
}

// endDown: the port at this end is known and reported down.
func (g *Graph) endDown(e model.Endpoint) bool {
	if e.Interface == "" {
		return false
	}
	x := g.ifaces[e.DeviceID+"/"+e.Interface]
	return x != nil && !x.OperUp
}

// linkDown: the link is down now, either debounced (status) or because a
// port at one of its ends is reported down right now.
func (g *Graph) linkDown(l *diff.Link) bool {
	return l.Status == diff.LinkDown || g.endDown(l.A) || g.endDown(l.B)
}

// Finding says whether a thing is down and how to describe it.
type Finding struct {
	Key       string
	Down      bool
	Title     string
	Cause     string
	Covers    []string // other keys this explains (e.g. the links that cut a device off)
	DeviceID  string
	ServiceID int64
	LinkID    string
}

// Name is a short display name for a key.
func (g *Graph) Name(key string) string {
	switch {
	case isService(key):
		if v := g.svc[serviceOf(key)]; v != nil {
			if v.DeviceName != "" {
				return v.DeviceName + " · " + v.Name
			}
			return v.Name
		}
	case isDevice(key):
		return g.devName(deviceOf(key))
	case isLink(key):
		if l := g.links[linkOf(key)]; l != nil {
			return g.linkName(l)
		}
		return "a link"
	case isApp(key):
		return appOf(key)
	case isHealth(key):
		if h := g.health[key]; h != nil {
			return g.devName(h.DeviceID) + " · " + health.Label(&h.Health)
		}
		return g.devName(healthDevice(key)) + " · " + strings.TrimPrefix(key, keyHealth+healthDevice(key)+"/")
	case isRequest(key):
		if r := g.reqs[requestOf(key)]; r != nil {
			if r.Year > 0 {
				return fmt.Sprintf("%s (%d)", r.Title, r.Year)
			}
			return r.Title
		}
	}
	return key
}

func (g *Graph) devName(id string) string {
	d := g.dev[id]
	if d == nil {
		return id
	}
	for _, s := range []string{d.Name, d.Hostname, d.MgmtIP} {
		if s != "" {
			return s
		}
	}
	if len(d.MACs) > 0 {
		return d.MACs[0]
	}
	return d.ID
}

func (g *Graph) linkName(l *diff.Link) string {
	end := func(e model.Endpoint) string {
		p := e.Interface
		if p == "" {
			p = "?"
		}
		return g.devName(e.DeviceID) + " " + p
	}
	return end(l.A) + " ↔ " + end(l.B)
}

func guestWord(d *diff.Device) string {
	switch d.GuestKind {
	case model.GuestVM:
		return "VM"
	case model.GuestLXC:
		return "LXC"
	case model.GuestContainer:
		return "container"
	case model.GuestApp:
		return "app"
	}
	return "guest"
}

// Check finds whether key is down now.
func (g *Graph) Check(key string) Finding {
	f := g.look(key)
	if f.Down && g.offOnPurpose(key) {
		f.Down = false
	}
	return f
}

// look is Check before the user's word that something may be off.
func (g *Graph) look(key string) Finding {
	switch {
	case isService(key):
		return g.serviceDown(serviceOf(key))
	case isDevice(key):
		return g.deviceDown(deviceOf(key))
	case isLink(key):
		return g.linkFinding(linkOf(key))
	case isApp(key):
		f := Finding{Key: key, Title: appOf(key) + " down"}
		if a := g.apps[appOf(key)]; a != nil {
			if a.Kind != config.MediaCustom { // its name is all there is to say
				f.Title = fmt.Sprintf("%s (%s) down", a.Name, a.Kind)
			}
			f.Down, f.Cause, f.DeviceID, f.ServiceID = a.Status == "down", a.Error, a.DeviceID, a.ServiceID
		}
		return f
	case isHealth(key):
		f := Finding{Key: key, Title: g.Name(key) + " degraded", DeviceID: healthDevice(key)}
		if h := g.health[key]; h != nil {
			// Only "degraded" is a problem; a warning is a notice, never an incident.
			f.Down = h.Status == model.HealthDegraded
			f.Cause = health.Summary(&h.Health)
			switch h.Kind { // a UPS (M21): say what happened
			case model.HealthUPS:
				f.Title = g.devName(h.DeviceID) + " on battery"
				if h.Detail["state"] != model.UPSOnBattery {
					f.Title = g.devName(h.DeviceID) + " output off"
				}
			case model.HealthBattery:
				f.Title = g.devName(h.DeviceID) + " battery low"
			case model.HealthVPN:
				f.Title = g.devName(h.DeviceID) + " VPN " + h.Name + " down"
			}
		}
		return f
	case isRequest(key):
		f := Finding{Key: key, Title: g.Name(key) + " stuck"}
		if r := g.reqs[requestOf(key)]; r != nil {
			f.Title = fmt.Sprintf("%s stuck at %s", g.Name(key), r.Stage)
			f.Down = r.Stuck && r.Stage != "available" && r.Stage != "declined"
			f.Cause = r.Reason
			if a := g.apps[r.StageApp]; a != nil {
				f.DeviceID = a.DeviceID
			}
		}
		return f
	}
	return Finding{Key: key, Title: key}
}

func (g *Graph) serviceDown(id int64) Finding {
	f := Finding{Key: ServiceKey(id), ServiceID: id, Title: g.Name(ServiceKey(id)) + " down"}
	v := g.svc[id]
	if v == nil {
		return f // removed with its device: not a problem any more
	}
	f.DeviceID = v.DeviceID
	f.Down = v.Check.Enabled && v.Check.Status == checks.StatusDown
	f.Cause = v.Check.LastDetail
	return f
}

func (g *Graph) linkFinding(id string) Finding {
	f := Finding{Key: LinkKey(id), LinkID: id, Title: "link down"}
	l := g.links[id]
	if l == nil {
		return f // dropped: not a problem any more
	}
	f.DeviceID = l.A.DeviceID
	f.Title = "link " + g.linkName(l) + " down"
	f.Down = g.linkDown(l)
	switch {
	case g.endDown(l.A) || g.endDown(l.B):
		f.Cause = "the port is reported down"
	case l.Status == diff.LinkDown:
		f.Cause = fmt.Sprintf("not seen for %d cycles", l.Missing)
	}
	return f
}

func (g *Graph) deviceDown(id string) Finding {
	name := g.devName(id)
	f := Finding{Key: DeviceKey(id), DeviceID: id, Title: name + " down"}
	d := g.dev[id]
	if d == nil {
		return f
	}
	switch {
	case !d.Present:
		f.Down, f.Title = true, name+" gone"
		f.Cause = "no source has seen it for a while"
	case d.Status == model.StatusDown && d.IsGuest():
		f.Down, f.Title = true, guestWord(d)+" "+name+" stopped"
		f.Cause = "reported stopped by " + d.Source
	case d.Status == model.StatusDown:
		f.Down, f.Title = true, name+" offline"
		f.Cause = "reported offline by " + d.Source
	default:
		if links, cause := g.cutoff(id); len(links) > 0 {
			f.Down, f.Title, f.Cause = true, name+" unreachable", cause
			for _, l := range links {
				f.Covers = append(f.Covers, LinkKey(l))
			}
		} else if n, ok := g.dark(id); ok {
			f.Down, f.Title = true, name+" not answering"
			if len(g.guests[id]) > 0 {
				f.Cause = fmt.Sprintf("all %d services on it and its guests are failing", n)
			} else {
				f.Cause = fmt.Sprintf("all %d of its services are failing", n)
			}
		}
	}
	return f
}

// cutoff: every link from the device towards the router is down. It returns
// those links and a description, or nothing if any path is still up.
func (g *Graph) cutoff(id string) ([]string, string) {
	parents := g.parents[id]
	if len(parents) == 0 {
		return nil, ""
	}
	var ids, parts []string
	for _, p := range parents {
		var ports []string
		for _, l := range g.linksOf[id] {
			if (l.A.DeviceID == p && l.B.DeviceID == id) || (l.A.DeviceID == id && l.B.DeviceID == p) {
				if !g.onPath(l) {
					continue
				}
				if !g.linkDown(l) {
					return nil, ""
				}
				ids = append(ids, l.ID)
				far := l.A
				if far.DeviceID == id {
					far = l.B
				}
				if far.Interface != "" {
					ports = append(ports, far.Interface)
				}
			}
		}
		s := g.devName(p)
		if len(ports) > 0 {
			sort.Strings(ports)
			s += " " + strings.Join(ports, ", ")
		}
		parts = append(parts, s)
	}
	if len(ids) == 0 {
		return nil, ""
	}
	if len(ids) == 1 {
		return ids, "its link to " + parts[0] + " is down"
	}
	return ids, "its links to " + strings.Join(parts, "; ") + " are down"
}

// dark: every check on the device (and on its guests that aren't stopped) is
// failing. It needs at least two checks; a host needs them on at least two
// devices, so one guest's failure is blamed on that guest, not its host.
func (g *Graph) dark(id string) (int, bool) {
	devs := []string{id}
	for _, gid := range g.guests[id] {
		if gd := g.dev[gid]; gd != nil && gd.Present && gd.Status != model.StatusDown {
			devs = append(devs, gid)
		}
	}
	n, with := 0, 0
	for _, did := range devs {
		has := false
		for _, v := range g.svcsOf[did] {
			c := v.Check
			if !c.Enabled || c.Status == checks.StatusPaused || c.LastTS.IsZero() || g.doorShut(v) {
				continue
			}
			if c.LastOK {
				return 0, false
			}
			n++
			has = true
		}
		if has {
			with++
		}
	}
	if n < 2 || (len(g.guests[id]) > 0 && with < 2) {
		return 0, false
	}
	return n, true
}

// doorShut: v is a name, and what answers for all names there fails. That says nothing about v's own app.
func (g *Graph) doorShut(v *store.Service) bool {
	door := g.svc[g.doorOf[g.front(v)]]
	return door != nil && !door.Check.LastTS.IsZero() && !door.Check.LastOK
}

// chain is key followed by everything it depends on, nearest first.
func (g *Graph) chain(key string) []string {
	out := []string{key}
	seen := map[string]bool{key: true}
	var dev func(id string)
	dev = func(id string) {
		k := DeviceKey(id)
		if id == "" || seen[k] || g.dev[id] == nil {
			return
		}
		seen[k] = true
		out = append(out, k)
		d := g.dev[id]
		if d.IsGuest() {
			dev(d.ParentID)
			return
		}
		if ps := g.parents[id]; len(ps) == 1 {
			dev(ps[0])
		}
	}
	appChain := func(app string) {
		a := g.apps[app]
		if a == nil {
			return
		}
		if a.ServiceID != 0 && g.svc[a.ServiceID] != nil && !seen[ServiceKey(a.ServiceID)] {
			seen[ServiceKey(a.ServiceID)] = true
			out = append(out, ServiceKey(a.ServiceID))
		}
		dev(a.DeviceID)
	}
	switch {
	case isService(key):
		// A check on another address of a media app (a router's port forward)
		// depends on that app: it fails whenever the app does.
		if app := g.aliasOf[serviceOf(key)]; app != "" {
			out = append(out, keyApp+app)
			appChain(app)
			break
		}
		if v := g.svc[serviceOf(key)]; v != nil {
			// A cluster's app is asked at one of the cluster's machines, and its names through the app that answers them all:
			// one problem when that is down, not one per name (decision 0143). The app itself comes last: it is the cause when
			// it is down.
			// A proxy's names depend on it the same way (0169).
			if d := g.dev[v.DeviceID]; d != nil && (d.PortNote == model.PortNoteCluster || g.via[v.ID] != "") {
				at := v
				if door := g.svc[g.doorOf[g.front(v)]]; door != nil {
					at = door
					out = append(out, ServiceKey(door.ID))
					dev(door.DeviceID)
				}
				dev(g.owner(checks.TargetHost(at.Check.Target)))
				dev(g.via[v.ID])
			}
			dev(v.DeviceID)
		}
	case isHealth(key):
		dev(healthDevice(key))
	case isDevice(key):
		seen = map[string]bool{}
		out = out[:0]
		dev(deviceOf(key))
		if len(out) == 0 {
			out = []string{key}
		}
	case isApp(key), isRequest(key):
		app := appOf(key)
		if isRequest(key) {
			r := g.reqs[requestOf(key)]
			if r == nil {
				break
			}
			app = r.StageApp
			if r.Blocked != "" {
				app = r.Blocked
			}
			if app == "" {
				break
			}
			out = append(out, keyApp+app)
		}
		a := g.apps[app]
		if a == nil {
			break
		}
		if a.ServiceID != 0 && g.svc[a.ServiceID] != nil {
			out = append(out, ServiceKey(a.ServiceID))
		}
		dev(a.DeviceID)
	case isLink(key):
		if l := g.links[linkOf(key)]; l != nil {
			up := l.A.DeviceID
			da, oka := g.dist[l.A.DeviceID]
			db, okb := g.dist[l.B.DeviceID]
			if okb && (!oka || db < da) {
				up = l.B.DeviceID
			}
			dev(up)
		}
	}
	return out
}

// Root is the root cause of a problem with key: the topmost thing in its
// dependency chain that is down now. If nothing is down (any more), it is
// key itself, with Down false.
func (g *Graph) Root(key string) Finding {
	root := g.Check(key)
	for _, k := range g.chain(key)[1:] {
		if f := g.Check(k); f.Down {
			root = f
		}
	}
	return root
}

// offOnPurpose: key is a guest that is off and may be, or something that runs in one (decision 0141).
func (g *Graph) offOnPurpose(key string) bool {
	return (isDevice(key) || isService(key) || isApp(key)) && g.off[g.look(key).DeviceID]
}

// Healthy: key is not down any more.
func (g *Graph) Healthy(key string) bool { return !g.Check(key).Down }

// Unlisted: the guest or app key is about is missing from the last list of the
// system it runs on, so it was probably deleted (decision 0124).
func (g *Graph) Unlisted(key string) bool {
	d := g.dev[g.Check(key).DeviceID]
	return d != nil && d.Present && d.Unlisted
}

// removed: key is a device or service that no longer exists (it counts as
// healthy, but it isn't "back").
func (g *Graph) removed(key string) bool {
	switch {
	case isService(key):
		return g.svc[serviceOf(key)] == nil
	case isDevice(key):
		return g.dev[deviceOf(key)] == nil
	}
	return false
}

// uncheckable: key is a service whose device is gone. Its check is paused, so
// it no longer counts as down, but it isn't "back".
func (g *Graph) uncheckable(key string) bool {
	if !isService(key) {
		return false
	}
	v := g.svc[serviceOf(key)]
	if v == nil {
		return false
	}
	d := g.dev[v.DeviceID]
	return d != nil && !d.Present
}

// GroupOf is the device problems with key are grouped under when several
// show up together: a service's device, a guest's host. "" = none.
func (g *Graph) GroupOf(key string) string {
	switch {
	case isService(key):
		if v := g.svc[serviceOf(key)]; v != nil && v.DeviceID != "" {
			// Names fail together when the cluster's way in, the proxy or the DNS server does.
			if f := g.front(v); f != "" {
				return DeviceKey(f)
			}
			return DeviceKey(v.DeviceID)
		}
	case isDevice(key):
		if d := g.dev[deviceOf(key)]; d != nil && d.IsGuest() && d.ParentID != "" {
			return DeviceKey(d.ParentID)
		}
	case isHealth(key):
		// A failing disk and the pool it degrades are one problem with the device.
		if id := healthDevice(key); g.dev[id] != nil {
			return DeviceKey(id)
		}
	case isRequest(key):
		// Requests stuck at the same stage are one problem with that stage.
		if r := g.reqs[requestOf(key)]; r != nil && r.StageApp != "" {
			return keyApp + r.StageApp
		}
	}
	return ""
}

// related lists the checks to re-run before deciding a problem's root cause:
// every check on the host the subject runs on (or the subject's device) and
// on that host's guests.
func (g *Graph) related(key string) (host string, ids []int64) {
	var dev string
	switch {
	case isService(key):
		if v := g.svc[serviceOf(key)]; v != nil {
			dev = v.DeviceID
			if door := g.svc[g.doorOf[g.front(v)]]; door != nil && door.Check.Enabled {
				ids = append(ids, door.Check.ID) // the proxy may be on another host
			}
		}
	case isDevice(key):
		dev = deviceOf(key)
	case isApp(key):
		if a := g.apps[appOf(key)]; a != nil {
			dev = a.DeviceID
		}
	case isHealth(key):
		dev = healthDevice(key)
	}
	d := g.dev[dev]
	if d == nil {
		return "", nil
	}
	if d.IsGuest() && d.ParentID != "" {
		dev = d.ParentID
	}
	for _, id := range append([]string{dev}, g.guests[dev]...) {
		for _, v := range g.svcsOf[id] {
			if v.Check.Enabled && v.Check.Status != checks.StatusPaused && !slices.Contains(ids, v.Check.ID) {
				ids = append(ids, v.Check.ID)
			}
		}
	}
	return dev, ids
}

// deviceMatch lists the names and IDs a device filter is matched against: the
// device's, and for a guest also its host's.
func (g *Graph) deviceNames(id string) []string {
	var out []string
	for depth := 0; id != "" && depth < 3; depth++ {
		d := g.dev[id]
		if d == nil {
			return append(out, id)
		}
		out = append(out, d.ID)
		out = append(out, d.Names()...)
		if !d.IsGuest() {
			break
		}
		id = d.ParentID
	}
	return out
}
