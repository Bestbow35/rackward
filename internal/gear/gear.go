// Package gear is the shared gear library (decision 0117): exact models with
// every port where it sits, add-on parts, and the user's own devices. It is
// pure: it reads the embedded files and has no store, network or clock.
package gear

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/faceplate"
)

// Gear is one exact model: a file gear/<brand>/<model>.yaml, or one the user made.
type Gear struct {
	ID       string    `yaml:"-" json:"id"` // <brand>-<model>, from the path; "my/…" = the user's; "nb/…" = NetBox
	Brand    string    `yaml:"brand" json:"brand"`
	Model    string    `yaml:"model" json:"model"`
	Name     string    `yaml:"name,omitempty" json:"name,omitempty"` // the everyday name, when it isn't the model
	Category string    `yaml:"category" json:"category"`
	Kind     string    `yaml:"kind" json:"kind"`                       // a store.RackItemKinds word
	Match    []string  `yaml:"match,omitempty" json:"match,omitempty"` // other names it reports or is searched by
	NetBox   string    `yaml:"netbox,omitempty" json:"netbox,omitempty"`
	Look     string    `yaml:"look,omitempty" json:"look,omitempty"`     // optional faceplate preset for a model without a catalog slug
	Rank     int       `yaml:"rank,omitempty" json:"rank,omitempty"`     // 1 = most common; 0 = last
	U        float64   `yaml:"u" json:"u"`                               // rack units; 0 = not made for a rack
	MM       []float64 `yaml:"mm,flow,omitempty" json:"mm,omitempty"`    // width, depth, height
	Mount    string    `yaml:"mount" json:"mount"`                       // rack19 | rack10 | desk | wall | din | board
	Watts    float64   `yaml:"watts,omitempty" json:"watts,omitempty"`   // the most it draws, or gives (UPS)
	VA       float64   `yaml:"va,omitempty" json:"va,omitempty"`         // UPS
	PoE      float64   `yaml:"poe,omitempty" json:"poe,omitempty"`       // PoE budget in watts
	Bays     []BaySet  `yaml:"bays,omitempty" json:"bays,omitempty"`     // more than one: the chassis comes in versions, the first is the usual one
	Slots    []Slot    `yaml:"slots,omitempty" json:"slots,omitempty"`   // where parts go
	Front    *Face     `yaml:"front,omitempty" json:"front,omitempty"`   //
	Rear     *Face     `yaml:"rear,omitempty" json:"rear,omitempty"`     //
	Side     *Face     `yaml:"side,omitempty" json:"side,omitempty"`     // boards: the second edge with sockets
	Panel    *Panel    `yaml:"panel,omitempty" json:"panel,omitempty"`   // the front as it really looks
	Source   string    `yaml:"source,omitempty" json:"source,omitempty"` // the page or document the ports come from
	Seen     string    `yaml:"seen,omitempty" json:"seen,omitempty"`     // page | datasheet | manual | photo | definition
}

// Part is an add-on for a slot: a network card, a power supply, a controller.
type Part struct {
	ID     string    `yaml:"id" json:"id"`
	Brand  string    `yaml:"brand,omitempty" json:"brand,omitempty"`
	Name   string    `yaml:"name" json:"name"`
	Fits   string    `yaml:"fits" json:"fits"` // the Slot.Type it goes in
	Watts  float64   `yaml:"watts,omitempty" json:"watts,omitempty"`
	MM     []float64 `yaml:"mm,flow,omitempty" json:"mm,omitempty"` // a module beside its device: width, depth, height
	Front  *Face     `yaml:"front,omitempty" json:"front,omitempty"`
	Panel  *Panel    `yaml:"panel,omitempty" json:"panel,omitempty"` // of a module beside its device
	Source string    `yaml:"source,omitempty" json:"source,omitempty"`
	Seen   string    `yaml:"seen,omitempty" json:"seen,omitempty"`
}

