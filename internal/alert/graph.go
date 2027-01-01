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
	behind  map[string][]string // device → the neighbours that reach a router only through it
	apps    map[string]*store.MediaApp
	reqs    map[string]*store.MediaRequest
	aliasOf map[int64]string            // a service at another address of an app (a port forward) → the app
	health  map[string]*diff.HealthItem // health key → item (M7)
	feeds   map[string][]string         // device → the devices that power it (M21 feeds; blast radius only)
	owner   func(string) string         // address → the device that has it
	doorOf  map[string]int64            // cluster or proxy device → the service that answers its names (decisions 0143, 0169)
	via     map[int64]string            // a proxied name's service → its proxy's device (decision 0169)
	off     map[string]bool             // off, and may be (decision 0141): neither they nor what runs on them are a problem
	mayBe   map[string]bool             // machines that may be off (decision 0190): nor are their cables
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
	g.off, g.mayBe = st.OffOnPurpose(), map[string]bool{}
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
	// Now that the checks are known: machines that may be off (decision 0190).
	for id := range st.FineOff {
		if d := g.dev[id]; d != nil && !d.IsGuest() {
			g.mayBe[id] = true
		}
	}
	for id := range st.SwitchedOff(g.answers) {
		g.off[id] = true
	}
	return g
}

