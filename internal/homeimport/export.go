package homeimport

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// ExportCard is a card as Home shows it.
type ExportCard struct {
	Key         string
	Name        string
	Group       string
	URL         string
	Description string
	Icon        string // a bundled icon's name ("" = none)
	Members     []string
}

// ExportInput is Home as shown: visible cards in order, groups in order.
type ExportInput struct {
	Cards     []ExportCard
	Groups    []store.HomeGroup // stored layouts
	Order     []string          // every group shown, cards' and bookmarks', in order
	Widgets   []widgets.Config  // no secret values (SecretsSet only)
	Bookmarks []store.HomeBookmark
	Info      []store.HomeInfo
	Look      home.Look
}

// Export writes Home as Homepage's four files. No secret is written: each key
// becomes a {{HOMEPAGE_VAR_…}} placeholder, and a widget that borrows a
// source's key says so in a comment.
func Export(in ExportInput) (map[string][]byte, error) {
	e := exporter{vars: map[string]bool{}}
	out := map[string][]byte{}
	for name, n := range map[string]*yaml.Node{
		"services.yaml":  e.services(in),
		"bookmarks.yaml": e.bookmarks(in),
		"widgets.yaml":   e.infoStrip(in),
		"settings.yaml":  e.settings(in),
	} {
		var b bytes.Buffer
		b.WriteString("# Exported from Rackward's Home in Homepage's format. Keys are placeholders: give each\n" +
			"# {{HOMEPAGE_VAR_…}} its value in Homepage's environment.\n")
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(n); err != nil {
			return nil, err
		}
		_ = enc.Close()
		out[name] = b.Bytes()
	}
	return out, nil
}

type exporter struct{ vars map[string]bool }

func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode} }
func seq() *yaml.Node     { return &yaml.Node{Kind: yaml.SequenceNode} }
func scalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Value: v, Tag: "!!str"}
}
func boolNode(b bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Value: strconv.FormatBool(b), Tag: "!!bool"}
}
func intNode(i int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Value: strconv.Itoa(i), Tag: "!!int"}
}
func put(m *yaml.Node, k string, v *yaml.Node) {
	m.Content = append(m.Content, scalar(k), v)
}
func one(k string, v *yaml.Node) *yaml.Node {
	m := mapping()
	put(m, k, v)
	return m
}

var nonWord = regexp.MustCompile(`[^A-Z0-9]+`)

// placeholder names a secret's variable, unique in the export.
func (e *exporter) placeholder(parts ...string) *yaml.Node {
	name := "HOMEPAGE_VAR_" + strings.Trim(nonWord.ReplaceAllString(strings.ToUpper(strings.Join(parts, "_")), "_"), "_")
	base, n := name, 2
	for e.vars[name] {
		name = base + "_" + strconv.Itoa(n)
		n++
	}
	e.vars[name] = true
	return scalar("{{" + name + "}}")
}

// reverse aliases: the widget input → Homepage's option.
func homepageOption(slug, input string) string {
	for opt, in := range aliases[slug] {
		if in == input {
			return opt
		}
	}
	return input
}