// Slot is a place for a part. Its sockets are drawn where the face has a group
// with this slot.
type Slot struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	Type string `yaml:"type" json:"type"`                     // pcie, ndc, flom, psu, opt, emm, iom, card, net, node, ilo, lcc
	Part string `yaml:"part,omitempty" json:"part,omitempty"` // fitted unless the user says otherwise
}

// BaySet is one drive layout.
type BaySet struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	Bays []Bays `yaml:"sets" json:"sets"`
}

// Bays are drive bays of one size on one side.
type Bays struct {
	Side  string `yaml:"side" json:"side"` // front | rear | inside
	Size  string `yaml:"size" json:"size"` // 3.5 | 2.5 | 1.8 | m.2
	Count int    `yaml:"count" json:"count"`
	Rows  int    `yaml:"rows,omitempty" json:"rows,omitempty"`
}

// Face is one side of a device. Checked = the place of every socket was read
// from a figure or photo; otherwise only their number and type are known.
type Face struct {
	Checked bool    `yaml:"checked" json:"checked"`
	Groups  []Group `yaml:"groups" json:"groups"`
}

// Group is a block of equal sockets, left to right as you look at that side.
type Group struct {
	Type    string   `yaml:"type,omitempty" json:"type,omitempty"`   // a key of Sockets
	Slot    string   `yaml:"slot,omitempty" json:"slot,omitempty"`   // instead of Type: the part in this slot goes here
	Speed   string   `yaml:"speed,omitempty" json:"speed,omitempty"` // 480M, 1G, 2.5G …
	Count   int      `yaml:"count,omitempty" json:"count,omitempty"` // default 1
	Rows    int      `yaml:"rows,omitempty" json:"rows,omitempty"`   // default 1
	Order   string   `yaml:"order,omitempty" json:"order,omitempty"` // odd-top (default for 2+ rows) | even-top | sequential (row by row) | bottom-up (row by row from the lowest) | descending (one row, highest number left)
	Start   int      `yaml:"start,omitempty" json:"start,omitempty"` // first printed number; default: goes on from the group before of the same class
	Key     int      `yaml:"key,omitempty" json:"key,omitempty"`     // number of the first key when it isn't the next free one
	Label   string   `yaml:"label,omitempty" json:"label,omitempty"` // printed name when it isn't a number
	Labels  []string `yaml:"labels,flow,omitempty" json:"labels,omitempty"`
	Titles  []string `yaml:"titles,flow,omitempty" json:"titles,omitempty"` // what each is for: WAN, LAN
	Role    string   `yaml:"role,omitempty" json:"role,omitempty"`          // mgmt | patch | pass | power | power-out | in | serial | acp
	PoE     string   `yaml:"poe,omitempty" json:"poe,omitempty"`            // poe | poe+ | poe++ | poe+++ | poe-in
	Shared  bool     `yaml:"shared,omitempty" json:"shared,omitempty"`      // a combination port: works instead of another one
	Below   bool     `yaml:"below,omitempty" json:"below,omitempty"`        // under the group before it, in the same columns
	Break   bool     `yaml:"break,omitempty" json:"break,omitempty"`        // starts the next line down
	Gap     int      `yaml:"gap,omitempty" json:"gap,omitempty"`            // port widths left empty before it
	Cluster int      `yaml:"cluster,omitempty" json:"cluster,omitempty"`    // columns between the small gaps
	Names   string   `yaml:"names,omitempty" json:"names,omitempty"`        // how the device names these ports, when their order doesn't tell which is which: Gi1/{n}
}

// Socket is what a type of socket is called, and the class its key starts with.
type Socket struct {
	Class string // p copper, s cage, c console, u USB, v video, a audio, d card, x storage, in power in, o outlet
	Label string // printed when the group has no label; "" = its number
}

