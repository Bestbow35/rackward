package faceplate

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/model"
)

// Panels are front panels read from product photos (faceplates/_panels.yaml,
// decision 0083), by catalog slug. A panel is a short code, its blocks left to
// right:
//
//	[cspxq][count][@first][:rows[order][cluster]]   copper, SFP, SFP+, SFP28, QSFP ports
//	m   the management ports here (else they go at the right end)
//	K   a console socket
//	/   the next block starts a new line
//	g8  leave 8 port widths empty before the next block (1 to 24)
//
// A block takes the model's next ports of its kind, in the catalog's order: all
// that are left without a count, one or count from the first-th with @first.
// order is o (odd on top, the default with 2+ rows), e (even on top) or s.
type Panels map[string]string

var panelBlock = regexp.MustCompile(`^([cspxq])(\d*)(?:@(\d+))?(?::([1-8])([ose]?)(\d*))?$`)

// panelGap is a token that leaves empty port widths before the next block.
var panelGap = regexp.MustCompile(`^g([1-9]|1\d|2[0-4])$`)

var panelKinds = map[string]string{"c": "rj45", "s": "sfp", "p": "sfp+", "x": "sfp28", "q": "qsfp"}

// ParsePanels parses _panels.yaml. Every block must read, and a model may be
// listed once.
func ParsePanels(b []byte) (Panels, error) {
	var f struct {
		Panels []struct {
			Panel  string   `yaml:"panel"`
			Models []string `yaml:"models"`
		} `yaml:"panels"`
	}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	out := Panels{}
	for i, p := range f.Panels {
		at := fmt.Sprintf("panels[%d]", i)
		if len(strings.Fields(p.Panel)) == 0 || len(p.Models) == 0 {
			return nil, fmt.Errorf("%s: panel and models are required", at)
		}
		for _, w := range strings.Fields(p.Panel) {
			if w != "m" && w != "K" && w != "/" && !panelBlock.MatchString(w) && !panelGap.MatchString(w) {
				return nil, fmt.Errorf("%s: %q is not a block", at, w)
			}
		}
		for _, m := range p.Models {
			if _, dup := out[m]; dup {
				return nil, fmt.Errorf("%s: %s is listed twice", at, m)
			}
			out[m] = p.Panel
		}
	}
	return out, nil
}

// drawn is one group of a catalog layout with the ports it draws, as their
// places in the device's own order (switch ports, then management).
type drawn struct {
	g  Group
	at []int
}

// splitMgmt separates a type's management-only copper ports from its switch
// ports. A type with nothing else keeps them as switch ports.
func splitMgmt(t *catalog.DeviceType) (mgmt, rest []catalog.Port) {
	for _, p := range t.Interfaces {
		if p.MgmtOnly && p.Media() == model.IfRJ45 {
			mgmt = append(mgmt, p)
		} else {
			rest = append(rest, p)
		}
	}
	if len(rest) == 0 {
		return nil, t.Interfaces
	}
	return mgmt, rest
}

// mgmtBlock draws the management ports as a group of their own, numbered from 1
// so they never shift the switch ports' numbers.
func mgmtBlock(first, n int) drawn {
	return drawn{Group{Type: "rj45", Count: n, Rows: min(n, 2), Start: 1, Label: "Mgmt"}, span(first, n)}
}

func span(first, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = first + i
	}
	return out
}

// assemble builds a layout from drawn groups and returns the ports in drawing
// order. A switch group is numbered by its ports' place on the device, wherever
// it is drawn; dev is the switch ports followed by the management ones.
func assemble(t *catalog.DeviceType, dev []catalog.Port, blocks []drawn) (*Layout, []catalog.Port) {
	l := &Layout{Model: t.Name(), HeightU: t.UHeight}
	ports := []catalog.Port{}
	n := 0
	for _, b := range blocks {
		g := b.g
		if g.Type != Console {
			if g.Start == 0 {
				g.Start = b.at[0] + 1
			}
			if g.Start == n+1 {
				g.Start = 0 // the default: keeps exported layouts short
			}
			n += len(b.at)
			for _, i := range b.at {
				ports = append(ports, dev[i])
				l.device = append(l.device, i+1)
			}
		}
		l.Groups = append(l.Groups, g)
	}
	_ = l.Validate() // fills defaults; catalog data is always within limits
	return l, ports
}

// numbered splits a port name into what comes before its number and the number:
// "ethernet1/13" → "ethernet1/", 13. A note in brackets after it ("Port 1
// (PoE)") is ignored. ok is false when there is no number.
func numbered(name string) (stem string, n int, ok bool) {
	if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
		name = name[:i]
	}
	stem = strings.TrimRight(name, "0123456789")
	n, err := strconv.Atoi(name[len(stem):])
	return stem, n, err == nil
}

