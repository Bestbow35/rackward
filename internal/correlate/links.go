package correlate

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// end is one side of a candidate link.
type end struct {
	dev, port string // port "" = unknown
}

type cand struct {
	a, b     end
	src      model.LinkSource
	conf     int
	evidence []string
}

// obs is one LLDP observation after resolution.
type obs struct {
	dev, port   string // reporter
	rdev, rport string // resolved neighbour (rport may be "")
	raw         model.Neighbor
}

func (s *state) links(res *Result) {
	var cands []cand
	covered := map[end]bool{} // ports with manual/LLDP/LACP evidence: no FDB guessing there
	s.nbrPorts, s.wifiMACs = map[end]bool{}, map[string]bool{}
	s.readTraffic()

	// 0. Manual links (M8) take their ports first.
	manual := s.manualLinks()
	for _, c := range manual {
		cands = append(cands, c)
		for _, e := range []end{c.a, c.b} {
			if e.port != "" {
				covered[e] = true
			}
		}
	}

	// 1–2. LLDP.
	meshed := map[string]bool{} // on another access point's Wi-Fi, so its port is free to feed one
	for si, sn := range s.snaps {
		for _, w := range sn.WiFi {
			for _, c := range w.Clients {
				s.wifiMACs[c.MAC] = true
				if ri, ok := s.byKey[key(si, c.DeviceKey)]; ok {
					meshed[s.recs[ri].id] = true
				}
			}
		}
	}
	var all []obs
	for si, sn := range s.snaps {
		for _, n := range sn.Neighbors {
			ri, ok := s.byKey[key(si, n.DeviceKey)]
			if !ok {
				continue
			}
			o := obs{dev: s.recs[ri].id, port: n.LocalPort, raw: n}
			if p := s.port(o.dev, n.LocalPort); p != nil {
				o.port = p.Name
			}
			o.rdev = s.resolveNeighbor(n)
			if o.rdev != o.dev && (o.rdev != "" || !s.isSelf(o.dev, n)) {
				s.nbrPorts[end{o.dev, o.port}] = true // the bond too, when that is what was reported: the MAC table can be on it
			}
			o.port = s.onlyMember(o.dev, o.port)
			if o.rdev == o.dev || (o.rdev == "" && s.isSelf(o.dev, n)) {
				s.notes = append(s.notes, fmt.Sprintf("dropped self-neighbour: %s %s reports itself (chassis %s)",
					s.name(o.dev), o.port, n.ChassisID))
				continue
			}
			if o.rdev == "" {
				res.Unresolved = append(res.Unresolved, Unresolved{
					DeviceID: o.dev, Port: o.port, Kind: "lldp",
					Detail: fmt.Sprintf("chassis %s port %s sysname %q not a known device", n.ChassisID, n.PortID, n.SysName),
				})
				continue
			}
			if !meshed[o.dev] && !meshed[o.rdev] && s.onePortAP(o.dev) && s.onePortAP(o.rdev) {
				s.notes = append(s.notes, fmt.Sprintf("no cable %s %s → %s: each is an access point with one port, so a switch in between passes LLDP on",
					s.name(o.dev), o.port, s.name(o.rdev)))
				continue
			}
			o.rport = s.onlyMember(o.rdev, s.resolvePort(o.rdev, n))
			all = append(all, o)
			covered[end{o.dev, o.port}] = true
		}
	}
	cands = append(cands, s.pairLLDP(all)...)

	// 3. LACP partner → bond.
	for _, id := range s.order {
		for _, i := range s.ifaces[id] {
			if i.LACPPartner == "" || i.Name == "" {
				continue
			}
			r := s.owner(i.LACPPartner)
			if r == "" || r == id {
				if r == "" {
					res.Unresolved = append(res.Unresolved, Unresolved{
						DeviceID: id, Port: i.Name, Kind: "lacp",
						Detail: "LACP partner " + i.LACPPartner + " is not a known device",
					})
				}
				continue
			}
			rport := ""
			if ri, ok := s.ifByMAC[i.LACPPartner]; ok && ri.DeviceID == r {
				rport = ri.Name
				if ri.BondParent != "" {
					rport = ri.BondParent // bond-level: which member is unknown
				}
			}
			ev := fmt.Sprintf("LACP partner on %s %s is %s", s.name(id), i.Name, i.LACPPartner)
			if rport != "" {
				ev += " (" + s.name(r) + " " + rport + ")"
			}
			cands = append(cands, cand{a: end{id, i.Name}, b: end{r, rport}, src: model.LinkLACP, conf: model.ConfLACP, evidence: []string{ev}})
			covered[end{id, i.Name}] = true
		}
	}

	// 4. MAC tables.
	s.buildFDBViews(res)
	cands = append(cands, s.fdbLinks(covered, cands)...)
	cands = append(cands, s.behindUnmanaged(manual)...)
	cands = append(cands, s.aroundTableless(cands, manual, covered)...)

	res.WiFiBehind = s.behind
	res.Links = s.accept(cands)
	res.SharedPorts = s.sharedPorts(manual, covered)
	res.Suggestions = s.suggestions(covered, res.Links)
	res.Suggestions = slices.DeleteFunc(res.Suggestions, func(g Suggestion) bool { // no hidden switch: cables by hand say how they share it
		return slices.ContainsFunc(res.SharedPorts, func(p SharedPort) bool { return p.Port.DeviceID == g.DeviceID && p.Port.Interface == g.Port })
	})
}

// onePortAP: an access point with one port. Two of them cabled together would
// have no network, unless one is on another's Wi-Fi.
func (s *state) onePortAP(id string) bool {
	if s.devs[id].Kind != model.KindAP {
		return false
	}
	ports := 0
	for _, i := range s.ifaces[id] {
		if i.Name != "" && i.Kind.IsPhysical() {
			ports++
		}
	}
	return ports == 1
}