// Sockets are the types a group can have.
var Sockets = map[string]Socket{
	"rj45": {"p", ""},
	"sfp":  {"s", ""}, "sfp+": {"s", ""}, "sfp28": {"s", ""}, "qsfp+": {"s", ""}, "qsfp28": {"s", ""}, "lc": {"p", ""},
	"console-rj45": {"c", "Console"}, "console-db9": {"c", "Console"}, "console-usb": {"c", "Console"}, "console-rj12": {"c", "Console"}, "db9": {"c", "Serial"},
	"usb-a": {"u", "USB"}, "usb-b": {"u", "USB-B"}, "usb-c": {"u", "USB-C"}, "usb-micro": {"u", "USB"}, "ps2": {"u", "PS2"},
	"hdmi": {"v", "HDMI"}, "mini-hdmi": {"v", "HDMI"}, "micro-hdmi": {"v", "HDMI"}, "dp": {"v", "DP"}, "mini-dp": {"v", "DP"}, "vga": {"v", "VGA"},
	"audio": {"a", "Audio"}, "card": {"d", "microSD"},
	"esata": {"x", "eSATA"}, "sff-8088": {"x", "SAS"}, "sff-8436": {"x", "SAS"}, "sff-8644": {"x", "SAS"},
	"c14": {"in", "AC"}, "c20": {"in", "AC"}, "c8": {"in", "AC"}, "cord": {"in", "AC"}, "dc": {"in", "DC"},
	"nema-5-15r": {"o", ""}, "nema-5-20r": {"o", ""}, "c13": {"o", ""}, "c19": {"o", ""}, "schuko": {"o", ""}, "bs1363": {"o", ""},
}

var (
	idPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	speeds     = []string{"", "100M", "480M", "1G", "2.5G", "5G", "10G", "20G", "25G", "40G", "80G", "100G"}
	poes       = []string{"", "poe", "poe+", "poe++", "poe+++", "poe-in"}
	roles      = []string{"", "mgmt", "patch", "pass", "power", "power-out", "in", "serial", "acp"}
	orders     = []string{"", "odd-top", "even-top", "sequential", "bottom-up", "descending"}
	mounts     = []string{"rack19", "rack10", "desk", "wall", "din", "board"}
	seens      = []string{"", "page", "datasheet", "manual", "photo", "definition"}
	baySizes   = []string{"3.5", "2.5", "1.8", "m.2"}
	baySides   = []string{"front", "rear", "inside"}
	Categories = []string{"network", "wifi", "servers", "storage", "computers", "boards", "power", "cabling", "console", "other"}
)

// Port is one socket in its place.
type Port struct {
	Key    string `json:"key"` // p7, s2, bmc, in1 …: what a cable is saved with
	Label  string `json:"label"`
	Title  string `json:"title,omitempty"`
	Type   string `json:"type"`
	Speed  string `json:"speed,omitempty"`
	PoE    string `json:"poe,omitempty"`
	Role   string `json:"role,omitempty"`
	Shared bool   `json:"shared,omitempty"`
	Row    int    `json:"row"` // in its block, 0 = top left
	Col    int    `json:"col"`
}

// Block is one group with its sockets placed.
type Block struct {
	Rows    int    `json:"rows"`
	Cols    int    `json:"cols"`
	Gap     int    `json:"gap,omitempty"`
	Cluster int    `json:"cluster,omitempty"`
	Slot    string `json:"slot,omitempty"` // it belongs to this slot; no ports = the slot is empty
	Ports   []Port `json:"ports"`
}

// Drawn is a face ready to draw: lines from top to bottom, blocks left to right.
type Drawn struct {
	Checked bool      `json:"checked"`
	Lines   [][]Block `json:"lines"`
}

// Faces are a device's sides.
type Faces struct {
	Front *Drawn `json:"front,omitempty"`
	Rear  *Drawn `json:"rear,omitempty"`
	Side  *Drawn `json:"side,omitempty"`
}

type counter struct {
	keys, numbers map[string]int
	kind          string
}