// widget writes one widget's options (type first).
func (e *exporter) widget(c widgets.Config, typ, owner string) *yaml.Node {
	m := mapping()
	put(m, "type", scalar(typ))
	d, ok := widgets.Get(c.Slug)
	if c.URL != "" {
		put(m, "url", scalar(c.URL))
	}
	if ok {
		for _, in := range d.Inputs {
			opt := homepageOption(c.Slug, in.Name)
			switch {
			case in.Secret && (c.SecretsSet[in.Name] || (c.Borrow != nil && in.Required)):
				put(m, opt, e.placeholder(owner, opt))
			case !in.Secret && c.Settings[in.Name] != "" && c.Settings[in.Name] != in.Default:
				v := c.Settings[in.Name]
				if in.Name == "watchlist" || in.Name == "disk" && c.Slug == "resources" {
					l := seq()
					for _, s := range splitList(v) {
						l.Content = append(l.Content, scalar(s))
					}
					put(m, opt, l)
					continue
				}
				put(m, opt, scalar(v))
			}
		}
	}
	if ok && d.Own {
		m.HeadComment = "Rackward's own widget: Homepage has none of this type."
	}
	if c.Borrow != nil {
		m.HeadComment = "In Rackward this widget uses the " + c.Borrow.From + " " + c.Borrow.Name + "'s address and key."
	}
	if len(c.Fields) > 0 {
		l := seq()
		l.Style = yaml.FlowStyle
		hl := mapping()
		for _, f := range c.Fields {
			l.Content = append(l.Content, scalar(f.Key))
			if f.Highlight != nil {
				var v any
				b, _ := json.Marshal(f.Highlight)
				_ = json.Unmarshal(b, &v)
				var node yaml.Node
				if node.Encode(v) == nil {
					put(hl, f.Key, &node)
				}
			}
		}
		put(m, "fields", l)
		if len(hl.Content) > 0 {
			put(m, "highlight", hl)
		}
	}
	if len(c.Custom) > 0 {
		l := seq()
		for _, cf := range c.Custom {
			mm := mapping()
			put(mm, "field", scalar(cf.Path))
			put(mm, "label", scalar(cf.Label))
			if cf.Format != widgets.FText {
				put(mm, "format", scalar(string(cf.Format)))
			}
			l.Content = append(l.Content, mm)
		}
		put(m, "mappings", l)
	}
	if c.Interval > 0 && c.Interval != widgets.DefaultInterval {
		put(m, "refreshInterval", intNode(c.Interval*1000))
	}
	return m
}

func (e *exporter) services(in ExportInput) *yaml.Node {
	root := seq()
	byGroup := map[string][]ExportCard{}
	for _, c := range in.Cards {
		byGroup[c.Group] = append(byGroup[c.Group], c)
	}
	groups := slices.Clone(in.Order)
	for _, c := range in.Cards {
		if !slices.Contains(groups, c.Group) {
			groups = append(groups, c.Group)
		}
	}
	// A group inside another (decision 0082) is written nested in it, after its cards.
	parent := map[string]string{}
	for _, g := range in.Groups {
		if g.Parent != "" && g.Parent != g.Name {
			parent[g.Name] = g.Parent
		}
	}
	// A section with no cards of its own is still written, where its first group was.
	for i := 0; i < len(groups); i++ {
		if p := parent[groups[i]]; p != "" && !slices.Contains(groups, p) {
			groups = slices.Insert(groups, i, p)
		}
	}
	for _, g := range groups {
		if parent[g] != "" && slices.Contains(groups, parent[g]) {
			continue // written inside its parent
		}
		list := e.cardList(in, byGroup[g])
		for _, child := range groups {
			if parent[child] == g && len(byGroup[child]) > 0 {
				list.Content = append(list.Content, one(child, e.cardList(in, byGroup[child])))
			}
		}
		if len(list.Content) == 0 {
			continue
		}
		root.Content = append(root.Content, one(g, list))
	}
	return root
}

// cardList is one group's cards as Homepage's services.
func (e *exporter) cardList(in ExportInput, cards []ExportCard) *yaml.Node {
	list := seq()
	for _, c := range cards {
		m := mapping()
		if c.URL != "" {
			put(m, "href", scalar(c.URL))
		}
		if c.Description != "" {
			put(m, "description", scalar(c.Description))
		}
		if c.Icon != "" {
			put(m, "icon", scalar(c.Icon+".png"))
		}
		var ws []*yaml.Node
		for _, w := range in.Widgets {
			if w.Tile == c.Key || slices.Contains(c.Members, w.Tile) {
				ws = append(ws, e.widget(w, w.Slug, c.Name))
			}
		}
		switch {
		case len(ws) == 1:
			put(m, "widget", ws[0])
		case len(ws) > 1:
			l := seq()
			l.Content = ws
			put(m, "widgets", l)
		}
		list.Content = append(list.Content, one(c.Name, m))
	}
	return list
}