// manualLinks turns the user's links (stable IDs) into candidates. A link
// whose device isn't in this cycle is skipped here; the stored link stays.
func (s *state) manualLinks() []cand {
	if s.man == nil {
		return nil
	}
	resolve := func(e model.Endpoint) (end, bool) {
		id := ManualID(e.DeviceID)
		if s.devs[id] == nil {
			id = s.man.CorrelateIDs[e.DeviceID]
		}
		if s.devs[id] == nil {
			return end{}, false
		}
		port := e.Interface
		if p := s.port(id, port); p != nil {
			port = p.Name
		}
		return end{id, port}, true
	}
	var out []cand
	for _, l := range s.man.Links {
		a, okA := resolve(l.A)
		b, okB := resolve(l.B)
		if !okA || !okB {
			continue
		}
		out = append(out, cand{a: a, b: b, src: model.LinkManual, conf: model.ConfManual,
			evidence: []string{"added by hand"}})
	}
	return out
}

// behindUnmanaged: a switch port cabled by hand to an unmanaged switch U
// puts every known device in that port's MAC table behind U (fdb, 50; U's
// port unknown). Not when a known switch is among them: then the port is an
// uplink, not the unmanaged switch's only way in. A device with a cable of its
// own added by hand isn't placed again: that cable says where it is (a second
// unmanaged switch behind the first, or a port on this one).
func (s *state) behindUnmanaged(manual []cand) []cand {
	byHand := map[string]bool{}
	for _, c := range manual {
		byHand[c.a.dev], byHand[c.b.dev] = true, true
	}
	var out []cand
	for _, c := range manual {
		for _, pair := range [][2]end{{c.a, c.b}, {c.b, c.a}} {
			sw, u := pair[0], pair[1]
			d := s.devs[u.dev]
			v := s.fdbViews[sw]
			if d == nil || d.Kind != model.KindUnmanaged || v == nil || s.infraBehind(v) {
				continue
			}
			for _, host := range sortedKeys(v.known) {
				if byHand[host] || s.onWiFi(end{u.dev, ""}, host, v) {
					continue
				}
				out = append(out, cand{
					a: end{u.dev, ""}, b: end{host, s.farPort(host, v.known[host])}, src: model.LinkFDB, conf: model.ConfFDB,
					evidence: []string{fmt.Sprintf("MAC table: %s %s (cabled by hand to %s) holds %s (%s)",
						s.name(sw.dev), sw.port, s.name(u.dev), s.name(host), strings.Join(v.known[host], ","))},
				})
			}
		}
	}
	return out
}

// sharedPorts lists the devices of each port whose MAC table holds several, when
// cables added by hand join them all: a door reader behind its hub, a phone
// with a PC behind it. A cable by way of another device doesn't count, nor does a
// port with a MAC nobody knows, or with a switch, router or access point.
func (s *state) sharedPorts(manual []cand, covered map[end]bool) []SharedPort {
	var out []SharedPort
	for _, k := range s.fdbKeys {
		v := s.fdbViews[k]
		if k.port == "" || len(v.known) < 2 || v.unknown > 0 || s.coveredPort(covered, k) || s.infraBehind(v) {
			continue
		}
		ids := sortedKeys(v.known)
		joined := map[string]bool{ids[0]: true}
		for range ids { // the longest chain there can be
			for _, c := range manual {
				if len(v.known[c.a.dev]) > 0 && len(v.known[c.b.dev]) > 0 && (joined[c.a.dev] || joined[c.b.dev]) {
					joined[c.a.dev], joined[c.b.dev] = true, true
				}
			}
		}
		if len(joined) != len(ids) {
			continue
		}
		for _, id := range ids {
			var others []string
			for _, o := range ids {
				if o != id {
					others = append(others, s.name(o))
				}
			}
			out = append(out, SharedPort{Port: model.Endpoint{DeviceID: k.dev, Interface: k.port}, DeviceID: id,
				Evidence: fmt.Sprintf("MAC table: %s %s holds %s (%s), and %s, cabled to it by hand",
					s.name(k.dev), k.port, s.name(id), strings.Join(v.known[id], ","), strings.Join(others, ", "))})
		}
	}
	return out
}