// Place puts every socket in its place, with the parts in their slots
// (slot id → part id; "" = left empty, missing = the slot's usual part).
func (l *Library) Place(g *Gear, parts map[string]string) Faces {
	c := &counter{keys: map[string]int{}, numbers: map[string]int{}, kind: g.Kind}
	face := func(f *Face) *Drawn {
		if f == nil {
			return nil
		}
		return l.draw(g, f, parts, c)
	}
	return Faces{Front: face(g.Front), Rear: face(g.Rear), Side: face(g.Side)}
}

func (l *Library) draw(g *Gear, f *Face, parts map[string]string, c *counter) *Drawn {
	d := &Drawn{Checked: f.Checked, Lines: [][]Block{{}}}
	for _, gr := range f.Groups {
		if gr.Break && len(d.Lines[len(d.Lines)-1]) > 0 {
			d.Lines = append(d.Lines, []Block{})
		}
		line := &d.Lines[len(d.Lines)-1]
		if gr.Slot == "" {
			b := gr.place(c)
			if n := len(*line); gr.Below && n > 0 {
				(*line)[n-1].under(b)
				continue
			}
			*line = append(*line, b)
			continue
		}
		b := Block{Slot: gr.Slot, Rows: 1, Cols: 1, Gap: gr.Gap, Ports: []Port{}}
		if x := l.PartBlock(fitted(g, gr.Slot, parts)); x != nil {
			b.Rows, b.Cols, b.Ports = x.Rows, x.Cols, x.Ports
			for i := range b.Ports {
				b.Ports[i].Key = gr.Slot + "." + b.Ports[i].Key
			}
			d.Checked = d.Checked && l.Parts[fitted(g, gr.Slot, parts)].Front.Checked
		}
		if n := len(*line); gr.Below && n > 0 && len(b.Ports) > 0 && len((*line)[n-1].Ports) > 0 {
			(*line)[n-1].under(b)
			continue
		}
		*line = append(*line, b)
	}
	return d
}

// PartBlock is a part's sockets as one block; keys get the slot in front
// ("pcie1.p1") when it is fitted. nil = it has none.
func (l *Library) PartBlock(id string) *Block {
	p := l.Parts[id]
	if p == nil || p.Front == nil {
		return nil
	}
	c := &counter{keys: map[string]int{}, numbers: map[string]int{}}
	b := Block{Rows: 1, Ports: []Port{}}
	at, high := 0, 0 // where the group before began, and how many rows are there
	for i, g := range p.Front.Groups {
		x := g.place(c)
		if g.Below && i > 0 {
			for i := range x.Ports {
				x.Ports[i].Row += high
			}
			x.Rows += high
		} else {
			at = len(columns(b))
		}
		high = x.Rows
		for i := range x.Ports {
			x.Ports[i].Col += at
		}
		b.Rows, b.Ports = max(b.Rows, x.Rows), append(b.Ports, x.Ports...)
	}
	b.Cols = max(1, len(columns(b)))
	return &b
}

func fitted(g *Gear, slot string, parts map[string]string) string {
	if id, ok := parts[slot]; ok {
		return id
	}
	for _, s := range g.Slots {
		if s.ID == slot {
			return s.Part
		}
	}
	return ""
}

func (b *Block) under(x Block) {
	for _, p := range x.Ports {
		p.Row += b.Rows
		b.Ports = append(b.Ports, p)
	}
	b.Rows, b.Cols = b.Rows+x.Rows, max(b.Cols, x.Cols)
}

