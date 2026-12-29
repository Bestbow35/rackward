package homeyaml

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

const header = `Home as YAML. Apply reads the whole document first; nothing changes until it reads cleanly.
- A section left out (page, groups or info) stays as it is. Inside an entry, a setting left out takes its default.
- groups: in their order on the page. width: auto, 1/4, 1/3, 1/2, 2/3, 3/4 or full (of its row);
  layout: row (cards side by side) or column (stacked). The groups: inside a group sit in it (one level).
- cards: key says which card it is: leave it as it is. Move a card by moving its lines to another group.
  A card Rackward found stays even when left out (hide it with hidden: true). A link (url:) or a card of its own
  (widgets and no url: weather, clock, notes) left out is removed, with its widgets.
  A card with no key is a new link; with widgets and no url it is a card of its own. span: 1-4 columns. icon: a bundled icon's name.
  show: {address, device, guest, description: true or false} is the card's own choice; a line left out follows
  the page's show_address, show_device, show_guest and show_description.
- bookmarks and info items left out are removed; a new one has no id.
- widgets: keys are never shown here. Give keys: {name: value} only to replace them.`

var pageHelp = `target: _blank or _self · status: dot, text or off · card_blur: "", sm, md, lg or xl
header_style: underlined, boxed or clean · card_size: "", sm or lg · bg_scope: "" (everywhere) or home
background: a built-in wallpaper (` + strings.Join(home.Wallpapers, ", ") + `) or "" for the uploaded image, if any
equal_heights: every row in a group as tall as its tallest card (cards in one row line up anyway)`

// place is a group as Home draws it: its look, cards, bookmarks and the
// groups inside it.
type place struct {
	name  string
	look  store.HomeGroup
	cards []*homeimport.Tile
	bms   []store.HomeBookmark
	kids  []*place
}

// category is the group a card is drawn in.
func category(t *homeimport.Tile) string { return cmp.Or(t.Category, "Other") }

// arrange is Home's groups in their order, each section with its groups, as
// the page draws them (by category).
func arrange(ex homeimport.Existing) []*place {
	looks := map[string]store.HomeGroup{}
	for _, g := range ex.Groups {
		looks[g.Name] = g
	}
	byName := map[string]*place{}
	var all []*place
	get := func(name string) *place {
		if p := byName[name]; p != nil {
			return p
		}
		p := &place{name: name, look: looks[name]}
		p.look.Name = name
		byName[name] = p
		all = append(all, p)
		return p
	}
	for i := range ex.Tiles {
		t := &ex.Tiles[i]
		p := get(category(t))
		p.cards = append(p.cards, t)
	}
	for _, b := range ex.Bookmarks {
		p := get(b.Group)
		p.bms = append(p.bms, b)
	}
	for _, g := range ex.Groups {
		get(g.Name)
	}
	parent := func(p *place) string {
		up := p.look.Parent
		if up == "" || up == p.name || looks[up].Parent != "" {
			return ""
		}
		return up
	}
	for _, p := range slices.Clone(all) {
		if up := parent(p); up != "" {
			get(up)
		}
	}
	rank := func(p *place) (int, int) {
		pos := p.look.Position
		if pos <= 0 {
			pos = 1 << 30
		}
		cat := slices.Index(home.Categories, p.name)
		if cat < 0 {
			cat = len(home.Categories)
		}
		return pos, cat
	}
	sort.SliceStable(all, func(i, j int) bool {
		pi, ci := rank(all[i])
		pj, cj := rank(all[j])
		if pi != pj {
			return pi < pj
		}
		if ci != cj {
			return ci < cj
		}
		return all[i].name < all[j].name
	})
	var top []*place
	for _, p := range all {
		if up := parent(p); up != "" {
			byName[up].kids = append(byName[up].kids, p)
		} else {
			top = append(top, p)
		}
	}
	return top
}

// widgetsOf is a card's widgets, in their order.
func widgetsOf(ex homeimport.Existing, t *homeimport.Tile) []widgets.Config {
	var out []widgets.Config
	for _, w := range ex.Widgets {
		if w.Tile == t.Key || slices.Contains(t.Members, w.Tile) {
			out = append(out, w)
		}
	}
	slices.SortStableFunc(out, func(a, b widgets.Config) int { return a.Position - b.Position })
	return out
}

// asMaps turns a list of JSON objects into YAML mappings.
func asMaps(v any) []map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out []map[string]any
	if json.Unmarshal(b, &out) != nil || len(out) == 0 {
		return nil
	}
	return out
}

// widgetDoc is a widget as written: never a key's value.
func widgetDoc(c widgets.Config) Widget {
	w := Widget{ID: c.ID, Kind: c.Slug, URL: c.URL, Insecure: c.Insecure, Interval: c.Interval, ListLen: c.ListLen,
		Fields: asMaps(c.Fields), Custom: asMaps(c.Custom)}
	if len(c.Settings) > 0 {
		w.Settings = c.Settings
	}
	if c.Borrow != nil {
		w.Borrow = c.Borrow.From + "/" + c.Borrow.Name
	}
	var set []string
	for k, ok := range c.SecretsSet {
		if ok {
			set = append(set, k)
		}
	}
	if len(set) > 0 {
		slices.Sort(set)
		w.note = "keys kept: " + strings.Join(set, ", ")
	}
	return w
}

