package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/portmap"
	"github.com/Bestbow35/rackward/internal/store"
)

// The port map export (decision 0044): GET /api/portmap gathers every link,
// rack cable, port, wall jack and suggestion into internal/portmap's Map.

// pmKey names a port: a device's interface, or a port of rack hardware that is
// no device (a patch panel).
type pmKey struct {
	dev  string
	item int64
	port string // "" = the port isn't known
}

func (k pmKey) known() bool { return k.port != "" }

// pmSide is one end of a cable while the map is built.
type pmSide struct {
	key  pmKey
	end  portmap.End
	kind string // router, switch, patch, exit… : decides which end is written first
}

type pmCable struct {
	a, b pmSide
	c    portmap.Cable
}

type pmRun struct {
	a, b pmSide
	r    portmap.Run
	over []*pmCable
}

type pmBuild struct {
	ix     *index
	places map[string]string // device → rack · unit
	items  map[int64]store.RackItem
	racks  map[int64]string // item → rack · unit
	cables []*pmCable
	runs   []*pmRun
	// The gear library's words for a port, and an item's network sockets (decision 0119).
	socket  func(it store.RackItem, port string) string
	sockets func(it store.RackItem) []gear.Port
}

var pmTypes = map[model.InterfaceKind]string{model.IfRJ45: "RJ45", model.IfSFP: "SFP", model.IfSFPPlus: "SFP+",
	model.IfSFP28: "SFP28", model.IfQSFP: "QSFP", model.IfEthernet: "Ethernet"}

var pmFound = map[model.LinkSource]string{model.LinkLLDP: portmap.FoundLLDP, model.LinkLACP: portmap.FoundLACP,
	model.LinkFDB: portmap.FoundMAC, model.LinkManual: portmap.FoundManual}

// pmRank orders a cable's two ends: from the network outwards.
func pmRank(kind string) int {
	order := []string{string(model.KindRouter), string(model.KindSwitch), "patch", string(model.KindUnmanaged),
		string(model.KindAP), string(model.KindServer), string(model.KindNAS)}
	if i := slices.Index(order, kind); i >= 0 {
		return i
	}
	if kind == "exit" {
		return len(order) + 2
	}
	return len(order) + 1
}

// linkSide is one end of a discovered or hand-added link.
func (b *pmBuild) linkSide(e model.Endpoint) pmSide {
	d := b.ix.devices[e.DeviceID]
	s := pmSide{key: pmKey{dev: e.DeviceID}, end: portmap.End{Device: e.DeviceID, Where: b.places[e.DeviceID]}}
	if d != nil {
		s.end.Device, s.kind = displayName(d), string(d.Kind)
	}
	// An end known only as a bond doesn't say which port the cable is in.
	if x := b.ix.ifaces[e.DeviceID+"/"+e.Interface]; x != nil && x.Kind != model.IfBond {
		s.key.port, s.end.Port = x.Name, x.Display()
	} else if x == nil && e.Interface != "" {
		s.key.port, s.end.Port = e.Interface, e.Interface
	}
	return s
}

// panelPort names a socket on labels and in the port map. Only the printed
// number carries the panel ID. Cables and passThrough still use "7" and "r7".
func panelPort(it store.RackItem, key string) (number, side string) {
	if n, ok := strings.CutPrefix(key, "r"); ok {
		return it.PanelID + n, "back"
	}
	return it.PanelID + key, "front"
}

// A linked device keeps its own socket names unless its panel has a printed ID.
func (b *pmBuild) portName(it store.RackItem, key string) string {
	if it.Kind == "patch" && (it.PanelID != "" || b.ix.devices[it.DeviceID] == nil) {
		number, side := panelPort(it, key)
		return number + " " + side
	}
	return cmp.Or(b.socket(it, key), key)
}

// itemSide is one end of a cable drawn in a rack.
func (b *pmBuild) itemSide(id int64, port string) pmSide {
	it := b.items[id]
	if it.DeviceID != "" {
		if d := b.ix.devices[it.DeviceID]; d != nil {
			s := pmSide{key: pmKey{dev: d.ID, port: port}, kind: string(d.Kind),
				end: portmap.End{Device: displayName(d), Port: port, Where: b.racks[id]}}
			if x := b.ix.portByLabel(d.ID, port); x != nil {
				s.key.port, s.end.Port = x.Name, x.Display()
			} else {
				s.end.Port = b.portName(it, port)
			}
			return s
		}
	}
	return pmSide{key: pmKey{item: id, port: port}, kind: it.Kind,
		end: portmap.End{Device: cmp.Or(it.Label, it.Model, it.Kind), Port: b.portName(it, port), Where: b.racks[id]}}
}