func (gr Group) place(c *counter) Block {
	s := Sockets[gr.Type]
	n, rows := max(gr.Count, 1), max(gr.Rows, 1)
	cols := (n + rows - 1) / rows
	b := Block{Rows: rows, Cols: cols, Gap: gr.Gap, Cluster: gr.Cluster, Ports: make([]Port, 0, n)}
	class := s.Class
	switch {
	case gr.Role == "mgmt" && slices.Contains([]string{"server", "storage", "computer"}, c.kind):
		class = "bmc"
	case gr.Role == "mgmt" || gr.Role == "acp" || gr.Role == "serial":
		class = "m"
	case gr.Role == "power":
		class = "in"
	}
	first := cmp.Or(gr.Key, c.keys[class]+1)
	c.keys[class] = max(c.keys[class], first+n-1)
	start := gr.Start
	if start == 0 {
		start = c.numbers[class] + 1
	}
	c.numbers[class] = max(c.numbers[class], start+n-1)
	for i := range n {
		p := Port{Key: class + strconv.Itoa(first+i), Label: strconv.Itoa(start + i), Type: gr.Type, Speed: gr.Speed, PoE: gr.PoE, Role: gr.Role, Shared: gr.Shared}
		if class == "bmc" && first+i == 1 {
			p.Key = "bmc" // as racks saved it before
		}
		if gr.Role == "patch" {
			p.Key = strconv.Itoa(start + i) // patch panels: the bare number; the back adds "r"
		}
		switch {
		case i < len(gr.Labels):
			p.Label = gr.Labels[i]
		case gr.Label != "":
			p.Label = gr.Label
		case gr.Role == "mgmt":
			p.Label = "Mgmt"
		case gr.Role == "power":
			p.Label = "DC"
		case s.Label != "":
			p.Label = s.Label
		}
		if i < len(gr.Titles) {
			p.Title = gr.Titles[i]
		}
		switch {
		case gr.Order == "descending":
			p.Col = cols - 1 - i
		case gr.Order == "sequential" || rows == 1:
			p.Row, p.Col = i/cols, i%cols
		case gr.Order == "even-top":
			p.Row, p.Col = rows-1-i%rows, i/rows
		case gr.Order == "bottom-up":
			p.Row, p.Col = rows-1-i/cols, i%cols
		default:
			p.Row, p.Col = i%rows, i/rows
		}
		b.Ports = append(b.Ports, p)
	}
	return b
}

// columns are a block's sockets column by column, each from top to bottom.
func columns(b Block) [][]Port {
	out := [][]Port{}
	for _, p := range b.Ports {
		for len(out) <= p.Col {
			out = append(out, nil)
		}
		out[p.Col] = append(out[p.Col], p)
	}
	for _, c := range out {
		slices.SortFunc(c, func(a, b Port) int { return a.Row - b.Row })
	}
	return out
}

// Library is the embedded gear by id, and the user's own.
type Library struct {
	Gear  map[string]*Gear
	Parts map[string]*Part
	// NetBox makes gear of a port catalog type ("nb/<slug>"); nil = none. Set once, at the start.
	NetBox func(slug string) *Gear

	mu  sync.RWMutex
	own map[string]*Gear
}

// SetOwn replaces the user's own devices (ids "my/…").
func (l *Library) SetOwn(own map[string]*Gear) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.own = own
}

// Own are the user's devices. Don't change the map.
func (l *Library) Own() map[string]*Gear {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.own
}

// Get is a model by id: built in, the user's, or a NetBox type; nil = none.
func (l *Library) Get(id string) *Gear {
	if slug, ok := strings.CutPrefix(id, "nb/"); ok && l.NetBox != nil {
		return l.NetBox(slug)
	}
	if g := l.Own()[id]; g != nil {
		return g
	}
	return l.Gear[id]
}

