package faceplate

import (
	"cmp"
	"context"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/faceplates"
	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/model"
)

// Layout sources, strongest first (decision 0003 resolution order).
const (
	SourceOverride  = "override"   // saved from the UI for this device
	SourceLocalHint = "local-hint" // <faceplates.dir>/<vendor>/<model>.yaml
	SourceHint      = "hint"       // embedded faceplates/<vendor>/<model>.yaml
	SourceRule      = "rule"       // catalog ports + faceplates/_rules.yaml (approximate)
	SourceCatalog   = "catalog"    // catalog ports + generic layout (approximate)
	SourceGeneric   = "generic"    // the collector's own ports + generic layout (approximate)
)

// Device is what the resolver needs to know about a device.
type Device struct {
	ID        string
	Vendor    string
	Model     string
	ModelCode string
	OS        string
}

// Override is a per-device choice saved from the UI.
type Override struct {
	DeviceID  string    `json:"device_id"`
	Model     string    `json:"model,omitempty"` // catalog slug chosen with "choose model"
	Layout    *Layout   `json:"layout,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// OverrideStore reads saved overrides (internal/store).
type OverrideStore interface {
	FaceplateOverride(ctx context.Context, deviceID string) (*Override, error)
}

// Online looks up models missing from the embedded catalog (faceplates.online).
type Online interface {
	LookupType(ctx context.Context, vendor string, models []string) (*catalog.DeviceType, error)
	LookupUniFi(ctx context.Context, code string) (catalog.UniFiModel, bool)
}

// Match is the catalog entry a device's model resolved to.
type Match struct {
	// By is how: override | alias | unifi-catalog | part_number | model | slug | online.
	By    string `json:"by"`
	Input string `json:"input"` // the model string that matched
	// SKU and Name come from a vendor code catalog (UniFi) and may be set
	// without a device type.
	SKU          string `json:"sku,omitempty"`
	Name         string `json:"name,omitempty"`
	Slug         string `json:"slug,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	PartNumber   string `json:"part_number,omitempty"`

	Type *catalog.DeviceType `json:"-"`
}

// DisplayName is the best human model name: product name, else part number / model.
func (m *Match) DisplayName() string {
	if m == nil {
		return ""
	}
	for _, s := range []string{m.Name, m.Model, m.PartNumber, m.SKU} {
		if s != "" {
			return s
		}
	}
	return ""
}

// Faceplate is a device's resolved front panel.
type Faceplate struct {
	Source      string  `json:"source"`
	Approximate bool    `json:"approximate"`
	HintFile    string  `json:"hint_file,omitempty"`
	Rule        string  `json:"rule,omitempty"`
	Match       *Match  `json:"match"` // nil = the model isn't in the catalog
	HeightU     float64 `json:"height_u"`
	Groups      []Block `json:"groups"`
	// Extra are live physical ports with no place on the layout, drawn in an
	// extra row so nothing is hidden.
	Extra []string `json:"extra"`
	// Layout is the layout used, in hint-file form (for "Export faceplate"
	// and the editor).
	Layout *Layout `json:"layout"`
	// Override is set when the device has a saved override.
	Override *Override `json:"override,omitempty"`
}

// Block is one drawn group of ports.
type Block struct {
	Type        string `json:"type"`
	Label       string `json:"label,omitempty"`
	Rows        int    `json:"rows"`
	Cols        int    `json:"cols"`
	ClusterCols int    `json:"cluster_cols,omitempty"` // gap after every N columns
	Ports       []Slot `json:"ports"`
}

// Slot is one port position.
type Slot struct {
	Slot   int    `json:"slot"`   // 1-based position across the whole faceplate
	Number int    `json:"number"` // printed port number
	Row    int    `json:"row"`
	Col    int    `json:"col"`
	Label  string `json:"label"`
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"` // name the layout expects (pattern / catalog)
	PoE    bool   `json:"poe,omitempty"`  // catalog: supplies PoE
	// Interface is the live interface on this slot ("" = not reported).
	Interface string `json:"interface,omitempty"`
	MatchedBy string `json:"matched_by,omitempty"` // name | port_index
}