func sameEnds(c *pmCable, x, y pmKey) bool {
	return x.known() && y.known() && (c.a.key == x && c.b.key == y || c.a.key == y && c.b.key == x)
}

// passThrough is the other face of a patch panel's port.
func (b *pmBuild) passThrough(k pmKey) (pmKey, bool) {
	if k.item == 0 || b.items[k.item].Kind != "patch" {
		return k, false
	}
	if n, ok := strings.CutPrefix(k.port, "r"); ok {
		return pmKey{item: k.item, port: n}, true
	}
	return pmKey{item: k.item, port: "r" + k.port}, true
}

// route finds the drawn cords a link travels over: those on either end's port,
// followed through patch panels. clash: a cord on one of the ports goes
// straight to some other device port, so the drawing and the link disagree.
func (b *pmBuild) route(drawn []*pmCable, x, y pmKey) (over []*pmCable, clash bool) {
	seen := map[*pmCable]bool{}
	for _, from := range []pmKey{x, y} {
		if !from.known() {
			continue
		}
		todo := []pmKey{from}
		for hops := 0; len(todo) > 0 && hops < 32; hops++ {
			k := todo[0]
			todo = todo[1:]
			for _, c := range drawn {
				var far pmKey
				switch k {
				case c.a.key:
					far = c.b.key
				case c.b.key:
					far = c.a.key
				default:
					continue
				}
				if hops == 0 && far.dev != "" && far != x && far != y {
					clash = true
				}
				if !seen[c] {
					seen[c] = true
					over = append(over, c)
				}
				if next, ok := b.passThrough(far); ok {
					todo = append(todo, next)
				}
			}
		}
	}
	return over, clash
}

func bondText(ix *index, e model.Endpoint, device string) string {
	bond := e.Bond
	if x := ix.ifaces[e.DeviceID+"/"+e.Interface]; x != nil && bond == "" && x.Kind == model.IfBond {
		bond = x.Name
	}
	if bond == "" {
		return ""
	}
	return device + " " + bond
}

func wireless(ix *index, e model.Endpoint) bool {
	x := ix.ifaces[e.DeviceID+"/"+e.Interface]
	return x != nil && x.Kind == model.IfWireless
}

// addCables works out every wire from the rack drawings and the links.
func (b *pmBuild) addCables(rackCables []store.RackCable) {
	var drawn []*pmCable
	byLink := map[string][]*pmCable{}
	for _, rc := range rackCables {
		if _, ok := b.items[rc.AItem]; !ok {
			continue
		}
		c := &pmCable{a: b.itemSide(rc.AItem, rc.APort),
			c: portmap.Cable{Found: portmap.FoundRack, SpeedMbps: rc.SpeedMbps, Media: rc.Media, Color: rc.Color, Label: rc.Label}}
		switch _, ok := b.items[rc.BItem]; {
		case ok:
			c.b = b.itemSide(rc.BItem, rc.BPort)
		case rc.Exit != "":
			c.b = pmSide{end: portmap.End{Device: rc.Exit}, kind: "exit"}
			c.c.Leaves = true
		default:
			continue
		}
		b.cables = append(b.cables, c)
		if rc.LinkID != "" {
			byLink[rc.LinkID] = append(byLink[rc.LinkID], c)
		} else {
			drawn = append(drawn, c)
		}
	}

	merged := map[*pmCable]bool{}
	for i := range b.ix.st.Links {
		l := &b.ix.st.Links[i]
		if logicalLink(b.ix, l.A, l.B) || wireless(b.ix, l.A) || wireless(b.ix, l.B) {
			continue // a bond isn't a cable, and neither is the air
		}
		dto := b.ix.link(l)
		x, y := b.linkSide(l.A), b.linkSide(l.B)
		found := cmp.Or(pmFound[l.Source], string(l.Source))
		var lags []string
		for _, t := range []string{bondText(b.ix, l.A, x.end.Device), bondText(b.ix, l.B, y.end.Device)} {
			if t != "" {
				lags = append(lags, t)
			}
		}
		lag := strings.Join(lags, " + ")
		// seen puts what discovery knows on a drawn cable.
		seen := func(c *pmCable) {
			c.c.Status, c.c.Found, c.c.LAG = l.Status, found, lag
			if dto.SpeedMbps > 0 {
				c.c.SpeedMbps = dto.SpeedMbps
			}
		}
		run := func(over []*pmCable) {
			b.runs = append(b.runs, &pmRun{a: x, b: y, over: over,
				r: portmap.Run{SpeedMbps: dto.SpeedMbps, Status: l.Status, Found: found, LAG: lag}})
		}

		// Cords drawn for this very link.
		if cs := byLink[l.ID]; len(cs) > 0 {
			if len(cs) == 1 && sameEnds(cs[0], x.key, y.key) {
				seen(cs[0])
				continue
			}
			for _, c := range cs {
				c.c.Status = l.Status
			}
			run(cs)
			continue
		}
		// A cord drawn between the same two ports is the same wire.
		if i := slices.IndexFunc(drawn, func(c *pmCable) bool { return !merged[c] && sameEnds(c, x.key, y.key) }); i >= 0 {
			merged[drawn[i]] = true
			seen(drawn[i])
			continue
		}
		over, clash := b.route(drawn, x.key, y.key)
		if len(over) > 0 && !clash {
			run(over)
			continue
		}
		c := &pmCable{a: x, b: y, c: portmap.Cable{Found: found}}
		seen(c)
		if clash {
			c.c.Note = "the rack drawing has another cable on one of these ports"
		}
		b.cables = append(b.cables, c)
	}
}