// aroundTableless places the switches that never show a MAC table (TP-Link
// Easy Smart, decision 0188) by the tables around them. Such a switch is
// linked to the one port that holds it and no other switch, router or AP, nor
// a device nobody knows (it could be one), when no other table contradicts
// it. The other devices on that port are then behind it (fdb, 50; its own
// ports unknown). Cables added by hand say more: one to a switch names the
// uplink, and a device with one isn't placed again.
func (s *state) aroundTableless(cands, manual []cand, covered map[end]bool) []cand {
	placed := map[string]bool{} // LLDP or LACP says where it is
	for _, c := range cands {
		if c.src == model.LinkLLDP || c.src == model.LinkLACP {
			placed[c.a.dev], placed[c.b.dev] = true, true
		}
	}
	byHand := map[string][]end{} // device → the far ends of its cables
	for _, c := range manual {
		byHand[c.a.dev] = append(byHand[c.a.dev], c.b)
		byHand[c.b.dev] = append(byHand[c.b.dev], c.a)
	}
	uplinks := map[string][]end{}
	unsure := map[string]string{} // why a port wasn't taken
	for _, k := range s.fdbKeys {
		t := s.onlyTableless(s.fdbViews[k])
		if k.port == "" || t == "" || placed[t] {
			continue
		}
		cabled := false // by hand, to a switch with a table
		at := false     // to this port, or this switch without saying which
		for _, e := range byHand[t] {
			if s.fdbDevs[e.dev] {
				cabled = true
				at = at || e.dev == k.dev && s.agrees(e, k)
			}
		}
		switch n := len(s.fdbViews[k].unknownMACs); {
		case cabled:
			if at {
				uplinks[t] = append(uplinks[t], k)
			}
		case s.coveredPort(covered, k):
		case n > 0:
			unsure[t] = fmt.Sprintf("%s %s also holds %d unknown MACs, and one could be a switch or router in between", s.name(k.dev), k.port, n)
		case !s.nextTo(k, t, cands):
			unsure[t] = fmt.Sprintf("another switch's MAC table doesn't show it behind %s %s", s.name(k.dev), k.port)
		default:
			uplinks[t] = append(uplinks[t], k)
		}
	}
	for _, t := range sortedKeys(unsure) {
		if len(uplinks[t]) == 0 {
			s.notes = append(s.notes, fmt.Sprintf("%s: not linked: %s", s.name(t), unsure[t]))
		}
	}
	var out []cand
	for _, t := range sortedKeys(uplinks) {
		if len(uplinks[t]) != 1 {
			s.notes = append(s.notes, fmt.Sprintf("%s is in the MAC table of %d ports: not linked", s.name(t), len(uplinks[t])))
			continue
		}
		k := uplinks[t][0]
		v := s.fdbViews[k]
		if !slices.ContainsFunc(byHand[t], func(e end) bool { return e.dev == k.dev }) {
			out = append(out, cand{a: k, b: end{t, s.farPort(t, v.known[t])}, src: model.LinkFDB, conf: model.ConfFDB,
				evidence: []string{fmt.Sprintf("MAC table: %s %s holds %s (%s) and no other switch, router or access point",
					s.name(k.dev), k.port, s.name(t), strings.Join(v.known[t], ","))}})
		}
		for _, host := range sortedKeys(v.known) {
			if host == t || len(byHand[host]) > 0 || s.linkedElsewhere(k, host, cands) || s.onWiFi(end{t, ""}, host, v) {
				continue
			}
			out = append(out, cand{a: end{t, ""}, b: end{host, s.farPort(host, v.known[host])}, src: model.LinkFDB, conf: model.ConfFDB,
				evidence: []string{fmt.Sprintf("MAC table: %s %s, which leads to %s, holds %s (%s)",
					s.name(k.dev), k.port, s.name(t), s.name(host), strings.Join(v.known[host], ","))}})
		}
	}
	return out
}

// nextTo: every other switch that knows t sees it through the port that also
// leads to k's switch. One that sees the two on different ports sits between
// them; one that doesn't see k's switch at all can't tell.
func (s *state) nextTo(k end, t string, cands []cand) bool {
	for _, o := range s.fdbKeys {
		if v := s.fdbViews[o]; o.dev == k.dev || len(v.known[t]) == 0 || len(v.known[k.dev]) > 0 {
			continue
		}
		if !slices.ContainsFunc(cands, func(c cand) bool {
			return c.a.dev == k.dev && c.b.port != "" && s.agrees(c.b, o) || c.b.dev == k.dev && c.a.port != "" && s.agrees(c.a, o)
		}) {
			return false
		}
	}
	return true
}

// linkedElsewhere: the same network card of the host is linked to another
// port already.
func (s *state) linkedElsewhere(k end, host string, cands []cand) bool {
	return slices.ContainsFunc(cands, func(c cand) bool {
		e := c.a
		if e.dev == host {
			e = c.b
		} else if c.b.dev != host {
			return false
		}
		v := s.fdbViews[e]
		return e != k && v != nil && slices.ContainsFunc(v.known[host], func(m string) bool { return slices.Contains(s.fdbViews[k].known[host], m) })
	})
}

// onlyTableless is the switch without a MAC table in the view, when it is
// the only switch, router or AP there.
func (s *state) onlyTableless(v *fdbView) string {
	found := ""
	for id := range v.known {
		if !s.isInfra(id) && !s.gateways[id] {
			continue
		}
		if found != "" || !s.tableless[id] {
			return ""
		}
		found = id
	}
	return found
}

// infraBehind: the view holds a switch, router, AP or unmanaged switch (or
// any device that reports a MAC table).
func (s *state) infraBehind(v *fdbView) bool {
	for id := range v.known {
		if s.isInfra(id) {
			return true
		}
	}
	return false
}

func (s *state) isInfra(id string) bool {
	switch s.devs[id].Kind {
	case model.KindSwitch, model.KindRouter, model.KindAP, model.KindUnmanaged:
		return true
	}
	return s.fdbDevs[id]
}