// Resolver resolves faceplates. Safe for concurrent use.
type Resolver struct {
	Catalog   *catalog.Catalog
	Embedded  *Hints
	Local     *Hints
	Rules     *Rules
	Aliases   Aliases
	Overrides OverrideStore
	Online    Online // nil = online fetch off
	Log       *slog.Logger
}

// Options configure New.
type Options struct {
	LocalDir   string // faceplates.dir: extra hint files ("" = none)
	CatalogDir string // overlay from `rackward catalog update` ("" = embedded only)
	Overrides  OverrideStore
	Online     Online
	Log        *slog.Logger
}

// New loads the embedded catalog, hints, rules and aliases, plus the local
// hint directory and catalog overlay when configured. Broken hint files are
// logged and skipped; a broken built-in rules or aliases file is an error.
func New(o Options) (*Resolver, error) {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	cat, err := catalog.Load(o.CatalogDir)
	if err != nil {
		return nil, err
	}
	rb, err := fs.ReadFile(faceplates.FS, "_rules.yaml")
	if err != nil {
		return nil, err
	}
	rules, err := ParseRules(rb)
	if err != nil {
		return nil, err
	}
	ab, err := fs.ReadFile(faceplates.FS, "aliases.yaml")
	if err != nil {
		return nil, err
	}
	aliases, err := ParseAliases(ab)
	if err != nil {
		return nil, err
	}
	r := &Resolver{Catalog: cat, Embedded: LoadHints(faceplates.FS), Rules: rules, Aliases: aliases,
		Overrides: o.Overrides, Online: o.Online, Log: o.Log}
	for _, e := range r.Embedded.Errors {
		o.Log.Error("faceplates: built-in hint file skipped", "err", e)
	}
	r.Local = LoadHints(nil)
	if o.LocalDir != "" {
		r.Local = LoadHints(os.DirFS(o.LocalDir))
		for _, e := range r.Local.Errors {
			o.Log.Warn("faceplates: hint file skipped", "dir", o.LocalDir, "err", e)
		}
	}
	o.Log.Info("faceplates: loaded", "device_types", cat.Len(), "catalog_commit", short(cat.Source.Commit),
		"hints", r.Embedded.Len(), "local_hints", r.Local.Len(), "rules", len(rules.Rules), "online", o.Online != nil)
	return r, nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func isUbiquiti(vendor string) bool {
	v := catalog.Norm(vendor)
	return v == "" || strings.HasPrefix(v, "ubiquiti") || v == "ui"
}

// Match resolves a device's model to the catalog. fetch allows the online
// lookup (when configured); the map and lists never fetch, only a device's
// ports page does.
func (r *Resolver) Match(ctx context.Context, d Device, slugOverride string, fetch bool) *Match {
	if slugOverride != "" {
		if t := r.Catalog.BySlug(slugOverride); t != nil {
			return typeMatch(t, "override", slugOverride)
		}
		if fetch && r.Online != nil {
			if t, err := r.Online.LookupType(ctx, "", []string{slugOverride}); err == nil && t != nil {
				return typeMatch(t, "override", slugOverride)
			}
		}
	}
	inputs := []string{}
	for _, s := range []string{d.Model, d.ModelCode} {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(inputs, s) {
			inputs = append(inputs, s)
		}
	}
	// 1. aliases.yaml (manual overrides only)
	for _, in := range inputs {
		if pn := r.Aliases.Find(d.Vendor, in); pn != "" {
			if t, _ := r.Catalog.Lookup(d.Vendor, pn); t != nil {
				return typeMatch(t, "alias", in)
			}
		}
	}
	// 2. vendor code catalogs (UniFi): code → SKU → device type
	var sku *Match
	if isUbiquiti(d.Vendor) {
		for _, in := range inputs {
			um, ok := r.Catalog.UniFiCode(in)
			if !ok && fetch && r.Online != nil {
				um, ok = r.Online.LookupUniFi(ctx, in)
			}
			if !ok {
				continue
			}
			if t, _ := r.Catalog.Lookup("Ubiquiti", um.SKU); t != nil {
				m := typeMatch(t, "unifi-catalog", in)
				m.SKU, m.Name = um.SKU, um.Name
				return m
			}
			sku = &Match{By: "unifi-catalog", Input: in, SKU: um.SKU, Name: um.Name, Manufacturer: "Ubiquiti"}
			inputs = append([]string{um.SKU}, inputs...)
			break
		}
	}
	// 3. the catalog itself: part number > model > slug
	for _, in := range inputs {
		if t, how := r.Catalog.Lookup(d.Vendor, in); t != nil {
			m := typeMatch(t, how, in)
			if sku != nil {
				m.SKU, m.Name, m.By = sku.SKU, sku.Name, "unifi-catalog"
			}
			return m
		}
	}
	// 4. online (opt-in)
	if fetch && r.Online != nil && len(inputs) > 0 {
		t, err := r.Online.LookupType(ctx, d.Vendor, inputs)
		if err != nil {
			r.Log.Warn("faceplates: online lookup failed", "vendor", d.Vendor, "models", inputs, "err", err)
		} else if t != nil {
			m := typeMatch(t, "online", inputs[0])
			if sku != nil {
				m.SKU, m.Name = sku.SKU, sku.Name
			}
			return m
		}
	}
	return sku // nil, or a SKU without a device type
}

func typeMatch(t *catalog.DeviceType, by, in string) *Match {
	return &Match{By: by, Input: in, Slug: t.Slug, Manufacturer: t.Manufacturer, Model: t.Model,
		PartNumber: t.PartNumber, Type: t}
}

// Resolve builds a device's faceplate from its live interfaces. fetch allows
// the online lookup (when configured) for a model the catalog lacks.
func (r *Resolver) Resolve(ctx context.Context, d Device, live []model.Interface, fetch bool) *Faceplate {
	var ov *Override
	if r.Overrides != nil && d.ID != "" {
		o, err := r.Overrides.FaceplateOverride(ctx, d.ID)
		if err != nil {
			r.Log.Warn("faceplates: read override", "device", d.ID, "err", err)
		}
		ov = o
	}
	slug := ""
	if ov != nil {
		slug = ov.Model
	}
	m := r.Match(ctx, d, slug, fetch)
	fp := &Faceplate{Match: m, Override: ov, Extra: []string{}, Groups: []Block{}}
	if m != nil && m.Type == nil && m.SKU == "" {
		fp.Match = nil
	}

	hintKeys := []string{}
	if m != nil {
		hintKeys = append(hintKeys, m.PartNumber, m.SKU, m.Model)
	}
	hintKeys = append(hintKeys, d.Model, d.ModelCode)
	var t *catalog.DeviceType
	if m != nil {
		t = m.Type
	}
	phys := physical(live)

	var layout *Layout
	var catalogPorts []catalog.Port
	switch {
	case ov != nil && ov.Layout != nil:
		layout, fp.Source = ov.Layout, SourceOverride
	case r.Local.Find(d.Vendor, hintKeys...) != nil:
		layout, fp.Source = r.Local.Find(d.Vendor, hintKeys...), SourceLocalHint
		fp.HintFile = layout.file
	case r.Embedded.Find(d.Vendor, hintKeys...) != nil:
		layout, fp.Source = r.Embedded.Find(d.Vendor, hintKeys...), SourceHint
		fp.HintFile = "faceplates/" + layout.file
	case t != nil:
		catalogPorts = t.Interfaces
		rule := r.Rules.Find(t)
		layout = catalogLayout(t, rule)
		fp.Source, fp.Approximate = SourceCatalog, true
		if rule != nil {
			fp.Source, fp.Rule = SourceRule, rule.ModelPattern
		}
	default:
		layout = liveLayout(phys)
		fp.Source, fp.Approximate = SourceGeneric, true
	}
	if layout == nil || len(layout.Groups) == 0 {
		fp.Layout = &Layout{Model: modelName(d, m), Groups: []Group{}}
		for _, x := range phys {
			fp.Extra = append(fp.Extra, x.Name)
		}
		return fp
	}
	fp.Layout = layout
	fp.HeightU = layout.HeightU
	if fp.HeightU == 0 && t != nil {
		fp.HeightU = t.UHeight
	}
	if catalogPorts == nil && t != nil && len(t.Interfaces) == layout.PortCount() {
		catalogPorts = t.Interfaces // same port count: borrow catalog names and PoE
	}
	fp.Groups = place(layout, catalogPorts, d.OS)
	if fp.Source == SourceGeneric {
		assignInOrder(fp.Groups, phys)
	} else {
		fp.Extra = assign(fp.Groups, phys)
	}
	return fp
}

func modelName(d Device, m *Match) string {
	if s := m.DisplayName(); s != "" {
		if m.PartNumber != "" {
			return m.PartNumber
		}
		return s
	}
	return cmp.Or(d.Model, d.ModelCode, "unknown")
}

// physical returns the device's named physical ports, sorted by port index
// (0 last) then natural name order.
func physical(live []model.Interface) []model.Interface {
	var out []model.Interface
	for _, x := range live {
		if x.Name != "" && x.Kind.IsPhysical() {
			out = append(out, x)
		}
	}
	slices.SortStableFunc(out, func(a, b model.Interface) int {
		ai, bi := a.PortIndex, b.PortIndex
		if ai != bi {
			if ai == 0 {
				return 1
			}
			if bi == 0 {
				return -1
			}
			return ai - bi
		}
		return naturalCmp(a.Name, b.Name)
	})
	return out
}

// naturalCmp orders "eno2" before "eno10".
func naturalCmp(a, b string) int {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if c := cmp.Compare(len(na), len(nb)); c != 0 {
				return c
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// mediaName is the hint-file type for an interface kind.
func mediaName(k model.InterfaceKind) string {
	switch k {
	case model.IfRJ45, model.IfSFP, model.IfSFPPlus, model.IfSFP28, model.IfQSFP:
		return string(k)
	}
	return "rj45"
}

// runs splits ports into blocks of consecutive same-media ports.
func runs[T any](ps []T, media func(T) model.InterfaceKind) [][]T {
	var out [][]T
	for i, p := range ps {
		if i == 0 || media(p) != media(ps[i-1]) {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], p)
	}
	return out
}

// genericBlock is the plan's generic layout: 2 rows (odd on top) above 12 ports.
func genericBlock(n int) (rows int, order string) {
	if n > 12 {
		return 2, "odd-top"
	}
	return 1, "sequential"
}

// catalogLayout lays out a device type's ports with a vendor rule, or the
// generic layout when there is none.
func catalogLayout(t *catalog.DeviceType, rule *Rule) *Layout {
	l := &Layout{Model: t.Name(), HeightU: t.UHeight}
	for _, run := range runs(t.Interfaces, catalog.Port.Media) {
		g := Group{Type: mediaName(run[0].Media()), Count: len(run)}
		g.Rows, g.Order = genericBlock(len(run))
		if rule != nil {
			bl := rule.Cages
			if run[0].Media() == model.IfRJ45 {
				bl = rule.Copper
			}
			if bl != nil {
				g.Rows, g.Order, g.Cluster = max(bl.Rows, 1), bl.Order, bl.Cluster
			}
		}
		l.Groups = append(l.Groups, g)
	}
	_ = l.Validate() // fills defaults; catalog data is always within limits
	return l
}

// liveLayout is the generic layout over the collector's own ports.
func liveLayout(phys []model.Interface) *Layout {
	l := &Layout{Model: "generic"}
	for _, run := range runs(phys, func(x model.Interface) model.InterfaceKind { return x.Kind }) {
		g := Group{Type: mediaName(run[0].Kind), Count: len(run)}
		g.Rows, g.Order = genericBlock(len(run))
		l.Groups = append(l.Groups, g)
	}
	if len(l.Groups) == 0 {
		return nil
	}
	_ = l.Validate()
	return l
}

// place turns a layout into positioned slots. catalogPorts (same order as the
// layout's ports) add expected names, labels and PoE.
func place(l *Layout, catalogPorts []catalog.Port, osName string) []Block {
	out := make([]Block, 0, len(l.Groups))
	slot := 0
	for _, g := range l.Groups {
		rows := max(g.Rows, 1)
		cols := (g.Count + rows - 1) / rows
		b := Block{Type: g.Type, Label: g.Label, Rows: rows, Cols: cols, Ports: make([]Slot, 0, g.Count)}
		if g.Cluster > 0 {
			b.ClusterCols = g.Cluster
			if g.Order == "odd-top" {
				b.ClusterCols = max(1, g.Cluster/rows)
			}
			if b.ClusterCols >= cols {
				b.ClusterCols = 0
			}
		}
		start := g.Start
		if start == 0 {
			start = slot + 1
		}
		for i := 0; i < g.Count; i++ {
			slot++
			s := Slot{Slot: slot, Number: start + i, Kind: g.Type}
			if g.Order == "odd-top" {
				s.Row, s.Col = i%rows, i/rows
			} else {
				s.Row, s.Col = i/cols, i%cols
			}
			s.Label = itoa(s.Number)
			if g.Label != "" && g.Count == 1 {
				s.Label = g.Label
			}
			s.Name = expand(g.pattern(osName), s.Number)
			if slot-1 < len(catalogPorts) {
				cp := catalogPorts[slot-1]
				if s.Name == "" {
					s.Name = cp.Name
				}
				s.PoE = cp.PoEMode == "pse"
			}
			b.Ports = append(b.Ports, s)
		}
		out = append(out, b)
	}
	return out
}

func itoa(n int) string {
	if n < 0 {
		return "?"
	}
	var b [20]byte
	i := len(b)
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			return string(b[i:])
		}
	}
}