// proxies notes which names go through which reverse proxy, and the service at each proxy's own port 443 (decision 0169).
func (g *Graph) proxies(st *diff.State, svcs []store.Service) {
	proxy := map[string]string{} // host → the proxy's device
	for i := range st.Routes {
		if r := &st.Routes[i]; r.Enabled && !r.Tunnel() && !r.OfCluster() && r.DeviceID != "" && proxy[strings.ToLower(r.Host)] == "" {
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
	g.behind = map[string][]string{}
	for id, ps := range g.parents {
		sort.Strings(ps)
		if len(ps) == 1 {
			g.behind[ps[0]] = append(g.behind[ps[0]], id)
		}
	}
}

func (g *Graph) onPath(l *diff.Link) bool {
	return l.Status == diff.LinkUp || g.now.Sub(l.LastSeen) < staleLink
}

// endDown: the port at this end is known and reported down. Nothing reports
// the ports of a device added by hand.
func (g *Graph) endDown(e model.Endpoint) bool {
	if e.Interface == "" {
		return false
	}
	x := g.ifaces[e.DeviceID+"/"+e.Interface]
	return x != nil && x.Source != model.SourceManual && !x.OperUp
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
		} else if n, ok := g.darkBehind(id); ok {
			f.Down, f.Title = true, name+" probably down"
			f.Cause = fmt.Sprintf("none of the %d devices behind it that have checks answers; look at its power first", n)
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

// dark: every check on the device, on its guests that aren't stopped and on
// theirs (containers in a VM) is failing. It needs at least two checks. A host
// needs them in at least two places, itself or a guest with all that runs in
// it, so one guest's failure is blamed on that guest, not its host.
func (g *Graph) dark(id string) (int, bool) {
	n, up := g.tally(id)
	if up {
		return 0, false
	}
	places := min(n, 1)
	for _, gid := range g.guests[id] {
		failing := 0
		for _, did := range g.inside(gid, true) {
			f, up := g.tally(did)
			if up {
				return 0, false
			}
			failing += f
		}
		n += failing
		places += min(failing, 1)
	}
	if n < 2 || (len(g.guests[id]) > 0 && places < 2) {
		return 0, false
	}
	return n, true
}

// inside is the device, its guests and theirs, each once. With running those
// that are stopped or gone are left out, with everything in them.
func (g *Graph) inside(id string, running bool) []string {
	var out []string
	seen := map[string]bool{}
	var add func(id string)
	add = func(id string) {
		d := g.dev[id]
		if d == nil || seen[id] || (running && (!d.Present || d.Status == model.StatusDown)) {
			return
		}
		seen[id] = true
		out = append(out, id)
		for _, gid := range g.guests[id] {
			add(gid)
		}
	}
	add(id)
	return out
}

// tally counts the failing checks on one device; up = one of them answers.
func (g *Graph) tally(id string) (failing int, up bool) {
	for _, v := range g.svcsOf[id] {
		c := v.Check
		if !c.Enabled || c.Status == checks.StatusPaused || c.LastTS.IsZero() || g.doorShut(v) {
			continue
		}
		if c.LastOK {
			return 0, true
		}
		failing++
	}
	return failing, false
}

// sameTime: devices that stopped answering within this time of each other can
// have one cause. The first alert re-runs the checks of the others (related),
// so it doesn't depend on how often each is checked.
const sameTime = 5 * time.Minute

// darkBehind: a device added by hand, such as an unmanaged switch, that
// nothing answers through any more. No source can say it is down, so what is
// plugged into it has to: every check behind it fails, at least two of its
// cables went dark together (one is that device's problem, or the next
// switch's), and what is beside it still answers. It returns how many devices
// went dark together.
func (g *Graph) darkBehind(id string) (int, bool) {
	if g.dev[id].Source != model.SourceManual || len(g.parents[id]) != 1 {
		return 0, false
	}
	if _, up := g.tally(id); up {
		return 0, false
	}
	type cable struct {
		devices int
		since   time.Time // its last device to go dark
	}
	var cables []cable
	var last time.Time
	for _, next := range g.behind[id] {
		var c cable
		for _, did := range g.allBehind(next) {
			failing, up := g.tally(did)
			if up {
				return 0, false
			}
			if failing > 0 && g.tells(did) {
				c.devices++
				c.since = later(c.since, g.failingSince(did))
			}
		}
		if c.devices > 0 {
			cables = append(cables, c)
			last = later(last, c.since)
		}
	}
	// One that was dark long before the last one says nothing about it.
	n, with, first := 0, 0, last
	for _, c := range cables {
		if last.Sub(c.since) > sameTime {
			continue
		}
		n += c.devices
		with++
		if c.since.Before(first) {
			first = c.since
		}
	}
	return n, with >= 2 && g.pathWorks(id, first)
}

// tells: a failing check on the device is about the device. A name fails with
// its proxy too (decision 0169), so it only counts when the proxy's own check
// or another name through it answers.
func (g *Graph) tells(id string) bool {
	return slices.ContainsFunc(g.svcsOf[id], func(v *store.Service) bool {
		c := v.Check
		if !c.Enabled || c.Status == checks.StatusPaused || c.LastTS.IsZero() || c.LastOK {
			return false
		}
		way := g.front(v)
		if way == "" {
			return true
		}
		if door := g.svc[g.doorOf[way]]; door != nil {
			return door.Check.LastOK
		}
		for _, o := range g.svc {
			if o.Check.Enabled && o.Check.LastOK && g.front(o) == way {
				return true
			}
		}
		return false
	})
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// failingSince is when the last of the device's failing checks began to fail.
func (g *Graph) failingSince(id string) (t time.Time) {
	for _, v := range g.svcsOf[id] {
		switch c := v.Check; {
		case !c.Enabled || c.LastOK || c.Status == checks.StatusPaused:
		case c.Status == checks.StatusDown:
			t = later(t, c.Since)
		default: // not down yet: it began one or two tries ago
			t = later(t, c.LastTS)
		}
	}
	return t
}

// pathWorks: the trouble starts at the device, not above it. The nearest
// thing above it with other checks on or behind it has one that answered
// since. Without any other check there is nothing to say otherwise.
func (g *Graph) pathWorks(id string, since time.Time) bool {
	beside := g.beside(id)
	for _, v := range beside {
		if v.Check.LastOK && !v.Check.LastTS.Before(since) {
			return true
		}
	}
	return len(beside) == 0
}

// beside is the checks on and behind the nearest device above this one that
// has any, without those behind the device itself.
func (g *Graph) beside(id string) (out []*store.Service) {
	own := map[string]bool{}
	for len(out) == 0 && len(g.parents[id]) == 1 {
		for _, did := range g.allBehind(id) {
			own[did] = true
		}
		id = g.parents[id][0]
		for _, did := range g.allBehind(id) {
			if own[did] {
				continue
			}
			for _, v := range g.svcsOf[did] {
				if v.Check.Enabled && v.Check.Status != checks.StatusPaused && !v.Check.LastTS.IsZero() {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// allBehind is the device, its running guests (and theirs) and everything that
// reaches a router only through it. Each has one place in the tree, so this ends.
func (g *Graph) allBehind(id string) []string {
	out := []string{id}
	for _, gid := range g.guests[id] {
		if gd := g.dev[gid]; gd != nil && gd.Present && gd.Status != model.StatusDown {
			out = append(out, g.allBehind(gid)...)
		}
	}
	for _, next := range g.behind[id] {
		out = append(out, g.allBehind(next)...)
	}
	return out
}

// lostSight: a device added by hand that no check can vouch for: nothing on or
// behind it answers, and something there fails or is gone. If it doesn't count
// as down any more, that isn't because it is back.
func (g *Graph) lostSight(id string) bool {
	if d := g.dev[id]; d == nil || d.Source != model.SourceManual {
		return false
	}
	lost := false
	for _, did := range g.allBehind(id) {
		failing, up := g.tally(did)
		if up {
			return false
		}
		if failing > 0 || (!g.dev[did].Present && len(g.svcsOf[did]) > 0) {
			lost = true
		}
	}
	return lost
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
		if h := g.attachedTo(id); h != "" {
			dev(h)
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

// attachedTo is the machine a USB device is plugged into and goes down with,
// as a guest does with its host (the source gives it no ParentID). "" for a
// guest, a machine that is gone or is a guest, and a device with a network path
// of its own.
func (g *Graph) attachedTo(id string) string {
	h := g.pluggedInto(id)
	if h == "" || !g.dev[h].Present {
		return ""
	}
	return h
}

// pluggedInto is attachedTo, also when that machine is gone: one that is off on
// purpose may be.
func (g *Graph) pluggedInto(id string) string {
	d := g.dev[id]
	if d == nil || d.IsGuest() || len(g.parents[id]) > 0 {
		return ""
	}
	if h := g.dev[d.AttachedID]; h != nil && !h.IsGuest() {
		return h.ID
	}
	return ""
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

// offOnPurpose: key is something that is off and may be, or runs in it (decisions 0141, 0190). A USB device is quiet
// while its machine is off, not while it is on (so not mayBe); a printer's health while the printer or its machine is.
func (g *Graph) offOnPurpose(key string) bool {
	switch {
	case isDevice(key):
		return g.off[deviceOf(key)] || g.mayBe[deviceOf(key)] || g.off[g.pluggedInto(deviceOf(key))]
	case isHealth(key):
		id := healthDevice(key)
		return g.health[key] != nil && g.health[key].Kind == model.HealthPrinter && (g.off[id] || g.off[g.pluggedInto(id)])
	case isService(key), isApp(key):
		return g.off[g.look(key).DeviceID]
	case isLink(key):
		l := g.links[linkOf(key)]
		return l != nil && (g.mayBe[l.A.DeviceID] || g.mayBe[l.B.DeviceID])
	}
	return false
}

// accepted: key is a health item in trouble that the user said is fine as it is (decision 0190).
func (g *Graph) accepted(key string) bool {
	h := g.health[key]
	return h != nil && h.Was != ""
}

// answers says whether checks on a device fail, and whether one answers.
func (g *Graph) answers(id string) (failing, answering bool) {
	n, up := g.tally(id)
	return n > 0, up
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
// show up together: a service's device, a guest's host, a USB device's machine.
// "" = none.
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
		if h := g.attachedTo(deviceOf(key)); h != "" {
			return DeviceKey(h)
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

// under: the problem is on that device or on something that runs on it.
func (g *Graph) under(key, device string) bool {
	seen := map[string]bool{}
	for key = g.GroupOf(key); key != "" && !seen[key]; key = g.GroupOf(key) {
		if key == device {
			return true
		}
		seen[key] = true
	}
	return false
}

// hostOf is the machine a guest runs on in the end: for a container in a VM
// the VM's host. Anything else is its own.
func (g *Graph) hostOf(id string) string {
	for seen := map[string]bool{}; !seen[id]; {
		seen[id] = true
		if d := g.dev[id]; d != nil && d.IsGuest() && g.dev[d.ParentID] != nil {
			id = d.ParentID
		}
	}
	return id
}

// besideChecks: how many checks beside a device added by hand are run again.
// One that answers is enough; the rest is for one that just stopped by itself.
const besideChecks = 5

// related lists the checks to re-run before deciding a problem's root cause:
// every check on the host the subject runs on (or the subject's device), on
// that host's guests and on theirs. Behind a device added by hand: on everything behind
// the topmost one, and a few beside it, because only those can tell whether it
// works (darkBehind).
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
	if h := g.hostOf(dev); h != dev {
		dev = h
	} else if h := g.attachedTo(dev); h != "" {
		dev = h
	}
	devs := g.inside(dev, false)
	top := ""
	for id := dev; len(g.parents[id]) == 1; id = g.parents[id][0] {
		if g.dev[id].Source == model.SourceManual {
			top = id
		}
	}
	if top != "" {
		dev, devs = top, g.allBehind(top)
		n := 0
		for _, v := range g.beside(top) {
			if n < besideChecks && v.Check.LastOK {
				ids = append(ids, v.Check.ID)
				n++
			}
		}
	}
	for _, id := range devs {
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