// suggestions lists ports that look like they lead to an unmanaged switch
// (plan §6 rule 5): no link, no manual/LLDP/LACP evidence, no LLDP
// neighbour, and MACs of two or more devices (known or not, none of them
// infrastructure) in the MAC table.
func (s *state) suggestions(covered map[end]bool, links []model.Link) []Suggestion {
	linked := map[end]bool{}
	for _, l := range links {
		linked[end{l.A.DeviceID, l.A.Interface}] = true
		linked[end{l.B.DeviceID, l.B.Interface}] = true
	}
	var out []Suggestion
	for _, k := range s.fdbKeys {
		v := s.fdbViews[k]
		if k.port == "" || linked[k] || s.nbrPorts[k] || s.coveredPort(covered, k) || s.infraBehind(v) {
			continue
		}
		if p := s.port(k.dev, k.port); p != nil && (p.Kind == model.IfWireless || p.BondParent != "" && linked[end{k.dev, p.BondParent}]) {
			continue // a radio: several devices on it are its Wi-Fi clients
		}
		n := len(v.known) + len(v.unknownMACs)
		if n < 2 {
			continue
		}
		sg := Suggestion{DeviceID: k.dev, Port: k.port, Devices: sortedKeys(v.known), Unknown: len(v.unknownMACs)}
		var names []string
		for _, id := range sg.Devices {
			names = append(names, s.name(id))
			sg.MACs = append(sg.MACs, v.known[id]...)
		}
		sg.MACs = append(sg.MACs, v.unknownMACs...)
		sort.Strings(sg.MACs)
		if len(sg.MACs) > maxSuggestionMACs {
			sg.MACs = sg.MACs[:maxSuggestionMACs]
		}
		what := strings.Join(names, ", ")
		if sg.Unknown > 0 {
			if what != "" {
				what += " and "
			}
			what += fmt.Sprintf("%d unknown MAC", sg.Unknown)
			if sg.Unknown > 1 {
				what += "s"
			}
		}
		sg.Evidence = fmt.Sprintf("MAC table: %s %s holds %s, with no cable or LLDP neighbour to any of them",
			s.name(k.dev), k.port, what)
		out = append(out, sg)
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// farPort names the host port only when all matching interfaces agree.
// Check every interface: several can share a MAC or belong to one bond.
// A bridge or VLAN with its card's MAC doesn't count: the cable is in the card.
// Nor does a switch's VLAN, which has the MAC of the switch itself: it is behind every port.
func (s *state) farPort(host string, macs []string) string {
	var ports, logical []string
	for _, i := range s.ifaces[host] {
		if i.Name == "" || !slices.Contains(macs, i.MAC) || s.owner(i.MAC) != host {
			continue
		}
		if i.Kind.IsPhysical() {
			ports = append(ports, cmp.Or(i.BondParent, i.Name))
		} else if i.Kind != model.IfVLAN || s.devs[host].Kind != model.KindSwitch {
			logical = append(logical, cmp.Or(i.BondParent, i.Name))
		}
	}
	if len(ports) == 0 {
		ports = logical
	}
	if len(ports) == 0 || slices.ContainsFunc(ports, func(p string) bool { return p != ports[0] }) {
		return ""
	}
	return ports[0]
}

func (s *state) name(id string) string {
	if d := s.devs[id]; d != nil && d.Name != "" {
		return d.Name
	}
	return id
}

// isSelf: the neighbour's chassis is one of the reporter's own MACs.
func (s *state) isSelf(id string, n model.Neighbor) bool {
	m := model.MustMAC(n.ChassisID)
	return m != "" && slices.Contains(s.devs[id].MACs, m)
}

// resolveNeighbor: chassis ID → MAC owner; else management IP; else a
// unique name match (weakest, tie-break only).
func (s *state) resolveNeighbor(n model.Neighbor) string {
	if m := model.MustMAC(n.ChassisID); m != "" {
		if id := s.owner(m); id != "" {
			return s.physical(id)
		}
	} else if id, ok := s.byChas[n.ChassisID]; ok {
		return s.physical(id)
	}
	for _, ip := range n.MgmtIPs {
		if ids := s.byIP[usableIP(ip)]; len(ids) == 1 {
			return s.physical(ids[0])
		}
	}
	if n.SysName != "" {
		var hit []string
		for _, id := range s.order {
			d := s.devs[id]
			if !d.IsGuest() && (strings.EqualFold(d.Name, n.SysName) || strings.EqualFold(d.Hostname, n.SysName)) {
				hit = append(hit, id)
			}
		}
		if len(hit) == 1 {
			return hit[0]
		}
	}
	return ""
}

// physical maps a guest to its host: cables plug into hosts, not VMs.
func (s *state) physical(id string) string {
	for range 4 {
		d := s.devs[id]
		if d == nil || !d.IsGuest() || d.ParentID == "" {
			return id
		}
		id = d.ParentID
	}
	return id
}

// resolvePort finds the neighbour's port from its LLDP port ID (or
// description): by name/alias, by port MAC, or — when the port ID is just
// the chassis MAC — the device's only physical port.
func (s *state) resolvePort(id string, n model.Neighbor) string {
	for _, cand := range []string{n.PortID, n.PortDesc} {
		if p := s.port(id, cand); p != nil {
			return p.Name
		}
	}
	if m := model.MustMAC(n.PortID); m != "" {
		// The chassis' own MAC on an interface without a socket (a FortiSwitch's
		// "internal") is the device as a whole: it doesn't say which port.
		whole := func(i *model.Interface) bool {
			return i.Kind == model.IfVirtual && m == model.MustMAC(n.ChassisID)
		}
		if i, ok := s.ifByMAC[m]; ok && i.DeviceID == id && i.Name != "" && !whole(i) {
			return i.Name
		}
		var phys []*model.Interface
		for _, i := range s.ifaces[id] {
			if i.Kind.IsPhysical() && i.Name != "" {
				phys = append(phys, i)
			}
		}
		if len(phys) == 1 && slices.Contains(s.devs[id].MACs, m) {
			return phys[0].Name
		}
	}
	return ""
}

// onlyMember is the port in a bond of one, else the port given: what is heard
// on such a bond is heard on that port.
func (s *state) onlyMember(dev, port string) string {
	if !s.isBond(end{dev, port}) {
		return port
	}
	only := ""
	for _, i := range s.ifaces[dev] {
		if i.BondParent != port || i.Name == "" {
			continue
		}
		if only != "" {
			return port
		}
		only = i.Name
	}
	return cmp.Or(only, port)
}

func (s *state) isBond(e end) bool {
	p := s.port(e.dev, e.port)
	return p != nil && p.Kind == model.IfBond
}

// distinct drops what says nothing new: a port has one cable, so a second
// report of the same neighbour there is the same cable. A bond has several: there,
// each physical port of the neighbour is one.
func (s *state) distinct(all []obs) []obs {
	key := func(o obs) string { return o.dev + "|" + o.port + "|" + o.rdev }
	cable := func(o obs) bool {
		if !s.isBond(end{o.dev, o.port}) {
			return false
		}
		p := s.port(o.rdev, o.rport)
		return p != nil && p.Kind.IsPhysical()
	}
	named := map[string]bool{} // bond → neighbour with a cable whose far port is known
	for _, o := range all {
		if cable(o) {
			named[key(o)] = true
		}
	}
	seen := map[string]bool{}
	var out []obs
	for _, o := range all {
		k := key(o)
		if cable(o) {
			k += "|" + o.rport
		} else if named[k] {
			continue
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, o)
		}
	}
	return out
}

// pairLLDP turns observations into links: a pair of observations from both
// ends that agree on ports → 100; anything left → 80. An end that reports a bond
// agrees with one that names a port in it, and that port is where the cable is.
func (s *state) pairLLDP(all []obs) []cand {
	list := s.distinct(all)
	used := make([]bool, len(list))
	var out []cand
	both := func(i, j int) {
		a, b := list[i], list[j]
		used[i], used[j] = true, true
		out = append(out, cand{
			a: s.exact(a, b), b: s.exact(b, a), src: model.LinkLLDP, conf: model.ConfLLDPBoth,
			evidence: []string{
				fmt.Sprintf("%s: %s %s sees %s %s", heard(a), s.name(a.dev), a.port, s.name(b.dev), orQ(a.raw.PortID)),
				fmt.Sprintf("%s: %s %s sees %s %s", heard(b), s.name(b.dev), b.port, s.name(a.dev), orQ(b.raw.PortID)),
			},
		})
	}
	// Exact: each side's resolved remote port is the other's local port.
	for i := range list {
		for j := i + 1; j < len(list) && !used[i]; j++ {
			a, b := list[i], list[j]
			if used[j] || a.rdev != b.dev || b.rdev != a.dev {
				continue
			}
			if a.rport == b.port && b.rport == a.port {
				both(i, j)
			}
		}
	}
	// Compatible and unambiguous (a side whose port ID didn't resolve, or that
	// reports its bond).
	compat := func(a, b obs) bool {
		return a.rdev == b.dev && b.rdev == a.dev &&
			s.agrees(end{b.dev, a.rport}, end{b.dev, b.port}) && s.agrees(end{a.dev, b.rport}, end{a.dev, a.port})
	}
	for changed := true; changed; {
		changed = false
		for i := range list {
			if used[i] {
				continue
			}
			var m []int
			for j := range list {
				if j != i && !used[j] && compat(list[i], list[j]) {
					m = append(m, j)
				}
			}
			if len(m) != 1 {
				continue
			}
			var back int
			for k := range list {
				if k != m[0] && !used[k] && compat(list[m[0]], list[k]) {
					back++
				}
			}
			if back == 1 {
				both(i, m[0])
				changed = true
			}
		}
	}
	out = append(out, s.bondToBond(list, used)...)
	// vague: heard on a bond, from a port that isn't known, while the neighbour
	// names the ports in that bond itself. Those are its cables.
	vague := func(o obs) bool {
		at := end{o.dev, o.port}
		return o.rport == "" && s.isBond(at) && slices.ContainsFunc(list, func(x obs) bool {
			return x.dev == o.rdev && x.rdev == o.dev && x.rport != "" && s.agrees(end{o.dev, x.rport}, at)
		})
	}
	for i, o := range list {
		if used[i] || vague(o) {
			continue
		}
		out = append(out, cand{
			a: end{o.dev, o.port}, b: end{o.rdev, o.rport}, src: model.LinkLLDP, conf: model.ConfLLDPOne,
			evidence: []string{fmt.Sprintf("%s (one end only): %s %s sees %s %s",
				heard(o), s.name(o.dev), o.port, s.name(o.rdev), orQ(o.raw.PortID))},
		})
	}
	return out
}

// exact is o's own end of the cable that far reports from the other side: the
// port far names, when o itself only knows the bond that port is in.
func (s *state) exact(o, far obs) end {
	if e := (end{o.dev, far.rport}); o.port != "" && s.bondOf(e) == o.port {
		return e
	}
	return end{o.dev, o.port}
}

// bondToBond links two bonds of several cables whose devices both report LLDP
// on the bond. Each names the other's ports, and neither says which of its own a
// cable is in, so there is no telling which port goes to which (decision 0185):
// every cable goes from the bond of the side that reports it to the port it names.
// The side that names most cables is taken, so that none is missing and none is
// there twice.
func (s *state) bondToBond(list []obs, used []bool) []cand {
	from := func(e, to end) []int { // unused reports from bond e about the device and bond to
		var out []int
		for i, o := range list {
			if !used[i] && o.dev == e.dev && o.port == e.port && o.rdev == to.dev && s.agrees(end{o.rdev, o.rport}, to) {
				out = append(out, i)
			}
		}
		return out
	}
	var out []cand
	for i, o := range list {
		near, far := end{o.dev, o.port}, end{o.rdev, s.bondOf(end{o.rdev, o.rport})}
		if used[i] || far.port == "" || !s.isBond(near) {
			continue
		}
		mine, theirs := from(near, far), from(far, near)
		if len(theirs) == 0 {
			continue // heard from one end only
		}
		if len(theirs) > len(mine) || len(theirs) == len(mine) && s.lessEnd(far, near) {
			mine, theirs = theirs, mine
		}
		var ports []string
		for _, j := range theirs {
			used[j] = true
			ports = append(ports, orQ(list[j].raw.PortID))
		}
		back := list[theirs[0]]
		for _, j := range mine {
			used[j] = true
			m := list[j]
			out = append(out, cand{
				a: end{m.dev, m.port}, b: end{m.rdev, m.rport}, src: model.LinkLLDP, conf: model.ConfLLDPBoth,
				evidence: []string{
					fmt.Sprintf("%s: %s %s sees %s %s", heard(m), s.name(m.dev), m.port, s.name(m.rdev), orQ(m.raw.PortID)),
					fmt.Sprintf("%s: %s %s sees %s %s",
						heard(back), s.name(back.dev), back.port, s.name(back.rdev), strings.Join(ports, ", ")),
				},
			})
		}
	}
	return out
}

// heard is how a neighbour was heard: LLDP, or what its maker uses instead (CDP, MNDP).
func heard(o obs) string { return strings.ToUpper(cmp.Or(o.raw.Protocol, "lldp")) }

func orQ(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

// fdbView is what one switch port's MAC table says.
type fdbView struct {
	dev, port   string
	known       map[string][]string // device id → MACs that resolve to it
	unknown     int                 // entries no source knows
	unknownMACs []string            // the same, distinct MACs
}

// fdbLinks infers links from MAC tables (confidence 50):
//
//   - Switch to switch: port P of S has learned T's MAC, port Q of T has
//     learned S's MAC, and no other known device appears behind both — so
//     nothing sits between them.
//   - End host: the port's MAC table resolves to exactly one known device
//     (its guests count as the host) and holds no unknown MACs. Not when an
//     access point has it on its Wi-Fi (onWiFi).
//
// Ports that already have LLDP or LACP evidence are skipped: an uplink sees
// every MAC in the network.
func (s *state) buildFDBViews(res *Result) {
	views := map[end]*fdbView{}
	for si, sn := range s.snaps {
		for _, e := range sn.FDB {
			ri, ok := s.byKey[key(si, e.DeviceKey)]
			if !ok || !model.UsableMAC(e.MAC) {
				continue
			}
			id := s.recs[ri].id
			s.fdbDevs[id] = true
			if e.NoSuchPort && s.port(id, e.Port) == nil {
				if at := (model.Endpoint{DeviceID: id, Interface: e.Port}); !slices.Contains(res.NoSuchPorts, at) {
					res.NoSuchPorts = append(res.NoSuchPorts, at)
					s.notes = append(s.notes, fmt.Sprintf("ignored MAC table of %s %s: it has no such port", s.name(id), e.Port))
				}
				continue
			}
			port := e.Port
			if p := s.port(id, port); p != nil {
				port = p.Name
			}
			k := end{id, port}
			v := views[k]
			if v == nil {
				v = &fdbView{dev: id, port: port, known: map[string][]string{}}
				views[k] = v
			}
			o := s.owner(e.MAC)
			switch {
			case o == "":
				v.unknown++
				if !slices.Contains(v.unknownMACs, e.MAC) {
					v.unknownMACs = append(v.unknownMACs, e.MAC)
				}
			case s.physical(o) == id:
				// The switch's own MAC (or one of its guests): not downstream.
			default:
				p := s.physical(o)
				if !slices.Contains(v.known[p], e.MAC) {
					v.known[p] = append(v.known[p], e.MAC)
				}
			}
		}
	}
	for si, sn := range s.snaps {
		if !sn.NoMACTable {
			continue
		}
		for _, d := range sn.Devices {
			if ri, ok := s.byKey[key(si, d.Key)]; ok && !s.fdbDevs[s.recs[ri].id] {
				s.tableless[s.recs[ri].id] = true
			}
		}
		for _, id := range s.byIP[sn.Gateway] {
			s.gateways[s.physical(id)] = true
		}
	}
	s.fdbViews = views
	s.fdbKeys = make([]end, 0, len(views))
	for k := range views {
		s.fdbKeys = append(s.fdbKeys, k)
	}
	sort.Slice(s.fdbKeys, func(i, j int) bool {
		if s.fdbKeys[i].dev != s.fdbKeys[j].dev {
			return s.fdbKeys[i].dev < s.fdbKeys[j].dev
		}
		return s.fdbKeys[i].port < s.fdbKeys[j].port
	})
}

func (s *state) fdbLinks(covered map[end]bool, stronger []cand) []cand {
	views := s.fdbViews
	var keys []end
	for _, k := range s.fdbKeys {
		if !s.coveredPort(covered, k) {
			keys = append(keys, k)
		}
	}

	var out []cand
	done := map[end]bool{}
	// Switch to switch.
	for _, ka := range keys {
		a := views[ka]
		for t := range a.known {
			if !s.fdbDevs[t] || t < a.dev {
				continue // each pair once, from the lower id
			}
			var match []*fdbView
			for _, kb := range keys {
				b := views[kb]
				if b.dev != t || len(b.known[a.dev]) == 0 {
					continue
				}
				between := false
				for x := range a.known {
					if x != t && len(b.known[x]) > 0 {
						between = true
						break
					}
				}
				if !between {
					match = append(match, b)
				}
			}
			if len(match) != 1 {
				continue
			}
			b := match[0]
			done[ka], done[end{b.dev, b.port}] = true, true
			out = append(out, cand{
				a: ka, b: end{b.dev, b.port}, src: model.LinkFDB, conf: model.ConfFDB,
				evidence: []string{fmt.Sprintf("MAC tables: %s %s learned %s (%s); %s %s learned %s (%s); nothing known behind both",
					s.name(a.dev), a.port, s.name(t), strings.Join(a.known[t], ","),
					s.name(t), b.port, s.name(a.dev), strings.Join(b.known[a.dev], ","))},
			})
		}
	}
	// A controller may report the aggregate's MAC against just one member.
	// Resolve that group before considering individual client observations.
	out = append(out, s.nasBondLinks(covered, done, stronger)...)
	// End host.
	for _, k := range keys {
		v := views[k]
		if done[k] || len(v.known) != 1 || v.unknown > 0 {
			continue
		}
		var host string
		for h := range v.known {
			host = h
		}
		if s.fdbDevs[host] {
			continue // a switch: only the two-sided rule above may link it
		}
		if s.tableless[host] {
			continue // aroundTableless places it
		}
		if s.onWiFi(k, host, v) {
			continue
		}
		rport := s.farPort(host, v.known[host])
		out = append(out, cand{
			a: k, b: end{host, rport}, src: model.LinkFDB, conf: model.ConfFDB,
			evidence: []string{fmt.Sprintf("MAC table: %s %s holds only %s (%s)",
				s.name(v.dev), v.port, s.name(host), strings.Join(v.known[host], ","))},
		})
	}
	return out
}

// onWiFi: all that v has of the host is on an access point's Wi-Fi now, so
// what leads to it from "from" is that access point and not a cable. A docked
// laptop's own network card has another MAC. An access point on another one's
// Wi-Fi can have a cable on its other side, so it doesn't count.
func (s *state) onWiFi(from end, host string, v *fdbView) bool {
	if s.devs[host].Kind == model.KindAP || slices.ContainsFunc(v.known[host], func(m string) bool { return !s.wifiMACs[m] }) {
		return false
	}
	s.behind = append(s.behind, WiFiBehind{From: model.Endpoint{DeviceID: from.dev, Interface: from.port}, DeviceID: host})
	s.notes = append(s.notes, fmt.Sprintf("no cable %s %s → %s: it is on Wi-Fi, so an access point is behind that port",
		s.name(from.dev), orQ(from.port), s.name(host)))
	return true
}

// coveredPort: the port, its bond, or (for a bond) any member has LLDP/LACP evidence.
func (s *state) coveredPort(covered map[end]bool, k end) bool {
	if covered[k] {
		return true
	}
	p := s.port(k.dev, k.port)
	if p == nil {
		return false
	}
	if p.BondParent != "" && covered[end{k.dev, p.BondParent}] {
		return true
	}
	for _, i := range s.ifaces[k.dev] {
		if i.BondParent == p.Name && covered[end{k.dev, i.Name}] {
			return true
		}
	}
	return false
}

// exclusive: a named physical port carries exactly one cable. A bond (or an
// unknown port) can be the far end of several member links.
func (s *state) exclusive(e end) bool {
	if e.port == "" {
		return false
	}
	p := s.port(e.dev, e.port)
	return p == nil || p.Kind != model.IfBond
}

var srcRank = map[model.LinkSource]int{model.LinkManual: 0, model.LinkLLDP: 1, model.LinkLACP: 2, model.LinkFDB: 3}

func (s *state) accept(cands []cand) []model.Link {
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].conf != cands[j].conf {
			return cands[i].conf > cands[j].conf
		}
		return srcRank[cands[i].src] < srcRank[cands[j].src]
	})
	type taken struct {
		link  int
		other end
	}
	used := map[end]taken{}
	var links []model.Link
	for _, c := range cands {
		ta, aUsed := used[c.a]
		tb, bUsed := used[c.b]
		if !s.exclusive(c.a) {
			aUsed = false
		}
		if !s.exclusive(c.b) {
			bUsed = false
		}
		if aUsed || bUsed {
			// Weaker evidence for an already-linked port: merge it if it agrees.
			t, mine, theirs := ta, c.a, c.b
			if !aUsed {
				t, mine, theirs = tb, c.b, c.a
			}
			l := &links[t.link]
			if s.agrees(t.other, theirs) {
				l.Evidence = append(l.Evidence, c.evidence...)
			} else {
				s.notes = append(s.notes, fmt.Sprintf("ignored %s evidence for %s %s → %s %s: port already linked to %s %s (%s)",
					c.src, s.name(mine.dev), mine.port, s.name(theirs.dev), orQ(theirs.port),
					s.name(t.other.dev), orQ(t.other.port), l.Source))
			}
			continue
		}
		a, b := c.a, c.b
		if s.lessEnd(b, a) {
			a, b = b, a
		}
		l := model.Link{
			A:          model.Endpoint{DeviceID: a.dev, Interface: a.port, Bond: s.bondOf(a)},
			B:          model.Endpoint{DeviceID: b.dev, Interface: b.port, Bond: s.bondOf(b)},
			Source:     c.src,
			Confidence: c.conf,
			Evidence:   c.evidence,
			Sources:    union(s.devs[a.dev].Sources, s.devs[b.dev].Sources),
		}
		links = append(links, l)
		used[c.a] = taken{len(links) - 1, c.b}
		used[c.b] = taken{len(links) - 1, c.a}
	}
	s.byTraffic(links)
	s.lastInBond(links)
	s.sayOpen(links)
	// Bond grouping from weaker evidence (LACP on a member already linked by LLDP).
	for i := range links {
		for _, e := range []*model.Endpoint{&links[i].A, &links[i].B} {
			if e.Bond == "" {
				e.Bond = s.bondOf(end{e.DeviceID, e.Interface})
			}
		}
	}
	sort.SliceStable(links, func(i, j int) bool {
		a, b := links[i], links[j]
		if a.A.DeviceID != b.A.DeviceID {
			return s.less(a.A.DeviceID, b.A.DeviceID)
		}
		pa, pb := s.portIndex(a.A), s.portIndex(b.A)
		if pa != pb {
			return pa < pb
		}
		return a.A.Interface < b.A.Interface
	})
	return links
}