// assign maps live ports to slots: by name (the layout's expected name, or an
// interface alias), then by the collector's port index (= faceplate position).
// Each live port is used once; the ones left over are returned (the extra row).
func assign(blocks []Block, phys []model.Interface) []string {
	used := make([]bool, len(phys))
	byName := map[string]int{}
	for i, x := range phys {
		for _, n := range append([]string{x.Name}, x.Aliases...) {
			k := strings.ToLower(n)
			if _, dup := byName[k]; !dup {
				byName[k] = i
			}
		}
	}
	slots := []*Slot{}
	for bi := range blocks {
		for pi := range blocks[bi].Ports {
			slots = append(slots, &blocks[bi].Ports[pi])
		}
	}
	for _, s := range slots {
		if s.Name == "" {
			continue
		}
		if i, ok := byName[strings.ToLower(s.Name)]; ok && !used[i] {
			s.Interface, s.MatchedBy, used[i] = phys[i].Name, "name", true
		}
	}
	for _, s := range slots {
		if s.Interface != "" {
			continue
		}
		for i, x := range phys {
			if !used[i] && x.PortIndex == s.Slot {
				s.Interface, s.MatchedBy, used[i] = x.Name, "port_index", true
				break
			}
		}
	}
	extra := []string{}
	for i, x := range phys {
		if !used[i] {
			extra = append(extra, x.Name)
		}
	}
	return extra
}

// assignInOrder fills a generic live layout: slot i is the i-th live port.
func assignInOrder(blocks []Block, phys []model.Interface) {
	i := 0
	for bi := range blocks {
		for pi := range blocks[bi].Ports {
			if i < len(phys) {
				s := &blocks[bi].Ports[pi]
				s.Interface, s.MatchedBy, s.Name = phys[i].Name, "order", phys[i].Name
				s.Label = phys[i].Name
				i++
			}
		}
	}
}
