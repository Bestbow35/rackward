package gear

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/model"
)

// ByID and Find make the library a faceplate.GearSource (decision 0118).

// ByID is the model saved as id, with the user's parts.
func (l *Library) ByID(id string, parts map[string]string) *faceplate.GearPlate {
	return l.plate(l.Get(id), parts)
}

// Find is the model that is this port catalog type, or that answers to one of
// the names a device reports.
func (l *Library) Find(slug, vendor string, models ...string) *faceplate.GearPlate {
	for _, all := range []map[string]*Gear{l.Own(), l.Gear} { // the user's own first
		var found []*Gear
		for _, g := range all {
			if slug != "" && g.NetBox == slug || slug == "" && g.answers(vendor, models) {
				found = append(found, g)
			}
		}
		if len(found) == 1 {
			return l.plate(found[0], nil)
		}
	}
	return nil // unknown, or more than one: don't guess
}

func (g *Gear) answers(vendor string, models []string) bool {
	v, b := catalog.Norm(vendor), catalog.Norm(g.Brand)
	if v != "" && !strings.HasPrefix(v, b) && !strings.HasPrefix(b, v) {
		return false
	}
	for _, m := range models {
		k := catalog.Norm(m)
		for _, n := range append([]string{g.Model}, g.Match...) {
			if x := catalog.Norm(n); k != "" && (k == x || k == b+x) {
				return true
			}
		}
	}
	return false
}

func (l *Library) plate(g *Gear, parts map[string]string) *faceplate.GearPlate {
	if g == nil {
		return nil
	}
	p := &faceplate.GearPlate{ID: g.ID, Brand: g.Brand, Model: g.Model, NetBox: g.NetBox, Checked: true,
		ByOrder: slices.Contains([]string{"server", "storage", "computer"}, g.Kind), Drawn: g.Panel != nil,
		Layout: &faceplate.Layout{Model: g.Model, HeightU: g.U, Look: g.Look}}
	var ports []netPort // the network ports, in the layout's order
	var keys []string   // the key of every position, console sockets too
	// One counter for the whole device: a group's numbers go on from the one
	// before. A part has its own, as in Place.
	c := &counter{keys: map[string]int{}, numbers: map[string]int{}, kind: g.Kind}
	fittedParts := 0
	for _, f := range []struct {
		name string
		face *Face
	}{{"", g.Front}, {"Rear", g.Rear}, {"Side", g.Side}} {
		if f.face == nil {
			continue
		}
		first := true
		add := func(gr Group, checked bool, c *counter, slot string, part int) {
			t, ok := layoutType(gr)
			if !ok {
				return
			}
			p.Checked = p.Checked && checked
			placed := gr.place(c).Ports
			if gr.Order == "descending" {
				slices.Reverse(placed) // from left to right
			}
			for _, x := range split(gr) {
				b := Block{Ports: placed[:max(x.Count, 1)]}
				placed = placed[len(b.Ports):]
				start, _ := strconv.Atoi(b.Ports[0].Label)
				// Here a cluster is columns, in a layout it is ports.
				y := faceplate.Group{Type: t, Count: max(x.Count, 1), Rows: x.Rows, Order: x.Order, Start: start, Cluster: x.Cluster * max(x.Rows, 1), Gap: x.Gap, NamePattern: x.Names, Below: x.Below && !first, Break: x.Break || first && len(p.Layout.Groups) > 0}
				if y.Count == 1 && (start == 0 || !isNumber(b.Ports[0].Label)) { // start 0: a port printed "0"
					y.Label = b.Ports[0].Label
				}
				if first && y.Count > 1 && len(p.Layout.Groups) > 0 {
					y.Label = f.name // on a single port it would hide the number
				}
				first = false
				p.Layout.Groups = append(p.Layout.Groups, y)
				for _, p := range b.Ports {
					if slot != "" {
						p.Key = slot + "." + p.Key
					}
					keys = append(keys, p.Key)
					if t != faceplate.Console {
						ports = append(ports, netPort{p, part})
					}
				}
			}
		}
		for _, gr := range f.face.Groups {
			if gr.Slot == "" {
				add(gr, f.face.Checked, c, "", 0)
				continue
			}
			if part := l.Parts[fitted(g, gr.Slot, parts)]; part != nil && part.Front != nil {
				fittedParts++
				pc := &counter{keys: map[string]int{}, numbers: map[string]int{}}
				for i, x := range part.Front.Groups {
					x.Break = x.Break || i == 0 && gr.Break
					x.Below = x.Below && i > 0 || i == 0 && gr.Below
					add(x, part.Front.Checked, pc, gr.Slot, fittedParts)
				}
			}
		}
	}
	modularDIN := g.Mount == "din" && len(g.Slots) > 0
	p.Layout.Sockets(keys)
	p.Kinds = number(p.Layout, ports, modularDIN)
	if modularDIN && fittedParts > 0 {
		// 1.36 devices created with a module already fitted stored their
		// interfaces copper first. Keep that map for those inventories.
		legacy, layout := *p, *p.Layout
		legacy.Layout = &layout
		legacy.Kinds = number(&layout, ports, false)
		if !slices.Equal(legacy.Kinds, p.Kinds) {
			p.Legacy = &legacy
		}
	}
	if len(p.Layout.Groups) == 0 || p.Layout.Validate() != nil {
		return nil
	}
	return p
}