// stretch is what went through ports since one moment.
type stretch struct {
	since time.Time
	ports map[end]model.Traffic
}

// readTraffic leaves out what a port counted since its device started: the cable that
// is in it now may not have been there then.
func (s *state) readTraffic() {
	by := map[time.Time]map[end]model.Traffic{}
	for si, sn := range s.snaps {
		for _, t := range sn.Traffic {
			ri, ok := s.byKey[key(si, t.DeviceKey)]
			if !ok || t.Since.IsZero() {
				continue
			}
			if p := s.port(s.recs[ri].id, t.Port); p != nil {
				if by[t.Since] == nil {
					by[t.Since] = map[end]model.Traffic{}
				}
				by[t.Since][end{s.recs[ri].id, p.Name}] = t
			}
		}
	}
	for since, ports := range by {
		s.traffic = append(s.traffic, stretch{since, ports})
	}
	slices.SortFunc(s.traffic, func(a, b stretch) int { return b.since.Compare(a.since) })
}

// What one end of a cable sends, the other receives. The two ends are read some
// seconds apart, so the counts of one cable aren't quite the same.
const (
	sameTraffic  = 0.02     // no further apart: it can be the same cable
	otherTraffic = 0.10     // further apart: it is another one
	someTraffic  = 10 << 20 // bytes; less than this tells nothing
)