// number orients, sorts and names the cables.
func (b *pmBuild) number() {
	order := func(s pmSide) (string, int, string) {
		idx := 0
		if x := b.ix.ifaces[s.key.dev+"/"+s.key.port]; x != nil {
			idx = x.PortIndex
		} else if n, err := strconv.Atoi(strings.TrimPrefix(s.key.port, "r")); err == nil {
			idx = n
		}
		// Editing a panel ID must not renumber the cable references.
		return strings.ToLower(s.end.Device), idx, strings.TrimPrefix(s.end.Port, b.items[s.key.item].PanelID)
	}
	compare := func(x, y pmSide) int {
		xd, xi, xp := order(x)
		yd, yi, yp := order(y)
		return cmp.Or(pmRank(x.kind)-pmRank(y.kind), strings.Compare(xd, yd), xi-yi, strings.Compare(xp, yp))
	}
	for _, c := range b.cables {
		if compare(c.b, c.a) < 0 {
			c.a, c.b = c.b, c.a
		}
		c.c.A, c.c.B = c.a.end, c.b.end
	}
	slices.SortStableFunc(b.cables, func(x, y *pmCable) int { return cmp.Or(compare(x.a, y.a), compare(x.b, y.b)) })
	for i, c := range b.cables {
		c.c.Ref = "C" + strconv.Itoa(i+1)
	}
	for _, r := range b.runs {
		if compare(r.b, r.a) < 0 {
			r.a, r.b = r.b, r.a
		}
		r.r.A, r.r.B = r.a.end, r.b.end
		slices.SortStableFunc(r.over, func(x, y *pmCable) int { return cmp.Or(compare(x.a, y.a), compare(x.b, y.b)) })
		for _, c := range r.over {
			r.r.Over = append(r.r.Over, c.c.Ref)
		}
	}
	slices.SortStableFunc(b.runs, func(x, y *pmRun) int { return cmp.Or(compare(x.a, y.a), compare(x.b, y.b)) })
}

// plugs is what's on one port.
func (b *pmBuild) plugs(k pmKey) (cables, connected []portmap.Plug) {
	for _, c := range b.cables {
		switch k {
		case c.a.key:
			cables = append(cables, portmap.Plug{Ref: c.c.Ref, To: c.b.end})
			if c.c.Found != portmap.FoundRack {
				connected = append(connected, portmap.Plug{To: c.b.end})
			}
		case c.b.key:
			cables = append(cables, portmap.Plug{Ref: c.c.Ref, To: c.a.end})
			if c.c.Found != portmap.FoundRack {
				connected = append(connected, portmap.Plug{To: c.a.end})
			}
		}
	}
	for _, r := range b.runs {
		switch k {
		case r.a.key:
			connected = append(connected, portmap.Plug{To: r.b.end, Over: r.r.Over})
		case r.b.key:
			connected = append(connected, portmap.Plug{To: r.a.end, Over: r.r.Over})
		}
	}
	return cables, connected
}