// cardDoc is a card as written.
func cardDoc(ex homeimport.Existing, t *homeimport.Tile) Card {
	c := Card{Key: t.Key, Name: t.Name, Hidden: t.Hidden, Pinned: t.Pinned}
	if st := t.Stored; st != nil {
		c.Description, c.Icon, c.Color, c.ColorStyle, c.Show = st.Description, st.Icon, st.Color, st.ColorStyle, showOf(st.Show)
		if st.Span > 1 {
			c.Span = st.Span
		}
	}
	if t.Kind == "link" {
		c.URL = t.URL
	} else {
		if st := t.Stored; st != nil && st.URL != "" && st.URL != cmp.Or(t.Found, t.URL) {
			c.URL = st.URL // a click target the wall set in front of the discovered address
		}
		c.note = strings.TrimSpace(cmp.Or(t.AppName, t.App) + " " + t.URL)
		if t.DeviceName != "" {
			c.note += " on " + t.DeviceName
		}
	}
	if ws := widgetsOf(ex, t); len(ws) > 0 {
		list := make([]Widget, 0, len(ws))
		for _, w := range ws {
			list = append(list, widgetDoc(w))
		}
		c.Widgets = &list
	}
	return c
}

// groupDoc is a group as written, with the groups inside it.
func groupDoc(ex homeimport.Existing, p *place) Group {
	g := Group{Name: p.name, Columns: p.look.Columns, Icon: p.look.Icon, Tab: p.look.Tab, HideHeader: p.look.HideHeader,
		Folded: p.look.Collapsed}
	if p.look.Width > 0 {
		g.Width = widthName(p.look.Width)
	}
	if p.look.Style == "column" {
		g.Layout = "column"
	}
	for _, t := range p.cards {
		g.Cards = append(g.Cards, cardDoc(ex, t))
	}
	for _, b := range p.bms {
		g.Bookmarks = append(g.Bookmarks, Bookmark{ID: b.ID, Name: b.Name, Abbr: b.Abbr, Icon: b.Icon, URL: b.URL,
			Description: b.Description})
	}
	for _, k := range p.kids {
		g.Groups = append(g.Groups, groupDoc(ex, k))
	}
	return g
}

// Current is what Home holds now as a document.
func Current(ex homeimport.Existing) *Doc {
	d := &Doc{Layout: ex.Layout, Page: &Page{Look: ex.Look}}
	groups := []Group{}
	for _, p := range arrange(ex) {
		groups = append(groups, groupDoc(ex, p))
	}
	d.Groups = &groups
	info := []Info{}
	for _, it := range ex.Info {
		i := Info{ID: it.ID, Kind: it.Kind}
		if len(it.Settings) > 0 {
			i.Settings = it.Settings
		}
		if it.Kind == "widget" {
			for _, w := range ex.Widgets {
				if w.ID == it.WidgetID {
					wd := widgetDoc(w)
					wd.ID = 0 // the item's id says which
					i.Widget = &wd
				}
			}
		}
		info = append(info, i)
	}
	d.Info = &info
	return d
}

// Write is what Home holds now as YAML, with the comments that explain it.
// Each section is encoded on its own (encoding through a yaml.Node would
// drop the comments the cards and widgets put on their own lines).
func Write(ex homeimport.Existing) ([]byte, error) {
	d := Current(ex)
	var buf bytes.Buffer
	comment := func(text string) {
		for _, l := range strings.Split(text, "\n") {
			buf.WriteString(strings.TrimRight("# "+l, " ") + "\n")
		}
	}
	part := func(v any) error {
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(v); err != nil {
			return err
		}
		return enc.Close()
	}
	comment(header)
	buf.WriteString("\n")
	if ex.Layout != "" {
		comment("The layout this document is for (decision 0109). Its page settings, groups and each card's group, order,\n" +
			"span, hidden and pinned are this layout's own; a card's name, icon, colour, description, url, show and widgets,\n" +
			"bookmarks and info are the same on every layout. A link left out is hidden in this layout only.")
		if err := part(struct {
			Layout string `yaml:"layout"`
		}{ex.Layout}); err != nil {
			return nil, err
		}
		buf.WriteString("\n")
	}
	comment(pageHelp)
	if err := part(struct {
		Page *Page `yaml:"page"`
	}{d.Page}); err != nil {
		return nil, err
	}
	buf.WriteString("\n")
	comment("The groups, in their order on the page.")
	if err := part(struct {
		Groups *[]Group `yaml:"groups"`
	}{d.Groups}); err != nil {
		return nil, err
	}
	buf.WriteString("\n")
	comment("The info strip along the top: greeting, datetime, logo, search, or a widget.")
	if err := part(struct {
		Info *[]Info `yaml:"info"`
	}{d.Info}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