// printed is the number a group's first port is named by, when the group's
// names count up from it (sfp-sfpplus1 … sfp-sfpplus12 → 1,
// ethernet1/13 … ethernet1/20 → 13), in all of the group or in four or more
// ports before the odd ones: switches print those numbers, which the ports'
// places in the catalog's list don't always give. 0 = number by place.
func printed(ports []catalog.Port, at []int) int {
	_, first, ok := numbered(ports[at[0]].Name)
	if !ok || first == 0 {
		return 0
	}
	run := 1
	for run < len(at) {
		if _, n, ok := numbered(ports[at[run]].Name); !ok || n != first+run {
			break
		}
		run++
	}
	if run < len(at) && run < 4 {
		return 0
	}
	return first
}

// named is the label of a one-port block whose port is called by a word rather
// than a number ("ha", "dmz", "wan"): the front prints that word.
func named(ports []catalog.Port, at []int) string {
	name := ports[at[0]].Name
	if _, _, ok := numbered(name); ok || len(at) != 1 || len(name) > 5 {
		return ""
	}
	return strings.ToUpper(name)
}

// panelLayout lays out a device type's ports as its panel says. Ports the panel
// doesn't mention follow it in the generic layout, so nothing is hidden. The
// error names blocks that found no ports; the layout is usable all the same.
func panelLayout(t *catalog.DeviceType, panel string) (*Layout, []catalog.Port, error) {
	mgmt, rest := splitMgmt(t)
	used := make([]bool, len(rest))
	byKind := map[string][]int{}
	for i, p := range rest {
		k := mediaName(p.Media())
		byKind[k] = append(byKind[k], i)
	}
	var blocks []drawn
	var errs []error
	mgmtDrawn, newLine, gap := false, false, 0
	add := func(b drawn) {
		b.g.Break, newLine = newLine, false
		b.g.Gap, gap = gap, 0
		blocks = append(blocks, b)
	}
	for _, w := range strings.Fields(panel) {
		switch w {
		case "/":
			newLine = true
			continue
		case "K":
			add(drawn{g: Group{Type: Console, Count: 1, Label: "Con"}})
			continue
		case "m":
			if len(mgmt) > 0 && !mgmtDrawn {
				add(mgmtBlock(len(rest), len(mgmt)))
				mgmtDrawn = true
			}
			continue
		}
		if g := panelGap.FindStringSubmatch(w); g != nil {
			gap, _ = strconv.Atoi(g[1])
			continue
		}
		x := panelBlock.FindStringSubmatch(w)
		if x == nil {
			errs = append(errs, fmt.Errorf("%q is not a block", w))
			continue
		}
		count, _ := strconv.Atoi(x[2])
		cand := byKind[panelKinds[x[1]]]
		if first, _ := strconv.Atoi(x[3]); first > 0 {
			cand = cand[min(first-1, len(cand)):]
			count = max(count, 1)
		}
		var at []int
		for _, i := range cand {
			if !used[i] && (count == 0 || len(at) < count) {
				at, used[i] = append(at, i), true
			}
		}
		if len(at) == 0 {
			errs = append(errs, fmt.Errorf("%q: no %s port left", w, panelKinds[x[1]]))
			continue
		}
		g := Group{Type: panelKinds[x[1]], Count: len(at), Order: map[string]string{"o": "odd-top", "e": "even-top", "s": "sequential"}[x[5]]}
		g.Rows, _ = strconv.Atoi(x[4])
		g.Cluster, _ = strconv.Atoi(x[6])
		g.Start = printed(rest, at)
		g.Label = named(rest, at)
		add(drawn{g, at})
	}
	var left []int
	for i := range rest {
		if !used[i] {
			left = append(left, i)
		}
	}
	for _, run := range runs(left, func(i int) model.InterfaceKind { return rest[i].Media() }) {
		g := Group{Type: mediaName(rest[run[0]].Media()), Count: len(run)}
		g.Rows, g.Order, g.Cluster = genericBlock(len(run), g.Type == "rj45")
		g.Start = printed(rest, run)
		add(drawn{g, run})
	}
	if len(mgmt) > 0 && !mgmtDrawn {
		add(mgmtBlock(len(rest), len(mgmt)))
	}
	l, ports := assemble(t, slices.Concat(rest, mgmt), blocks)
	return l, ports, errors.Join(errs...)
}