// apart is how far two byte counts are from each other, 0 to 1.
func apart(a, b uint64) float64 {
	a, b = max(a, b), min(a, b)
	if a < someTraffic {
		return 0
	}
	return float64(a-b) / float64(a)
}

// heardOn is a cable that LLDP heard on a bond: that end of it, and the port at the other end.
type heardOn struct {
	link *model.Link
	near *model.Endpoint
	far  end
}

// onBond is a bond with the cables heard on it, and those of its ports that have no
// cable of their own.
type onBond struct {
	at     end
	cables []heardOn
	free   []end
}

func (s *state) onBonds(links []model.Link) []*onBond {
	taken := map[end]bool{}
	for _, l := range links {
		taken[end{l.A.DeviceID, l.A.Interface}], taken[end{l.B.DeviceID, l.B.Interface}] = true, true
	}
	var out []*onBond
	by := map[end]*onBond{}
	for i := range links {
		l := &links[i]
		for _, e := range [][2]*model.Endpoint{{&l.A, &l.B}, {&l.B, &l.A}} {
			at := end{e[0].DeviceID, e[0].Interface}
			if !s.isBond(at) {
				continue
			}
			b := by[at]
			if b == nil {
				b = &onBond{at: at}
				by[at] = b
				out = append(out, b)
				for _, m := range s.ifaces[at.dev] {
					if p := (end{at.dev, m.Name}); m.BondParent == at.port && m.Name != "" && !taken[p] {
						b.free = append(b.free, p)
					}
				}
			}
			b.cables = append(b.cables, heardOn{l, e[0], end{e[1].DeviceID, e[1].Interface}})
		}
	}
	return out
}