// carried says which connections travel over the cords on a port.
func (b *pmBuild) carried(k pmKey) []string {
	var out []string
	for _, r := range b.runs {
		if slices.ContainsFunc(r.over, func(c *pmCable) bool { return c.a.key == k || c.b.key == k }) {
			out = append(out, "carries "+r.r.A.Text()+" <-> "+r.r.B.Text())
		}
	}
	return out
}

// settle gives a cord the state and speed of the one connection it carries.
func (b *pmBuild) settle() {
	over := map[*pmCable][]*pmRun{}
	for _, r := range b.runs {
		for _, c := range r.over {
			over[c] = append(over[c], r)
		}
	}
	for c, rs := range over {
		if len(rs) != 1 {
			continue
		}
		if c.c.Status == "" {
			c.c.Status = rs[0].r.Status
		}
		if c.c.SpeedMbps == 0 {
			c.c.SpeedMbps = rs[0].r.SpeedMbps
		}
	}
}

// peers are the links on a bond, as seen from the device that has it.
func (b *pmBuild) peers(dev, bond string) []string {
	var out []string
	for _, l := range b.ix.deviceLinks(dev) {
		if l.Local.Interface != bond {
			continue
		}
		far := b.ix.devices[l.Remote.DeviceID]
		if far == nil {
			continue
		}
		t := displayName(far)
		if l.Remote.Label != "" {
			t += " · " + l.Remote.Label
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out
}

func (s *server) buildPortMap(ctx context.Context, only string) (*portmap.Map, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	ix := newIndex(st)
	s.namePorts(ctx, ix)
	places, err := s.rackPlaces(ctx)
	if err != nil {
		return nil, err
	}
	b := &pmBuild{ix: ix, places: places, items: map[int64]store.RackItem{}, racks: map[int64]string{},
		socket: func(it store.RackItem, port string) string { return s.socketText(ctx, it, port) },
		sockets: func(it store.RackItem) []gear.Port {
			g, parts := s.itemGear(ctx, it)
			if g == nil {
				return nil
			}
			return slices.DeleteFunc(s.gear.Place(g, parts).All(), func(p gear.Port) bool { return !p.Network() })
		}}
	var racks []store.Rack
	var rooms []store.HomeRoom
	var rackCables []store.RackCable
	if rd, ok := s.data.(RackData); ok {
		if racks, rooms, err = racksAndRooms(ctx, rd); err != nil {
			return nil, err
		}
		if rackCables, err = rd.RackCables(ctx); err != nil {
			return nil, err
		}
	}
	placedGear(racks, rooms, func(it store.RackItem, where string) { b.items[it.ID], b.racks[it.ID] = it, where })
	b.addCables(rackCables)
	b.settle()
	b.number()

	notes := map[pmKey][]string{}
	if md, ok := s.data.(ManualData); ok {
		list, err := md.Suggestions(ctx, false)
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			if !x.Present {
				continue
			}
			var seen []string
			for _, id := range x.Devices {
				if d := ix.devices[id]; d != nil {
					seen = append(seen, displayName(d))
				}
			}
			if x.Unknown > 0 {
				seen = append(seen, fmt.Sprintf("%d unknown", x.Unknown))
			}
			k := pmKey{dev: x.DeviceID, port: x.Port}
			notes[k] = append(notes[k], "possible unmanaged switch here: "+strings.Join(seen, ", "))
		}
	}
	jacks := s.jacksAt(ctx)

	out := &portmap.Map{Generated: time.Now(), Version: s.build.Version}
	devices := make([]*diff.Device, 0, len(st.Devices))
	for i := range st.Devices {
		if d := &st.Devices[i]; !d.IsGuest() && (only == "" || d.ID == only) {
			devices = append(devices, d)
		}
	}
	slices.SortStableFunc(devices, func(x, y *diff.Device) int {
		return cmp.Or(pmRank(string(x.Kind))-pmRank(string(y.Kind)),
			strings.Compare(strings.ToLower(displayName(x)), strings.ToLower(displayName(y))))
	})
	for _, d := range devices {
		pd := portmap.Device{Name: displayName(d), Kind: string(d.Kind), Address: d.MgmtIP, Where: places[d.ID],
			Model: cmp.Or(s.modelName(ctx, d), strings.TrimSpace(d.Vendor+" "+d.Model))}
		ifs := slices.Clone(ix.byDev[d.ID])
		slices.SortStableFunc(ifs, func(x, y *model.Interface) int {
			return cmp.Or(x.PortIndex-y.PortIndex, naturalCompare(x.Name, y.Name))
		})
		listed := map[pmKey]bool{}
		bonded := map[string]bool{} // bonds whose links their ports explain
		for _, x := range ifs {
			if x.Name == "" || !x.Kind.IsPhysical() {
				continue
			}
			k := pmKey{dev: d.ID, port: x.Name}
			listed[k] = true
			up := x.OperUp
			p := portmap.Port{Name: x.Display(), Type: pmTypes[x.Kind], Up: &up, VLAN: x.NativeVLAN, Tagged: x.TaggedVLANs,
				AllVLANs: x.VLANAll, PoEWatts: x.PoEWatts, LAG: x.BondParent, Notes: notes[k]}
			if up {
				p.SpeedMbps = x.SpeedMbps
			}
			p.Cables, p.Connected = b.plugs(k)
			if x.BondParent != "" {
				if peers := b.peers(d.ID, x.BondParent); len(peers) > 0 {
					bonded[x.BondParent] = true
					if len(p.Connected) == 0 {
						p.Bonded = true
						p.Notes = append(p.Notes, x.BondParent+" reaches "+strings.Join(peers, ", ")+
							" (which cable is in which port isn't known)")
					}
				}
			}
			for _, j := range jacks[d.ID+"/"+x.Name] {
				p.Jacks = append(p.Jacks, j.Floor+" · "+j.Jack)
			}
			pd.Ports = append(pd.Ports, p)
		}
		// Ports the rack drawing names that the device doesn't report, and
		// ends whose port isn't known.
		var extra []pmKey
		unplaced := func(mine, far pmSide) {
			switch {
			case mine.key.dev != d.ID:
			case !mine.key.known():
				if bonded[bondOf(ix, d.ID, far)] {
					return // the bond's ports say what it reaches
				}
				pd.Unplaced = append(pd.Unplaced, far.end)
			case !listed[mine.key] && !slices.Contains(extra, mine.key):
				extra = append(extra, mine.key)
			}
		}
		for _, c := range b.cables {
			unplaced(c.a, c.b)
			unplaced(c.b, c.a)
		}
		for _, r := range b.runs {
			unplaced(r.a, r.b)
			unplaced(r.b, r.a)
		}
		slices.SortFunc(extra, func(x, y pmKey) int { return naturalCompare(x.port, y.port) })
		for _, k := range extra {
			p := portmap.Port{Name: k.port}
			for _, it := range b.items {
				if it.DeviceID == d.ID {
					p.Name = b.portName(it, k.port)
				}
			}
			p.Cables, p.Connected = b.plugs(k)
			pd.Ports = append(pd.Ports, p)
		}
		// A device with no ports is in the cable list only; one that is gone
		// with nothing on it isn't part of the lab any more.
		used, unknown, _ := pd.Counts()
		if (len(pd.Ports) == 0 || !d.Present && used+unknown == 0) && only == "" {
			continue
		}
		out.Devices = append(out.Devices, pd)
	}

	if only == "" {
		var places [][]store.RackItem
		for _, rk := range racks {
			places = append(places, slices.SortedStableFunc(slices.Values(rk.Items), func(x, y store.RackItem) int { return y.Position - x.Position }))
		}
		for _, rm := range rooms {
			places = append(places, rm.Items)
		}
		for _, items := range places {
			for _, it := range items {
				if it.DeviceID != "" {
					continue
				}
				if pd, ok := b.hardware(it); ok {
					out.Devices = append(out.Devices, pd)
				}
			}
		}
	}

	touches := func(x, y pmSide) bool { return only == "" || x.key.dev == only || y.key.dev == only }
	keep := map[*pmCable]bool{}
	for _, r := range b.runs {
		if touches(r.a, r.b) {
			out.Runs = append(out.Runs, r.r)
			for _, c := range r.over {
				keep[c] = true
			}
		}
	}
	for _, c := range b.cables {
		if touches(c.a, c.b) || keep[c] {
			out.Cables = append(out.Cables, c.c)
		}
	}
	if only != "" {
		if d := ix.devices[only]; d != nil {
			out.Device = displayName(d)
		}
	}
	return out, nil
}

// hardware is rack hardware that is no device: a patch panel with every port, an
// exact model with its network ports, anything else with the ports that have a cable.
func (b *pmBuild) hardware(it store.RackItem) (portmap.Device, bool) {
	panel := it.Kind == "patch"
	pd := portmap.Device{Name: cmp.Or(it.Label, it.Model, it.Kind), Kind: it.Kind, Model: it.Model, Where: b.racks[it.ID],
		Panel: panel}
	if panel {
		pd.Kind = "patch panel"
	}
	var names []string
	if panel {
		for n := 1; n <= it.Ports; n++ {
			names = append(names, strconv.Itoa(n), "r"+strconv.Itoa(n))
		}
	}
	types := map[string]string{}
	if !panel {
		for _, x := range b.sockets(it) {
			names, types[x.Key] = append(names, x.Key), strings.ToUpper(x.Type)
		}
	}
	known := len(names) // in the model's order
	for _, c := range b.cables {
		for _, k := range []pmKey{c.a.key, c.b.key} {
			if k.item == it.ID && !slices.Contains(names, k.port) {
				names = append(names, k.port)
			}
		}
	}
	if !panel {
		slices.SortFunc(names[known:], naturalCompare)
	}
	for _, n := range names {
		k := pmKey{item: it.ID, port: n}
		p := portmap.Port{Name: b.itemSide(it.ID, n).end.Port, Type: types[n], Notes: b.carried(k)}
		p.Cables, p.Connected = b.plugs(k)
		pd.Ports = append(pd.Ports, p)
	}
	return pd, len(pd.Ports) > 0
}

// bondOf is the bond a link to far ends on, "" if none.
func bondOf(ix *index, dev string, far pmSide) string {
	for _, l := range ix.deviceLinks(dev) {
		if l.Remote.DeviceID == far.key.dev {
			if x := ix.ifaces[dev+"/"+l.Local.Interface]; x != nil && x.Kind == model.IfBond {
				return x.Name
			}
		}
	}
	return ""
}

// naturalCompare orders names with numbers in them by their value: eth2 before
// eth10.
func naturalCompare(a, b string) int {
	for a != "" && b != "" {
		na, nb := digits(a), digits(b)
		if na > 0 && nb > 0 {
			x, y := strings.TrimLeft(a[:na], "0"), strings.TrimLeft(b[:nb], "0")
			if c := cmp.Or(len(x)-len(y), strings.Compare(x, y)); c != 0 {
				return c
			}
			a, b = a[na:], b[nb:]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return len(a) - len(b)
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// fileName keeps a device's name usable in a file name on any system.
func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_') {
			return r
		}
		return '-'
	}, s)
	s = strings.Trim(s, "-.")
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// GET /api/portmap?format=pdf|csv|cables[&device=<id>]
func (s *server) portMap(w http.ResponseWriter, r *http.Request) {
	format := cmp.Or(r.URL.Query().Get("format"), "pdf")
	var ext string
	kind, mime := "", "text/csv; charset=utf-8"
	var draw func(*portmap.Map) ([]byte, error)
	switch format {
	case "pdf":
		ext, mime, draw = ".pdf", "application/pdf", portmap.PDF
	case "csv":
		ext, kind, draw = ".csv", "-ports", portmap.PortsCSV
	case "cables":
		ext, kind, draw = ".csv", "-cables", portmap.CablesCSV
	default:
		writeError(w, http.StatusBadRequest, "format is pdf, csv (a row per port) or cables (a row per cable)")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	m, err := s.buildPortMap(ctx, r.URL.Query().Get("device"))
	if err != nil {
		s.log.Error("api: port map", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the port map")
		return
	}
	only := r.URL.Query().Get("device")
	if only != "" && m.Device == "" {
		writeError(w, http.StatusNotFound, "no such device")
		return
	}
	body, err := draw(m)
	if err != nil {
		s.log.Error("api: port map", "format", format, "err", err)
		writeError(w, http.StatusInternalServerError, "could not write the port map")
		return
	}
	name := "rackward-port-map"
	if n := fileName(m.Device); n != "" {
		name += "-" + n
	}
	name += "-" + m.Generated.Format("2006-01-02") + kind + ext
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(name))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