// split makes one group per port of a row that is numbered from right to left,
// or whose ports have a printed name each: faceplate layouts only count up from
// 1, and name one port at a time (a "0" is a name there).
func split(gr Group) []Group {
	named := gr.Rows <= 1 && gr.Cluster == 0 && slices.ContainsFunc(gr.Labels, func(s string) bool { return !isNumber(s) || s == "0" })
	if gr.Order != "descending" && !named {
		return []Group{gr}
	}
	out := []Group{}
	n, start := max(gr.Count, 1), max(gr.Start, 1)
	for i := range n {
		x := gr
		x.Order, x.Count, x.Start, x.Labels, x.Titles = "", 1, start+n-1-i, nil, nil
		if i > 0 {
			x.Gap, x.Break, x.Below = 0, false, false
		}
		out = append(out, x)
	}
	return out
}

func layoutType(gr Group) (string, bool) {
	switch {
	case gr.Role == "patch" || gr.Role == "pass" || gr.Role == "serial" || gr.Role == "acp":
		return "", false
	case strings.HasPrefix(gr.Type, "console-"):
		return faceplate.Console, true
	case slices.Contains([]string{"rj45", "sfp", "sfp+", "sfp28", "qsfp+", "qsfp28"}, gr.Type):
		return gr.Type, true
	}
	return "", false
}

// netPort is a network port and the part it is on: 0 = the device itself.
type netPort struct {
	Port
	part int
}

func isNumber(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

// number tells the layout each port's place in the device's own order: by the
// printed numbers when they are all different, else copper before cages; then
// management ports; a shared port has none, so only its name can fill it. It
// returns the ports' kinds in that order.
func number(l *faceplate.Layout, ports []netPort, modularDIN bool) []model.InterfaceKind {
	seen, distinct := map[string]bool{}, true
	for _, p := range ports {
		if p.Role != "mgmt" && !p.Shared {
			distinct = distinct && !seen[p.Label]
			seen[p.Label] = true
		}
	}
	idx := []int{}
	for i, p := range ports {
		if !p.Shared || Sockets[p.Type].Class == "p" {
			idx = append(idx, i)
		}
	}
	rank := func(p netPort) (group, part, n int) {
		n, _ = strconv.Atoi(p.Label)
		switch {
		case p.Role == "mgmt":
			return 2, 0, n
		case modularDIN:
			// Each module starts again at 1. Keep the chassis first even
			// when fitting a module makes its printed numbers non-unique.
			return 0, p.part, n
		case distinct:
			return 0, 0, n
		case Sockets[p.Type].Class == "s":
			return 1, p.part, n
		}
		return 0, p.part, n
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		ga, pa, na := rank(ports[a])
		gb, pb, nb := rank(ports[b])
		return cmp.Or(ga-gb, pa-pb, na-nb)
	})
	order, kinds := make([]int, len(ports)), []model.InterfaceKind{}
	for place, i := range idx {
		order[i] = place + 1
		kinds = append(kinds, faceplate.PortKind(ports[i].Type))
	}
	l.DeviceOrder(order)
	return kinds
}