// Load reads <brand>/<model>.yaml and parts.yaml.
func Load(fsys fs.FS) (*Library, error) {
	l := &Library{Gear: map[string]*Gear{}, Parts: map[string]*Part{}}
	b, err := fs.ReadFile(fsys, "parts.yaml")
	if err != nil {
		return nil, err
	}
	var parts []*Part
	if err := strict(b, &parts); err != nil {
		return nil, fmt.Errorf("parts.yaml: %w", err)
	}
	for _, p := range parts {
		if l.Parts[p.ID] != nil {
			return nil, fmt.Errorf("parts.yaml: %s is there twice", p.ID)
		}
		if err := p.check(); err != nil {
			return nil, fmt.Errorf("parts.yaml: %s: %w", p.ID, err)
		}
		l.Parts[p.ID] = p
		if p.Panel != nil {
			b := l.PartBlock(p.ID)
			if b == nil {
				b = &Block{}
			}
			if err := p.Panel.check(p.MM, b.Ports); err != nil {
				return nil, fmt.Errorf("parts.yaml: %s: %w", p.ID, err)
			}
		}
	}
	files, err := fs.Glob(fsys, "*/*.yaml")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		g, err := l.Parse(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		g.ID = path.Dir(f) + "-" + strings.TrimSuffix(path.Base(f), ".yaml")
		if !idPattern.MatchString(g.ID) {
			return nil, fmt.Errorf("%s: file names are lowercase letters, digits and dashes", f)
		}
		l.Gear[g.ID] = g
	}
	return l, nil
}

func strict(b []byte, to any) error {
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	return d.Decode(to)
}

// Parse reads and checks one device; the id is the caller's.
func (l *Library) Parse(b []byte) (*Gear, error) {
	var g Gear
	if err := strict(b, &g); err != nil {
		return nil, err
	}
	return &g, l.Check(&g)
}

// Check says what is wrong with a device, naming the field.
func (l *Library) Check(g *Gear) error {
	switch {
	case strings.TrimSpace(g.Brand) == "" || strings.TrimSpace(g.Model) == "":
		return errors.New("brand and model: required")
	case len(g.Brand) > 60 || len(g.Model) > 60 || len(g.Name) > 80:
		return errors.New("brand, model or name: too long")
	case !slices.Contains(Categories, g.Category):
		return fmt.Errorf("category: one of %s", strings.Join(Categories, ", "))
	case !slices.Contains(mounts, g.Mount):
		return fmt.Errorf("mount: one of %s", strings.Join(mounts, ", "))
	case g.U < 0 || g.U > 50 || g.U*2 != float64(int(g.U*2)):
		return errors.New("u: 0 to 50, in halves")
	case len(g.MM) != 0 && len(g.MM) != 3:
		return errors.New("mm: width, depth and height")
	case !slices.Contains(seens, g.Seen):
		return fmt.Errorf("seen: one of %s", strings.Join(seens[1:], ", "))
	}
	if err := faceplate.CheckLook(g.Look); err != nil {
		return err
	}
	slots := map[string]bool{}
	for _, s := range g.Slots {
		p := l.Parts[s.Part]
		switch {
		case s.ID == "" || s.Type == "" || slots[s.ID]:
			return fmt.Errorf("slots: %q needs its own id and a type", s.ID)
		case s.Part != "" && (p == nil || p.Fits != s.Type):
			return fmt.Errorf("slots: %s: no part %q that fits %s", s.ID, s.Part, s.Type)
		}
		slots[s.ID] = true
	}
	for _, set := range g.Bays {
		for _, b := range set.Bays {
			if b.Count < 1 || !slices.Contains(baySizes, b.Size) || !slices.Contains(baySides, b.Side) {
				return fmt.Errorf("bays: %s: side, size and count", set.ID)
			}
		}
	}
	for name, f := range map[string]*Face{"front": g.Front, "rear": g.Rear, "side": g.Side} {
		if err := f.check(slots); err != nil {
			return fmt.Errorf("%s.%w", name, err)
		}
	}
	seen := map[string]bool{}
	for _, p := range l.Place(g, nil).All() {
		if seen[p.Key] {
			return fmt.Errorf("two sockets have the key %s: set key", p.Key)
		}
		seen[p.Key] = true
	}
	if g.Panel == nil {
		return nil
	}
	own := []Port{} // the sockets in its slots are on the panels of the parts
	if front := l.Place(g, nil).Front; front != nil {
		for _, b := range slices.Concat(front.Lines...) {
			for _, x := range b.Ports {
				if !strings.Contains(x.Key, ".") {
					own = append(own, x)
				}
			}
		}
	}
	return g.Panel.check(g.MM, own)
}