func (e *exporter) bookmarks(in ExportInput) *yaml.Node {
	root := seq()
	var groups []string
	for _, b := range in.Bookmarks {
		if !slices.Contains(groups, b.Group) {
			groups = append(groups, b.Group)
		}
	}
	slices.SortStableFunc(groups, func(a, b string) int { return index(in.Order, a) - index(in.Order, b) })
	for _, g := range groups {
		list := seq()
		for _, b := range in.Bookmarks {
			if b.Group != g {
				continue
			}
			m := mapping()
			if b.Abbr != "" {
				put(m, "abbr", scalar(b.Abbr))
			}
			if b.Icon != "" {
				put(m, "icon", scalar(b.Icon+".png"))
			}
			put(m, "href", scalar(b.URL))
			if b.Description != "" {
				put(m, "description", scalar(b.Description))
			}
			wrap := seq()
			wrap.Content = []*yaml.Node{m}
			list.Content = append(list.Content, one(b.Name, wrap))
		}
		root.Content = append(root.Content, one(g, list))
	}
	return root
}

func index(list []string, s string) int {
	if i := slices.Index(list, s); i >= 0 {
		return i
	}
	return len(list)
}

func (e *exporter) infoStrip(in ExportInput) *yaml.Node {
	root := seq()
	byID := map[int64]widgets.Config{}
	for _, w := range in.Widgets {
		byID[w.ID] = w
	}
	for _, h := range in.Info {
		m := mapping()
		typ := h.Kind
		size := func() {
			if s := h.Settings["size"]; s != "" {
				put(m, "text_size", scalar(s))
			}
		}
		switch h.Kind {
		case "greeting":
			put(m, "text", scalar(h.Settings["text"]))
			size()
		case "datetime":
			if l := h.Settings["locale"]; l != "" {
				put(m, "locale", scalar(l))
			}
			size()
			var f any
			if json.Unmarshal([]byte(h.Settings["format"]), &f) == nil && f != nil {
				var node yaml.Node
				if node.Encode(f) == nil {
					put(m, "format", &node)
				}
			}
		case "logo":
			if ic := h.Settings["icon"]; ic != "" {
				put(m, "icon", scalar(ic+".png"))
			}
		case "search":
			ps := splitList(h.Settings["provider"])
			if len(ps) == 1 {
				put(m, "provider", scalar(ps[0]))
			} else if len(ps) > 1 {
				l := seq()
				for _, p := range ps {
					l.Content = append(l.Content, scalar(p))
				}
				put(m, "provider", l)
			}
			for _, k := range []string{"url", "target"} {
				if v := h.Settings[k]; v != "" {
					put(m, k, scalar(v))
				}
			}
			if h.Settings["focus"] == "true" {
				put(m, "focus", boolNode(true))
			}
		case "widget":
			w, ok := byID[h.WidgetID]
			if !ok {
				continue
			}
			typ = w.Slug
			if typ == "unifi" {
				typ = "unifi_console"
			}
			m = e.infoWidget(w, typ)
			if l := h.Settings["label"]; l != "" {
				put(m, "label", scalar(l))
			}
		}
		root.Content = append(root.Content, one(typ, m))
	}
	return root
}

// infoWidget writes an info widget's options in Homepage's info-widget shape.
func (e *exporter) infoWidget(w widgets.Config, typ string) *yaml.Node {
	chosen := map[string]bool{}
	for _, f := range w.Fields {
		chosen[f.Key] = true
	}
	if d, ok := widgets.Get(w.Slug); ok && len(w.Fields) == 0 {
		for _, k := range d.DefaultFields() {
			chosen[k] = true
		}
	}
	switch w.Slug {
	case "resources":
		m := mapping()
		for _, f := range [][2]string{{"cpu", "cpu"}, {"memory", "memory"}, {"cputemp", "temp"}, {"uptime", "uptime"}} {
			if chosen[f[1]] {
				put(m, f[0], boolNode(true))
			}
		}
		if ds := splitList(defaultText(w.Settings["disk"], "/")); chosen["disk1"] && len(ds) > 0 {
			l := seq()
			for _, d := range ds {
				l.Content = append(l.Content, scalar(d))
			}
			put(m, "disk", l)
		}
		if chosen["net_rx"] || chosen["net_tx"] {
			if n := w.Settings["network"]; n != "" {
				put(m, "network", scalar(n))
			} else {
				put(m, "network", boolNode(true))
			}
		}
		if w.Settings["units"] == "imperial" {
			put(m, "units", scalar("imperial"))
		}
		return m
	case "glances":
		m := e.widget(widgets.Config{Slug: w.Slug, URL: w.URL, Settings: w.Settings, SecretsSet: w.SecretsSet,
			Borrow: w.Borrow}, typ, "glances")
		m.Content = m.Content[2:] // info widgets have no type key
		put(m, "cpu", boolNode(chosen["cpu"]))
		put(m, "mem", boolNode(chosen["mem"]))
		if chosen["temp"] {
			put(m, "cputemp", boolNode(true))
		}
		if fs := w.Settings["fs"]; fs != "" && chosen["fs_used"] {
			put(m, "disk", scalar(fs))
		}
		return m
	}
	m := e.widget(w, typ, typ)
	m.Content = m.Content[2:]
	return m
}

