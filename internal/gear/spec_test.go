package gear

import (
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	files "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// spec is what a data sheet, manual or photo says about a model, written down
// on its own in gear/specs.yaml: never copied from the gear file.
type spec struct {
	Gear   []string  `yaml:"gear"`
	Part   []string  `yaml:"part"`
	Source string    `yaml:"source"`
	Seen   string    `yaml:"seen"`
	U      float64   `yaml:"u"`
	MM     []float64 `yaml:"mm"`
	Watts  float64   `yaml:"watts"`
	VA     float64   `yaml:"va"`
	PoE    float64   `yaml:"poe"`
	Bays   string    `yaml:"bays"`  // "front 4x3.5, inside 2xm.2", or "lff8 = front 8x3.5; sff16 = …"
	Slots  string    `yaml:"slots"` // slot ids
	Ports  string    `yaml:"ports"` // "none": it has no sockets
	Front  string    `yaml:"front"` // "8 rj45/1G/poe+, 2 sfp+/10G"
	Rear   string    `yaml:"rear"`
	Side   string    `yaml:"side"`
	FrontP string    `yaml:"front_panel"` // the printed names, left to right; "/" = below, "|" = next line, ".." = and so on
	RearP  string    `yaml:"rear_panel"`
	SideP  string    `yaml:"side_panel"`
	Note   string    `yaml:"note"`
	Todo   string    `yaml:"todo"` // what to find out before the model may be added
}

func load(t *testing.T) (*Library, map[string]spec) {
	t.Helper()
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(files.FS, "specs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var list []spec
	if err := strict(b, &list); err != nil {
		t.Fatal(err)
	}
	out := map[string]spec{}
	for _, s := range list {
		if (s.Seen == "definition") != (s.Source == "") || s.Seen == "" {
			t.Errorf("%v%v: a spec needs seen and a source (or seen: definition)", s.Gear, s.Part)
		}
		for _, id := range append(slices.Clone(s.Gear), s.Part...) {
			if _, dup := out[id]; dup {
				t.Errorf("%s: two specs", id)
			}
			out[id] = s
		}
		for _, x := range []string{s.Front, s.Rear, s.Side} {
			if _, err := sockets(x); err != nil {
				t.Errorf("%v%v: %v", s.Gear, s.Part, err)
			}
		}
	}
	return l, out
}

// sockets reads "8 rj45/1G/poe+, 2 sfp+/10G" as counts per kind.
func sockets(s string) (map[string]int, error) {
	out := map[string]int{}
	for x := range strings.SplitSeq(s, ", ") {
		if x == "" {
			continue
		}
		n, what, _ := strings.Cut(x, " ")
		count, err := strconv.Atoi(n)
		words := strings.Split(what, "/")
		if _, known := Sockets[words[0]]; err != nil || count < 1 || !known {
			return nil, fmt.Errorf("%q isn't “<count> <socket>/<speed>/…”", x)
		}
		for _, w := range words[1:] {
			if w != "shared" && !slices.Contains(speeds, w) && !slices.Contains(poes, w) && !slices.Contains(roles, w) {
				return nil, fmt.Errorf("%q: unknown word %q", x, w)
			}
		}
		slices.Sort(words[1:])
		out[strings.Join(words, "/")] += count
	}
	return out, nil
}

func (f *Face) sockets() map[string]int {
	out := map[string]int{}
	if f == nil {
		return out
	}
	for _, g := range f.Groups {
		if g.Slot != "" {
			continue
		}
		words := []string{}
		for _, w := range []string{g.Speed, g.PoE, g.Role} {
			if w != "" {
				words = append(words, w)
			}
		}
		if g.Shared {
			words = append(words, "shared")
		}
		slices.Sort(words)
		out[strings.Join(append([]string{g.Type}, words...), "/")] += max(g.Count, 1)
	}
	return out
}

// panel writes a face the way specs.yaml does: a column is its printed names
// from top to bottom.
func (d *Drawn) panel() string {
	if d == nil {
		return ""
	}
	lines := []string{}
	for _, line := range d.Lines {
		cols := []string{}
		for _, b := range line {
			for _, c := range columns(b) {
				names := []string{}
				for _, p := range c {
					names = append(names, strings.NewReplacer(" ", "-", "/", "-").Replace(p.Label))
				}
				cols = append(cols, strings.Join(names, "/"))
			}
		}
		lines = append(lines, strings.Join(cols, " "))
	}
	return strings.Join(lines, " | ")
}

// spell writes out "1/2 3/4 .. 23/24".
func spell(s string) string {
	in, out := strings.Fields(s), []string{}
	nums := func(x string) []int {
		var n []int
		for p := range strings.SplitSeq(x, "/") {
			v, err := strconv.Atoi(p)
			if err != nil {
				return nil
			}
			n = append(n, v)
		}
		return n
	}
	for i, x := range in {
		if x != ".." || i < 2 || i+1 >= len(in) {
			out = append(out, x)
			continue
		}
		a, b, end := nums(in[i-2]), nums(in[i-1]), nums(in[i+1])
		for steps := 0; steps < 200 && len(a) == len(b) && len(b) == len(end); steps++ {
			next, txt := make([]int, len(b)), make([]string, len(b))
			for k := range b {
				next[k] = b[k] + (b[k] - a[k])
				txt[k] = strconv.Itoa(next[k])
			}
			if slices.Equal(next, end) {
				break
			}
			out, a, b = append(out, strings.Join(txt, "/")), b, next
		}
	}
	return strings.Join(out, " ")
}

func bays(sets []BaySet) string {
	out := []string{}
	for _, set := range sets {
		in := []string{}
		for _, b := range set.Bays {
			in = append(in, fmt.Sprintf("%s %dx%s", b.Side, b.Count, b.Size))
		}
		s := strings.Join(in, ", ")
		if len(sets) > 1 {
			s = set.ID + " = " + s
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

// marked is the library with a socket called "[ndc]" in each slot, to see where the slots are.
func marked(g *Gear) (*Library, map[string]string) {
	l, fit := &Library{Parts: map[string]*Part{}}, map[string]string{}
	for _, s := range g.Slots {
		l.Parts[s.ID] = &Part{Front: &Face{Checked: true, Groups: []Group{{Type: "c14", Label: "[" + s.ID + "]"}}}}
		fit[s.ID] = s.ID
	}
	return l, fit
}

func face(t *testing.T, id, side string, f *Face, d *Drawn, ports, panel string) {
	t.Helper()
	want, err := sockets(ports)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.sockets(); !maps.Equal(got, want) {
		t.Errorf("%s %s: sockets\n  gear %v\n  spec %v", id, side, got, want)
	}
	switch {
	case panel == "" && f != nil && f.Checked:
		t.Errorf("%s %s: checked, but the spec has no %s_panel: nobody wrote down what the source shows", id, side, side)
	case panel != "" && (f == nil || !f.Checked):
		t.Errorf("%s %s: the spec has a panel, so the gear file says checked: true", id, side)
	case panel != "" && d.panel() != spell(panel):
		t.Errorf("%s %s: order\n  gear %s\n  spec %s", id, side, d.panel(), spell(panel))
	}
}

// TestGearMatchesSpec compares every model and part with its spec: the sockets
// of each side by type, speed and PoE, their order, the size, bays and slots.
func TestGearMatchesSpec(t *testing.T) {
	l, specs := load(t)
	for id, g := range l.Gear {
		s, ok := specs[id]
		if !ok || !slices.Contains(s.Gear, id) {
			t.Errorf("%s: no spec in gear/specs.yaml", id)
			continue
		}
		if s.Todo != "" {
			t.Errorf("%s: not ready: %s", id, s.Todo)
		}
		if g.Source != s.Source || g.Seen != s.Seen {
			t.Errorf("%s: source and seen must be the spec's", id)
		}
		if g.U != s.U || !slices.Equal(g.MM, s.MM) || g.Watts != s.Watts || g.VA != s.VA || g.PoE != s.PoE {
			t.Errorf("%s: u, mm, watts, va or poe\n  gear %v %v %v %v %v\n  spec %v %v %v %v %v", id, g.U, g.MM, g.Watts, g.VA, g.PoE, s.U, s.MM, s.Watts, s.VA, s.PoE)
		}
		if got := bays(g.Bays); got != s.Bays {
			t.Errorf("%s: bays\n  gear %s\n  spec %s", id, got, s.Bays)
		}
		slots := []string{}
		for _, x := range g.Slots {
			slots = append(slots, x.ID)
		}
		if got := strings.Join(slots, ", "); got != s.Slots {
			t.Errorf("%s: slots\n  gear %s\n  spec %s", id, got, s.Slots)
		}
		if s.Ports != "none" && s.Front+s.Rear+s.Side+s.Slots == "" {
			t.Errorf("%s: the spec lists no sockets and doesn't say ports: none", id)
		}
		ml, fit := marked(g)
		d := ml.Place(g, fit)
		face(t, id, "front", g.Front, d.Front, s.Front, s.FrontP)
		face(t, id, "rear", g.Rear, d.Rear, s.Rear, s.RearP)
		face(t, id, "side", g.Side, d.Side, s.Side, s.SideP)
	}
	for id, p := range l.Parts {
		s, ok := specs[id]
		if !ok || !slices.Contains(s.Part, id) {
			t.Errorf("part %s: no spec in gear/specs.yaml", id)
			continue
		}
		if !slices.Equal(p.MM, s.MM) {
			t.Errorf("part %s: mm: gear %v, spec %v", id, p.MM, s.MM)
		}
		var d *Drawn
		if p.Front != nil {
			d = l.draw(&Gear{}, p.Front, nil, &counter{keys: map[string]int{}, numbers: map[string]int{}})
		}
		face(t, "part "+id, "front", p.Front, d, s.Front, s.FrontP)
	}
}

// TestGearIsSound checks what the spec can't: words the rest of the app knows,
// and that a model said to be in the port catalog is there under that slug.
func TestGearIsSound(t *testing.T) {
	l, _ := load(t)
	c, err := catalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for id, g := range l.Gear {
		if !slices.Contains(store.RackItemKinds, g.Kind) {
			t.Errorf("%s: kind %q", id, g.Kind)
		}
		if g.NetBox != "" && c.BySlug(g.NetBox) == nil {
			t.Errorf("%s: netbox: no %s in the catalog", id, g.NetBox)
		}
		if g.NetBox != id && c.BySlug(id) != nil {
			t.Errorf("%s: the catalog has this id: netbox must be the same", id)
		}
		for _, n := range append([]string{g.Model}, g.Match...) {
			k := catalog.Norm(g.Brand + " " + n)
			if o := names[k]; o != "" && o != id {
				t.Errorf("%s and %s both answer to %q", id, o, n)
			}
			names[k] = id
		}
	}
}

// TestSpecsAddUp checks the specs themselves, also of models that have no file
// yet: a panel names as many sockets as the list next to it counts.
func TestSpecsAddUp(t *testing.T) {
	_, specs := load(t)
	for id, s := range specs {
		for side, x := range map[string][2]string{"front": {s.Front, s.FrontP}, "rear": {s.Rear, s.RearP}, "side": {s.Side, s.SideP}} {
			if x[1] == "" {
				continue
			}
			want, _ := sockets(x[0])
			n, slots := 0, []string{}
			for _, c := range want {
				n += c
			}
			got := 0
			for col := range strings.FieldsSeq(strings.ReplaceAll(spell(x[1]), "/", " ")) {
				switch {
				case col == "|":
				case strings.HasPrefix(col, "["):
					slots = append(slots, strings.Trim(col, "[]"))
				default:
					got++
				}
			}
			if got != n {
				t.Errorf("%s %s: %d sockets, but its panel names %d: %s", id, side, n, got, spell(x[1]))
			}
			for _, sl := range slots {
				if !slices.Contains(strings.Split(s.Slots, ", "), sl) {
					t.Errorf("%s %s: the panel has [%s], slots doesn't", id, side, sl)
				}
			}
		}
	}
}

// TestKeysStay: cables are saved with these keys, so a model keeps the ones its
// old rack preset drew.
func TestKeysStay(t *testing.T) {
	l, _ := load(t)
	for id, want := range map[string]string{
		"ubiquiti-udm-pro":          "p1 p2 p3 p4 p5 p6 p7 p8 p9 s1 s2",
		"mikrotik-crs326-24g-2s-rm": "p1 p24 s1 s2",
		"dell-r730":                 "bmc ndc.p1 ndc.p4 psu1.in1 psu2.in1",
		"generic-keystone-24":       "1 24",
	} {
		have := map[string]bool{}
		for _, p := range l.Place(l.Gear[id], nil).All() {
			have[p.Key] = true
		}
		for k := range strings.FieldsSeq(want) {
			if !have[k] {
				t.Errorf("%s: no socket with the key %s", id, k)
			}
		}
	}
}

// netboxDiffers are models whose port counts were checked and are right,
// though NetBox's library has others. Every line says why.
var netboxDiffers = map[string]string{
	"cisco-sg300-28":                         "ports 27 and 28 have a copper socket and a cage each; NetBox lists the cage only",
	"rockwell-automation-1783-bms20cgn":      "NetBox lists all 20 as copper; ports 17 and 18 are cages, and the two gigabit ones have a cage and a copper socket each",
	"rockwell-automation-1783-hms4sg8eg4cgn": "NetBox lists 16; the four combination ports have a cage and a copper socket each, and 5 to 8 are cages",
	"synology-ds923-plus":                    "NetBox lists the 10GbE port of the optional E10G22-T1-Mini module; the data sheet has 2",
	"ubiquiti-ups-2u":                        "NetBox counts the two surge-protected pass-through jacks as ports",
}

// TestGearAgreesWithNetBox is a second opinion: the device type library counts
// the same network ports. If not, open the source again; only when it proves
// the spec right does the model get a line above.
func TestGearAgreesWithNetBox(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	for id, g := range l.Gear {
		nb := c.BySlug(g.NetBox)
		if nb == nil {
			continue
		}
		theirs := map[bool]int{} // cage?
		for _, p := range nb.Interfaces {
			if m := p.Media(); m.IsPhysical() {
				theirs[m != model.IfRJ45]++
			}
		}
		count := func(parts map[string]string) map[bool]int {
			n := map[bool]int{}
			for _, p := range l.Place(g, parts).All() {
				if cage, ok := layoutKind(p); ok {
					n[cage]++
				}
			}
			return n
		}
		// It lists some servers with their usual network card, others without.
		empty := map[string]string{}
		for _, s := range g.Slots {
			empty[s.ID] = ""
		}
		own := count(nil)
		differs := !maps.Equal(own, theirs) && !maps.Equal(count(empty), theirs)
		if why := netboxDiffers[id]; differs && why == "" {
			t.Errorf("%s: %d copper and %d cages, NetBox has %d and %d", id, own[false], own[true], theirs[false], theirs[true])
		} else if !differs && why != "" {
			t.Errorf("%s agrees with NetBox now: take its line out of netboxDiffers", id)
		}
	}
}

// layoutKind says whether a socket is a network port, and whether it is a cage.
func layoutKind(p Port) (cage, ok bool) {
	if p.Role == "patch" || p.Role == "pass" || p.Role == "serial" || p.Role == "acp" {
		return false, false
	}
	return Sockets[p.Type].Class == "s", Sockets[p.Type].Class == "s" || p.Type == "rj45"
}