func (p *Part) check() error {
	if !idPattern.MatchString(p.ID) || p.Name == "" || p.Fits == "" {
		return errors.New("id, name and fits: required")
	}
	if len(p.MM) != 0 && len(p.MM) != 3 {
		return errors.New("mm: width, depth and height")
	}
	return p.Front.check(nil)
}

func (f *Face) check(slots map[string]bool) error {
	if f == nil {
		return nil
	}
	total := 0
	for i, g := range f.Groups {
		_, known := Sockets[g.Type]
		switch at := fmt.Sprintf("groups[%d]", i); {
		case g.Slot != "" && (g.Type != "" || !slots[g.Slot]):
			return fmt.Errorf("%s.slot: %q isn't one of its slots", at, g.Slot)
		case g.Slot == "" && !known:
			return fmt.Errorf("%s.type: %q isn't a socket", at, g.Type)
		case g.Count < 0 || g.Rows < 0 || g.Rows > 8 || g.Start < 0 || g.Key < 0 || g.Gap < 0 || g.Gap > 24 || g.Cluster < 0:
			return fmt.Errorf("%s: a number is out of range", at)
		case !slices.Contains(speeds, g.Speed) || !slices.Contains(poes, g.PoE) || !slices.Contains(roles, g.Role) || !slices.Contains(orders, g.Order):
			return fmt.Errorf("%s: unknown speed, poe, role or order", at)
		case g.Order == "descending" && g.Rows > 1:
			return fmt.Errorf("%s: descending is for one row", at)
		case len(g.Names) > 40 || g.Names != "" && g.Count > 1 && !strings.Contains(g.Names, "{n}"):
			return fmt.Errorf("%s.names: needs {n} where the port number goes", at)
		case len(g.Labels) > max(g.Count, 1) || len(g.Titles) > max(g.Count, 1) || len(g.Label) > 40:
			return fmt.Errorf("%s: too many labels, or one is too long", at)
		}
		total += max(g.Count, 1)
	}
	if total > 256 {
		return errors.New("groups: more than 256 sockets")
	}
	return nil
}

// Network says whether a cable of the network goes in it; a panel's jacks and a
// UPS's surge-protected pair only pass one on.
func (p Port) Network() bool {
	return slices.Contains([]string{"rj45", "sfp", "sfp+", "sfp28", "qsfp+", "qsfp28"}, p.Type) &&
		!slices.Contains([]string{"patch", "pass", "serial", "acp"}, p.Role)
}

// SocketText names a socket the way it is printed: "Port 7", "WAN", "Outlet 3",
// "PCIe slot 1: Port 1". "" = no such model or socket. The same words as
// socketText in web/src/gear.ts.
func (l *Library) SocketText(id string, parts map[string]string, key string) string {
	g := l.Get(id)
	if g == nil {
		return ""
	}
	all := l.Place(g, parts).All()
	i := slices.IndexFunc(all, func(p Port) bool { return p.Key == key })
	if i < 0 {
		return ""
	}
	p := all[i]
	text := cmp.Or(p.Title, p.Label)
	if _, err := strconv.ParseUint(p.Label, 10, 32); err == nil {
		text = "Port " + p.Label
		if strings.HasPrefix(p.Key, "o") {
			text = "Outlet " + p.Label
		}
		if p.Title != "" {
			text += " (" + p.Title + ")"
		}
	}
	if slot, _, ok := strings.Cut(key, "."); ok {
		for _, s := range g.Slots {
			if s.ID == slot {
				return s.Name + ": " + text
			}
		}
	}
	return text
}

// All are the sockets of every side.
func (f Faces) All() []Port {
	out := []Port{}
	for _, d := range []*Drawn{f.Front, f.Rear, f.Side} {
		if d == nil {
			continue
		}
		for _, line := range d.Lines {
			for _, b := range line {
				out = append(out, b.Ports...)
			}
		}
	}
	return out
}
