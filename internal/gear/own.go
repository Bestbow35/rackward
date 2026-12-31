package gear

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/model"
)

// ParseOwn reads and checks a device the user described (JSON).
func (l *Library) ParseOwn(id string, data []byte) (*Gear, error) {
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	var g Gear
	if err := d.Decode(&g); err != nil {
		return nil, err
	}
	g.ID, g.Seen, g.Source, g.Rank = id, "", "", 0
	g.Panel = nil // a drawing of the model it was copied from
	for _, f := range []*Face{g.Front, g.Rear, g.Side} {
		if f != nil {
			f.Checked = true // the user is looking at it
		}
	}
	return &g, l.Check(&g)
}

// FitParts says which part can't go in its slot.
func (l *Library) FitParts(id string, parts map[string]string) error {
	g := l.Get(id)
	if g == nil {
		return fmt.Errorf("no model %q", id)
	}
	for slot, part := range parts {
		if slot == "bays" { // which of the drive layouts it has
			if !slices.ContainsFunc(g.Bays, func(b BaySet) bool { return b.ID == part }) {
				return fmt.Errorf("%s doesn't come with the bays %q", g.Model, part)
			}
			continue
		}
		i := slices.IndexFunc(g.Slots, func(s Slot) bool { return s.ID == slot })
		if i < 0 {
			return fmt.Errorf("%s has no slot %q", g.Model, slot)
		}
		if p := l.Parts[part]; part != "" && (p == nil || p.Fits != g.Slots[i].Type) {
			return fmt.Errorf("%q doesn't fit %s", part, g.Slots[i].Name)
		}
	}
	return nil
}

var speedOf = []struct{ prefix, speed string }{ // longest first
	{"100gbase", "100G"}, {"40gbase", "40G"}, {"25gbase", "25G"}, {"10gbase", "10G"}, {"2.5gbase", "2.5G"}, {"5gbase", "5G"},
	{"1000base", "1G"}, {"100base", "100M"},
}

// FromCatalog makes gear of a NetBox device type: how many ports of which kind
// is known, their places are not.
func FromCatalog(t *catalog.DeviceType) (*Gear, error) {
	if t == nil {
		return nil, errors.New("no such device type")
	}
	g := &Gear{ID: "nb/" + t.Slug, Brand: t.Manufacturer, Model: t.Model, Category: "network", Kind: "other", NetBox: t.Slug, U: t.UHeight, Mount: "rack19", Front: &Face{}}
	if t.UHeight == 0 {
		g.Mount = "desk"
	}
	if t.PartNumber != "" && t.PartNumber != t.Model {
		g.Match = []string{t.PartNumber}
	}
	for _, p := range t.Interfaces {
		x := Group{Count: 1, Type: map[model.InterfaceKind]string{model.IfRJ45: "rj45", model.IfSFP: "sfp", model.IfSFPPlus: "sfp+", model.IfSFP28: "sfp28", model.IfQSFP: "qsfp+"}[p.Media()]}
		if x.Type == "" {
			continue
		}
		for _, s := range speedOf {
			if strings.HasPrefix(p.Type, s.prefix) {
				x.Speed = s.speed
				break
			}
		}
		if p.MgmtOnly {
			x.Role = "mgmt"
		}
		if p.PoEMode == "pse" {
			x.PoE = "poe"
		}
		if n := len(g.Front.Groups); n > 0 {
			if last := &g.Front.Groups[n-1]; last.Type == x.Type && last.Speed == x.Speed && last.Role == x.Role && last.PoE == x.PoE {
				last.Count++
				continue
			}
		}
		g.Front.Groups = append(g.Front.Groups, x)
	}
	for i := range g.Front.Groups {
		if x := &g.Front.Groups[i]; x.Count > 12 {
			x.Rows = 2
		}
	}
	if len(t.Interfaces) >= 5 {
		g.Kind = "switch"
	}
	return g, nil
}