// byTraffic finds the port of a bond a cable is in by what went through it: the port
// received what the far port sent, and sent what that one received. It has to be the
// only port that fits the cable, and the cable the only one that fits the port, with
// every other clearly off: two cables with the same traffic can't be told apart
// (decision 0185). The latest traffic goes first: cables may have been swapped before.
func (s *state) byTraffic(links []model.Link) {
	for _, t := range s.traffic {
		s.byTrafficIn(t.ports, links)
	}
}

func (s *state) byTrafficIn(traffic map[end]model.Traffic, links []model.Link) {
	for _, b := range s.onBonds(links) {
		cs, ports := b.cables, b.free
		counted := func(e end) bool { _, ok := traffic[e]; return ok }
		if len(ports) < 2 || slices.ContainsFunc(ports, func(p end) bool { return !counted(p) }) ||
			slices.ContainsFunc(cs, func(c heardOn) bool { return c.link.Source != model.LinkLLDP || !counted(c.far) }) {
			continue
		}
		off := func(p end, c heardOn) float64 {
			x, y := traffic[p], traffic[c.far]
			return max(apart(x.In, y.Out), apart(x.Out, y.In))
		}
		for ci, c := range cs {
			for pi, p := range ports {
				if off(p, c) > sameTraffic {
					continue
				}
				only := true
				for i, q := range ports {
					only = only && (i == pi || off(q, c) > otherTraffic)
				}
				for i, d := range cs {
					only = only && (i == ci || off(p, d) > otherTraffic)
				}
				if only {
					s.settle(c, p, fmt.Sprintf("traffic: %s %s and %s %s each received what the other one sent; no other port in %s fits",
						s.name(p.dev), p.port, s.name(c.far.dev), c.far.port, b.at.port))
				}
			}
		}
	}
}

