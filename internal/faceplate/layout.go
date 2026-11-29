// Package faceplate answers "what does this device's front panel look like?"
// (plan §9, decision 0003). It matches a device's model to the embedded port
// catalog, picks a layout (user override > data-dir hint > embedded hint >
// catalog + vendor rule > generic) and places the device's live ports on it.
// The collector stays the truth for which ports exist; nothing live is hidden.
package faceplate

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/model"
)

// Layout is a hint file (faceplates/<vendor>/<model>.yaml) or a user override.
type Layout struct {
	Model   string  `yaml:"model" json:"model"`
	HeightU float64 `yaml:"height_u" json:"height_u"`
	Groups  []Group `yaml:"groups" json:"groups"`

	vendor string // hint files: the directory name
	file   string
}

// Group is a block of ports of one type.
type Group struct {
	Type    string `yaml:"type" json:"type"` // rj45 | sfp | sfp+ | sfp28 | qsfp | qsfp+ | qsfp28
	Count   int    `yaml:"count" json:"count"`
	Rows    int    `yaml:"rows,omitempty" json:"rows,omitempty"`   // default 1
	Order   string `yaml:"order,omitempty" json:"order,omitempty"` // sequential | odd-top (default: 1 row sequential, else odd-top)
	Start   int    `yaml:"start,omitempty" json:"start,omitempty"` // number of the first port (labels, {n}); default = its position
	Cluster int    `yaml:"cluster,omitempty" json:"cluster,omitempty"`
	Label   string `yaml:"label,omitempty" json:"label,omitempty"`
	// NamePattern is how the device names these ports, e.g. "ether{n}".
	NamePattern string `yaml:"name_pattern,omitempty" json:"name_pattern,omitempty"`
	// NamePatterns are per-OS overrides from name_pattern_<os> keys
	// (e.g. name_pattern_swos), keyed by lower-case OS.
	NamePatterns map[string]string `yaml:"-" json:"name_patterns,omitempty"`
}

// UnmarshalYAML reads the fixed fields plus every name_pattern_<os> key.
func (g *Group) UnmarshalYAML(n *yaml.Node) error {
	type plain Group
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	*g = Group(p)
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if osName, ok := strings.CutPrefix(k, "name_pattern_"); ok && osName != "" {
				if g.NamePatterns == nil {
					g.NamePatterns = map[string]string{}
				}
				g.NamePatterns[strings.ToLower(osName)] = n.Content[i+1].Value
			}
		}
	}
	return nil
}

var groupTypes = map[string]model.InterfaceKind{
	"rj45": model.IfRJ45, "sfp": model.IfSFP, "sfp+": model.IfSFPPlus, "sfp28": model.IfSFP28,
	"qsfp": model.IfQSFP, "qsfp+": model.IfQSFP, "qsfp28": model.IfQSFP,
}

// Max ports a layout may describe (a 1U chassis tops out near 64; leave room).
const maxPorts = 512

// Validate checks a layout and fills defaults. Errors name the field.
func (l *Layout) Validate() error {
	if len(l.Groups) == 0 {
		return errors.New("groups: at least one group is required")
	}
	if l.HeightU < 0 || l.HeightU > 50 {
		return errors.New("height_u: must be 0–50")
	}
	total := 0
	for i := range l.Groups {
		g := &l.Groups[i]
		at := fmt.Sprintf("groups[%d]", i)
		if _, ok := groupTypes[g.Type]; !ok {
			return fmt.Errorf("%s.type: %q is not one of rj45, sfp, sfp+, sfp28, qsfp, qsfp+, qsfp28", at, g.Type)
		}
		if g.Count < 1 {
			return fmt.Errorf("%s.count: must be ≥ 1", at)
		}
		if g.Rows == 0 {
			g.Rows = 1
		}
		if g.Rows < 1 || g.Rows > 8 {
			return fmt.Errorf("%s.rows: must be 1–8", at)
		}
		switch g.Order {
		case "":
			g.Order = "sequential"
			if g.Rows > 1 {
				g.Order = "odd-top"
			}
		case "sequential", "odd-top":
		default:
			return fmt.Errorf("%s.order: %q is not sequential or odd-top", at, g.Order)
		}
		if g.Start < 0 || g.Cluster < 0 {
			return fmt.Errorf("%s: start and cluster must not be negative", at)
		}
		if len(g.Label) > 40 || len(g.NamePattern) > 80 {
			return fmt.Errorf("%s: label or name_pattern too long", at)
		}
		total += g.Count
	}
	if total > maxPorts {
		return fmt.Errorf("groups: %d ports is more than %d", total, maxPorts)
	}
	return nil
}

// PortCount is the number of ports a layout describes.
func (l *Layout) PortCount() int {
	n := 0
	for _, g := range l.Groups {
		n += g.Count
	}
	return n
}

// ParseLayout parses and validates one hint file.
func ParseLayout(b []byte) (*Layout, error) {
	var l Layout
	if err := yaml.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	if strings.TrimSpace(l.Model) == "" {
		return nil, errors.New("model: required")
	}
	if err := l.Validate(); err != nil {
		return nil, err
	}
	return &l, nil
}

// expand fills {n} in a name pattern.
func expand(p string, n int) string {
	if p == "" {
		return ""
	}
	return strings.ReplaceAll(p, "{n}", strconv.Itoa(n))
}