func (e *exporter) settings(in ExportInput) *yaml.Node {
	m := mapping()
	l := in.Look
	if l.Title != "" {
		put(m, "title", scalar(l.Title))
	}
	if l.BgBlur != 0 || l.BgSaturate != 100 || l.BgBrightness != 100 || l.BgOpacity != 100 {
		bg := mapping()
		bg.HeadComment = "The background image is uploaded in Rackward: add image: here."
		put(bg, "blur", scalar(tailwindBlur(l.BgBlur)))
		put(bg, "saturate", intNode(l.BgSaturate))
		put(bg, "brightness", intNode(l.BgBrightness))
		put(bg, "opacity", intNode(l.BgOpacity))
		put(m, "background", bg)
	}
	if l.CardBlur != "" {
		put(m, "cardBlur", scalar(l.CardBlur))
	}
	put(m, "headerStyle", scalar(l.HeaderStyle))
	put(m, "target", scalar(l.Target))
	if l.Status == "dot" {
		put(m, "statusStyle", scalar("dot"))
	}
	put(m, "showStats", boolNode(l.Stats))
	if l.EqualHeights {
		put(m, "useEqualHeights", boolNode(true))
	}
	if l.FullWidth {
		put(m, "fullWidth", boolNode(true))
	}
	if l.MaxGroupColumns != 4 {
		put(m, "maxGroupColumns", intNode(l.MaxGroupColumns))
	}
	layout := mapping()
	looks := map[string]store.HomeGroup{}
	for _, g := range in.Groups {
		looks[g.Name] = g
	}
	gms := map[string]*yaml.Node{}
	var nested []string
	for _, name := range in.Order {
		g := looks[name]
		gm := mapping()
		gms[name] = gm
		if g.Style == "column" {
			// Homepage's default
		} else {
			put(gm, "style", scalar("row"))
		}
		if g.Columns > 0 {
			put(gm, "columns", intNode(g.Columns))
		}
		if g.Icon != "" {
			put(gm, "icon", scalar(g.Icon+".png"))
		}
		if g.Tab != "" {
			put(gm, "tab", scalar(g.Tab))
		}
		if g.Collapsed {
			put(gm, "initiallyCollapsed", boolNode(true))
		}
		if g.HideHeader {
			put(gm, "header", boolNode(false))
		}
		if g.Parent != "" && g.Parent != name && slices.Contains(in.Order, g.Parent) {
			nested = append(nested, name) // inside its section's layout (decision 0082)
			continue
		}
		put(layout, name, gm)
	}
	for _, name := range nested {
		put(gms[looks[name].Parent], name, gms[name])
	}
	if len(layout.Content) > 0 {
		put(m, "layout", layout)
	}
	// Keys Homepage keeps here (Finnhub, weather) are the widgets' own: placeholders.
	return m
}

func tailwindBlur(px int) string {
	switch {
	case px <= 0:
		return "none"
	case px <= 4:
		return "sm"
	case px <= 8:
		return ""
	case px <= 12:
		return "md"
	case px <= 16:
		return "lg"
	}
	return "xl"
}