// lastInBond puts a cable that LLDP heard on a bond in the bond's last port, when all
// the others have a cable of their own.
func (s *state) lastInBond(links []model.Link) {
	for _, b := range s.onBonds(links) {
		if len(b.cables) == 1 && len(b.free) == 1 && b.cables[0].link.Source == model.LinkLLDP {
			p := b.free[0]
			s.settle(b.cables[0], p, fmt.Sprintf("%s %s: every other port in %s has a cable of its own", s.name(p.dev), p.port, b.at.port))
		}
	}
}

// settle puts the cable's end on the bond in the port p.
func (s *state) settle(c heardOn, p end, why string) {
	c.near.Bond, c.near.Interface = c.near.Interface, p.port
	c.link.Evidence = append(slices.Clone(c.link.Evidence), why)
}

// sayOpen says of the cables whose port in a bond stays open that it does.
func (s *state) sayOpen(links []model.Link) {
	for _, b := range s.onBonds(links) {
		for _, c := range b.cables {
			if c.link.Source == model.LinkLLDP {
				c.link.Evidence = append(slices.Clone(c.link.Evidence), fmt.Sprintf("which port of %s %s it is in isn't known", s.name(b.at.dev), b.at.port))
			}
		}
	}
}

// agrees: two ends name the same place (same port, a member of the named
// bond, or one of them doesn't know the port).
func (s *state) agrees(x, y end) bool {
	if x.dev != y.dev {
		return false
	}
	if x.port == "" || y.port == "" || x.port == y.port {
		return true
	}
	return s.bondOf(x) == y.port || s.bondOf(y) == x.port
}

func union(a, b []string) []string {
	out := append([]string(nil), a...)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func (s *state) bondOf(e end) string {
	if p := s.port(e.dev, e.port); p != nil {
		return p.BondParent
	}
	return ""
}

func (s *state) portIndex(e model.Endpoint) int {
	if p := s.port(e.DeviceID, e.Interface); p != nil && p.PortIndex > 0 {
		return p.PortIndex
	}
	return 1 << 20
}

// lessEnd orders link ends: infrastructure (router, switch …) on the A side.
func (s *state) lessEnd(a, b end) bool {
	if a.dev == b.dev {
		return a.port < b.port
	}
	return s.less(a.dev, b.dev)
}