// pattern is the name pattern for an OS.
func (g *Group) pattern(osName string) string {
	if p, ok := g.NamePatterns[strings.ToLower(strings.ReplaceAll(osName, " ", ""))]; ok {
		return p
	}
	return g.NamePattern
}

// --- hint sets ---

// Hints is a set of hint files, indexed by normalized model.
type Hints struct {
	byModel map[string][]*Layout
	Errors  []string // files that didn't parse (logged; never fatal)
}

// LoadHints reads <vendor>/<model>.yaml files from fsys. Bad files are
// reported in Errors and skipped, so one typo can't take every faceplate down.
func LoadHints(fsys fs.FS) *Hints {
	h := &Hints{byModel: map[string][]*Layout{}}
	if fsys == nil {
		return h
	}
	files, _ := fs.Glob(fsys, "*/*.yaml")
	slices.Sort(files)
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			h.Errors = append(h.Errors, fmt.Sprintf("%s: %v", f, err))
			continue
		}
		l, err := ParseLayout(b)
		if err != nil {
			h.Errors = append(h.Errors, fmt.Sprintf("%s: %v", f, err))
			continue
		}
		l.vendor, l.file = path.Dir(f), f
		k := catalog.Norm(l.Model)
		h.byModel[k] = append(h.byModel[k], l)
	}
	return h
}

// Find returns the hint for any of the model strings, preferring the vendor's
// directory when the vendor is known.
func (h *Hints) Find(vendor string, models ...string) *Layout {
	v := catalog.Norm(vendor)
	for _, m := range models {
		ls := h.byModel[catalog.Norm(m)]
		if len(ls) == 0 {
			continue
		}
		for _, l := range ls {
			if v != "" && (strings.HasPrefix(catalog.Norm(l.vendor), v) || strings.HasPrefix(v, catalog.Norm(l.vendor))) {
				return l
			}
		}
		if v == "" || len(ls) == 1 {
			return ls[0]
		}
	}
	return nil
}

// Len is the number of hint files loaded.
func (h *Hints) Len() int {
	n := 0
	for _, ls := range h.byModel {
		n += len(ls)
	}
	return n
}

// --- vendor rules (_rules.yaml) ---

// BlockLayout is how a rule lays out one block of same-type ports.
type BlockLayout struct {
	Rows    int    `yaml:"rows"`
	Order   string `yaml:"order"`
	Cluster int    `yaml:"cluster"`
}

// Rule is one vendor layout heuristic.
type Rule struct {
	Vendor       string       `yaml:"vendor"`
	ModelPattern string       `yaml:"model_pattern"`
	Copper       *BlockLayout `yaml:"copper"`
	Cages        *BlockLayout `yaml:"cages"`
	VerifiedOn   []string     `yaml:"verified_on"`

	re *regexp.Regexp
}

// Rules is the parsed _rules.yaml.
type Rules struct {
	Rules []*Rule `yaml:"rules"`
}

// ParseRules parses _rules.yaml. Every rule needs a vendor, a valid pattern
// and ≥ 2 verified models (decision 0003).
func ParseRules(b []byte) (*Rules, error) {
	var r Rules
	if err := yaml.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	for i, x := range r.Rules {
		at := fmt.Sprintf("rules[%d]", i)
		if x.Vendor == "" || x.ModelPattern == "" {
			return nil, fmt.Errorf("%s: vendor and model_pattern are required", at)
		}
		re, err := regexp.Compile("(?i)" + x.ModelPattern)
		if err != nil {
			return nil, fmt.Errorf("%s.model_pattern: %w", at, err)
		}
		x.re = re
		if len(x.VerifiedOn) < 2 {
			return nil, fmt.Errorf("%s.verified_on: a rule must be verified on at least 2 models", at)
		}
		for _, b := range []*BlockLayout{x.Copper, x.Cages} {
			if b != nil && (b.Rows < 0 || b.Rows > 8 || (b.Order != "" && b.Order != "sequential" && b.Order != "odd-top")) {
				return nil, fmt.Errorf("%s: rows must be 0–8 and order sequential or odd-top", at)
			}
		}
	}
	return &r, nil
}

// Find returns the first rule for a catalog device type.
func (r *Rules) Find(t *catalog.DeviceType) *Rule {
	if r == nil || t == nil {
		return nil
	}
	v := catalog.Norm(t.Manufacturer)
	for _, x := range r.Rules {
		rv := catalog.Norm(x.Vendor)
		if !strings.HasPrefix(v, rv) && !strings.HasPrefix(rv, v) {
			continue
		}
		if (t.PartNumber != "" && x.re.MatchString(t.PartNumber)) || x.re.MatchString(t.Model) {
			return x
		}
	}
	return nil
}

// --- aliases.yaml ---

// Aliases maps vendor → collector model string → catalog part number.
type Aliases map[string]map[string]string

// ParseAliases parses aliases.yaml.
func ParseAliases(b []byte) (Aliases, error) {
	var a Aliases
	if err := yaml.Unmarshal(b, &a); err != nil {
		return nil, err
	}
	return a, nil
}

// Find returns the alias target for a model string of a vendor.
func (a Aliases) Find(vendor, s string) string {
	v, n := catalog.Norm(vendor), catalog.Norm(s)
	if n == "" {
		return ""
	}
	for av, m := range a {
		if nv := catalog.Norm(av); v != "" && !strings.HasPrefix(v, nv) && !strings.HasPrefix(nv, v) {
			continue
		}
		for k, target := range m {
			if catalog.Norm(k) == n {
				return target
			}
		}
	}
	return ""
}
