package homeyaml

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/icons"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// Target is where Apply writes: the store's Home tables and the widget
// manager (which checks and seals each widget). CheckInfo checks an info
// item's settings as the API does, CheckWidget a new (id 0) or changed widget's
// as AddWidget and UpdateWidget do.
type Target interface {
	SetUISetting(ctx context.Context, key, value string) error
	SetHomeGroup(ctx context.Context, g store.HomeGroup) error
	DeleteHomeGroup(ctx context.Context, name string) error
	SetHomeGroupOrder(ctx context.Context, names []string) error
	SetHomeTile(ctx context.Context, t store.HomeTile) error
	AddHomeLink(ctx context.Context, t store.HomeTile) (string, error)
	RemoveLink(ctx context.Context, key string) error
	SetHomeOrder(ctx context.Context, keys []string) error
	AddHomeBookmark(ctx context.Context, b store.HomeBookmark) (int64, error)
	UpdateHomeBookmark(ctx context.Context, b store.HomeBookmark) error
	DeleteHomeBookmark(ctx context.Context, id int64) error
	SetHomeBookmarkOrder(ctx context.Context, ids []int64) error
	AddHomeInfo(ctx context.Context, h store.HomeInfo) (int64, error)
	UpdateHomeInfo(ctx context.Context, id int64, settings map[string]string) error
	DeleteHomeInfo(ctx context.Context, id int64) (int64, error)
	SetHomeInfoOrder(ctx context.Context, ids []int64) error
	AddWidget(ctx context.Context, c widgets.Config) (int64, error)
	UpdateWidget(ctx context.Context, id int64, c widgets.Config) error
	MoveWidget(ctx context.Context, id int64, pos int) error
	RemoveWidget(ctx context.Context, id int64) error
	CheckInfo(kind string, settings map[string]string) error
	CheckWidget(id int64, c widgets.Config) error
}

// Plan is what a document changes. Problems stop Apply: nothing changes
// until there are none. Warnings don't: each says what Apply skips, such as a
// card a scan no longer finds (decision 0103).
type Plan struct {
	Changes  []string  `json:"changes"`
	Problems []Problem `json:"problems"`
	Warnings []Problem `json:"warnings"`
	steps    []step
}

type step struct {
	what string
	do   func(ctx context.Context, t Target) error
}

// Result is what Apply did, and the plan's warnings: what it skipped.
type Result struct {
	Done     []string  `json:"done"`
	Problems []Problem `json:"problems"`
	Warnings []Problem `json:"warnings"`
}

type planner struct {
	ex    homeimport.Existing
	t     Target
	p     *Plan
	tiles map[string]*homeimport.Tile
}

func (pl *planner) bad(line int, format string, a ...any) {
	pl.p.Problems = append(pl.p.Problems, Problem{line, fmt.Sprintf(format, a...)})
}

// warn notes something Apply skips; it doesn't stop the rest (decision 0103).
func (pl *planner) warn(line int, format string, a ...any) {
	pl.p.Warnings = append(pl.p.Warnings, Problem{line, fmt.Sprintf(format, a...)})
}

func (pl *planner) do(what string, f func(ctx context.Context, t Target) error) {
	pl.p.Changes = append(pl.p.Changes, what)
	pl.p.steps = append(pl.p.steps, step{what, f})
}

// Check plans a document against what Home holds now. It changes nothing.
func Check(d *Doc, ex homeimport.Existing, t Target) *Plan {
	pl := &planner{ex: ex, t: t, p: &Plan{Changes: []string{}, Problems: []Problem{}, Warnings: []Problem{}}, tiles: map[string]*homeimport.Tile{}}
	for i := range ex.Tiles {
		pl.tiles[ex.Tiles[i].Key] = &ex.Tiles[i]
	}
	switch {
	case d.Layout == ex.Layout:
	case ex.Layout == "":
		pl.bad(0, "this document is for the %s layout: open that layout on Home to apply it", d.Layout)
	case d.Layout == "":
		pl.bad(0, "this document has no layout: line, so it's the main layout's; this is the %s layout", ex.Layout)
	default:
		pl.bad(0, "this document is for the %s layout, not %s", d.Layout, ex.Layout)
	}
	if d.Page != nil {
		pl.page(d.Page.Look)
	}
	if d.Groups != nil {
		pl.groups(*d.Groups)
	}
	if d.Info != nil {
		pl.info(*d.Info)
	}
	if len(pl.p.Problems) > 0 {
		pl.p.steps, pl.p.Changes = nil, []string{}
	}
	return pl.p
}

// Apply carries a plan out, in order. One failure doesn't stop the rest.
func Apply(ctx context.Context, p *Plan, t Target) Result {
	r := Result{Done: []string{}, Problems: []Problem{}, Warnings: p.Warnings}
	if r.Warnings == nil {
		r.Warnings = []Problem{}
	}
	if len(p.Problems) > 0 {
		r.Problems = p.Problems
		return r
	}
	for _, s := range p.steps {
		if err := s.do(ctx, t); err != nil {
			r.Problems = append(r.Problems, Problem{0, s.what + ": " + err.Error()})
			continue
		}
		r.Done = append(r.Done, s.what)
	}
	return r
}

// --- the page ---

func (pl *planner) page(l home.Look) {
	if err := l.Clean(); err != nil {
		pl.bad(0, "page: %v", err)
		return
	}
	was, _ := json.Marshal(pl.ex.Look)
	now, _ := json.Marshal(l)
	if bytes.Equal(was, now) {
		return
	}
	var a, b map[string]any
	_ = json.Unmarshal(was, &a)
	_ = json.Unmarshal(now, &b)
	var keys []string
	for k := range b {
		if fmt.Sprint(a[k]) != fmt.Sprint(b[k]) {
			if k == "wallpaper" {
				k = "background" // its name here (decision 0108)
			}
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	pl.do("Page settings: "+strings.Join(keys, ", "), func(ctx context.Context, t Target) error {
		return t.SetUISetting(ctx, home.SettingLook, string(now))
	})
}

// --- groups, their cards and bookmarks ---

// entry is a group of the document with the group it sits in.
type entry struct {
	g      *Group
	parent string
}

func bundled(name string) bool {
	_, ok := icons.ForApp(name)
	return ok
}

func httpURL(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

func (pl *planner) groups(doc []Group) {
	// Every group, a section's groups after it.
	var all []entry
	seen := map[string]int{}
	for i := range doc {
		all = append(all, entry{&doc[i], ""})
		for j := range doc[i].Groups {
			k := &doc[i].Groups[j]
			if len(k.Groups) > 0 {
				pl.bad(k.Groups[0].line, "%s sits inside %s, and groups go only one level deep", k.Groups[0].Name, k.Name)
			}
			all = append(all, entry{k, doc[i].Name})
		}
	}
	looks := map[string]store.HomeGroup{}
	for _, g := range pl.ex.Groups {
		looks[g.Name] = g
	}
	want := map[string]store.HomeGroup{}
	var names []string
	for _, e := range all {
		g := e.g
		g.Name = strings.TrimSpace(g.Name)
		w, okW := widthNames[g.Width]
		prev, twice := seen[g.Name] // by presence: a document built in code has no lines (decision 0106)
		switch {
		case g.Name == "" || len([]rune(g.Name)) > 40:
			pl.bad(g.line, "a group's name is 1 to 40 characters")
			continue
		case twice:
			pl.bad(g.line, "the group %s is here twice (see line %d)", g.Name, prev)
			continue
		case !okW:
			pl.bad(g.line, "%s: width is auto, 1/4, 1/3, 1/2, 2/3, 3/4 or full", g.Name)
		case g.Layout != "" && g.Layout != "row" && g.Layout != "column":
			pl.bad(g.line, "%s: layout is row (cards side by side) or column (stacked)", g.Name)
		case g.Columns < 0 || g.Columns > 8:
			pl.bad(g.line, "%s: columns is 0 (as many as fit) to 8", g.Name)
		case g.Icon != "" && !bundled(g.Icon):
			pl.bad(g.line, "%s: %q isn't a bundled icon", g.Name, g.Icon)
		case len([]rune(g.Tab)) > 40:
			pl.bad(g.line, "%s: a tab's name is at most 40 characters", g.Name)
		}
		seen[g.Name] = g.line
		names = append(names, g.Name)
		cur, stored := looks[g.Name]
		n := store.HomeGroup{Name: g.Name, Columns: g.Columns, Collapsed: g.Folded, Icon: g.Icon, Tab: g.Tab,
			HideHeader: g.HideHeader, Parent: e.parent, Width: w, Position: cur.Position,
			Own: cur.Own || (!stored && !slices.Contains(home.Categories, g.Name))}
		if g.Layout == "column" {
			n.Style = "column"
		}
		want[g.Name] = n
	}

	// Groups the document leaves out go back to their usual look.
	for _, g := range pl.ex.Groups {
		if _, ok := want[g.Name]; !ok {
			name := g.Name
			pl.do("Group "+name+": back to the usual look (left out)", func(ctx context.Context, t Target) error {
				return t.DeleteHomeGroup(ctx, name)
			})
		}
	}
	same := func(a, b store.HomeGroup) bool {
		norm := func(s string) string {
			if s == "row" {
				return ""
			}
			return s
		}
		return a.Columns == b.Columns && a.Collapsed == b.Collapsed && norm(a.Style) == norm(b.Style) && a.Icon == b.Icon &&
			a.Tab == b.Tab && a.HideHeader == b.HideHeader && a.Parent == b.Parent && a.Width == b.Width
	}
	// Out of a section first, then the groups on the page, then those inside one: the store keeps one level.
	for _, name := range names {
		cur, ok := looks[name]
		if ok && cur.Parent != "" && cur.Parent != want[name].Parent {
			out := cur
			out.Parent = ""
			pl.p.steps = append(pl.p.steps, step{"Group " + name + ": out of " + cur.Parent, func(ctx context.Context, t Target) error {
				return t.SetHomeGroup(ctx, out)
			}})
		}
	}
	for _, inner := range []bool{false, true} {
		for _, name := range names {
			n := want[name]
			cur, ok := looks[name]
			if (n.Parent != "") != inner {
				continue
			}
			if !ok {
				cur = store.HomeGroup{Name: name}
			}
			if same(cur, n) {
				continue
			}
			pl.do("Group "+name+": "+describeGroup(cur, n), func(ctx context.Context, t Target) error {
				return t.SetHomeGroup(ctx, n)
			})
		}
	}
	// Their order.
	var now []string
	var walk func(ps []*place)
	walk = func(ps []*place) {
		for _, p := range ps {
			if _, ok := want[p.name]; ok {
				now = append(now, p.name)
			}
			walk(p.kids)
		}
	}
	walk(arrange(pl.ex))
	if !slices.Equal(now, names) && len(names) > 0 {
		order := slices.Clone(names)
		pl.do("The groups' order", func(ctx context.Context, t Target) error { return t.SetHomeGroupOrder(ctx, order) })
	}

	pl.cards(all)
	pl.bookmarks(all)
}

func describeGroup(a, b store.HomeGroup) string {
	var out []string
	if a.Width != b.Width {
		out = append(out, "width "+cmpOr(widthName(b.Width), "auto"))
	}
	if a.Parent != b.Parent {
		if b.Parent == "" {
			out = append(out, "on the page")
		} else {
			out = append(out, "inside "+b.Parent)
		}
	}
	if (a.Style == "column") != (b.Style == "column") {
		out = append(out, map[bool]string{true: "cards stacked", false: "cards side by side"}[b.Style == "column"])
	}
	if a.Columns != b.Columns {
		switch b.Columns {
		case 0:
			out = append(out, "as many columns as fit")
		case 1:
			out = append(out, "1 column")
		default:
			out = append(out, fmt.Sprintf("%d columns", b.Columns))
		}
	}
	if a.Icon != b.Icon {
		out = append(out, "icon")
	}
	if a.Tab != b.Tab {
		out = append(out, "tab "+cmpOr(b.Tab, "(every tab)"))
	}
	if a.HideHeader != b.HideHeader {
		out = append(out, map[bool]string{true: "heading hidden", false: "heading shown"}[b.HideHeader])
	}
	if a.Collapsed != b.Collapsed {
		out = append(out, map[bool]string{true: "folded", false: "unfolded"}[b.Collapsed])
	}
	return strings.Join(out, ", ")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// cards plans the cards: their choices, new and removed links, widgets and order.
func (pl *planner) cards(all []entry) {
	seen := map[string]int{}
	var order []func() string // the cards in the document's order (a new link's key is known once it's added)
	changed := false
	for _, e := range all {
		group := e.g.Name
		for i := range e.g.Cards {
			c := &e.g.Cards[i]
			c.Name, c.Key, c.URL = strings.TrimSpace(c.Name), strings.TrimSpace(c.Key), strings.TrimSpace(c.URL)
			if c.Span < 0 || c.Span > store.MaxTileSpan {
				pl.bad(c.line, "%s: span is 1 to %d columns", c.Name, store.MaxTileSpan)
			}
			if c.Color != "" && !store.IsHexColor(strings.ToLower(c.Color)) {
				pl.bad(c.line, "%s: color is #rrggbb", c.Name)
			}
			if !slices.Contains(store.TileColorStyles, c.ColorStyle) {
				pl.bad(c.line, "%s: color_style is gradient or solid (or left out for a tint)", c.Name)
			}
			if c.Key == "" {
				pl.newLink(c, group, &order)
				changed = true
				continue
			}
			t := pl.tiles[c.Key]
			prev, twice := seen[c.Key] // by presence: a document built in code has no lines (decision 0106)
			switch {
			case t == nil && found(c.Key):
				// A scan can drop a service between Download and Apply: skip
				// that card and apply the rest (decision 0103).
				pl.warn(c.line, "%s: no card has the key %q any more (Rackward no longer finds it); this card is skipped",
					cmpOr(c.Name, c.Key), c.Key)
				continue
			case t == nil:
				pl.bad(c.line, "no card has the key %q (a new link has no key)", c.Key)
				continue
			case twice:
				pl.bad(c.line, "the card %s is here twice (see line %d)", c.Key, prev)
				continue
			case c.Icon != "" && c.Icon != "upload" && !bundled(c.Icon):
				pl.bad(c.line, "%s: %q isn't a bundled icon", c.Name, c.Icon)
			case c.Icon == "upload" && (t.Stored == nil || t.Stored.Icon != "upload"):
				pl.bad(c.line, "%s: upload an icon in its editor; here icon is a bundled icon's name", c.Name)
			case userMade(t) && !httpURL(c.URL) && (t.URL != "" || c.URL != ""):
				pl.bad(c.line, "%s: a link's url starts with http:// or https://", c.Name)
			case userMade(t) && c.Name == "":
				pl.bad(c.line, "a %s needs a name", map[bool]string{true: "link", false: "card"}[t.Kind == "link"])
			}
			seen[c.Key] = c.line
			key := c.Key
			order = append(order, func() string { return key })
			pl.card(c, t, group)
			if c.Widgets != nil {
				pl.widgets(*c.Widgets, c.Name, func() string { return key }, widgetsOf(pl.ex, t))
			}
		}
	}
	// Links and cards made for widgets that the document leaves out are
	// removed, with their widgets; cards Rackward found stay (decision 0103).
	for i := range pl.ex.Tiles {
		t := &pl.ex.Tiles[i]
		if userMade(t) && !has(seen, t.Key) {
			key, what := t.Key, map[bool]string{true: "Link ", false: "Card "}[t.Kind == "link"]+t.Name
			if pl.ex.Layout != "" { // another layout: hidden there, still on the others (decision 0109)
				if t.Hidden || t.Stored == nil {
					continue
				}
				nt, h := *t.Stored, true
				nt.Manual, nt.Hidden = true, &h
				pl.warn(0, "%s is left out, so it's hidden in this layout; it stays on the others (the main layout's document removes it)", what)
				pl.do(what+": hidden in this layout (left out)", func(ctx context.Context, tg Target) error { return tg.SetHomeTile(ctx, nt) })
				continue
			}
			changed = true
			pl.do(what+": removed (left out)", func(ctx context.Context, tg Target) error { return tg.RemoveLink(ctx, key) })
		}
	}
	// The order: cards as the document lists them, then the ones it leaves out, as they are.
	var listed, now []string
	for _, f := range order {
		listed = append(listed, f())
	}
	for i := range pl.ex.Tiles {
		if k := pl.ex.Tiles[i].Key; has(seen, k) {
			now = append(now, k)
		}
	}
	rank := map[string]int{}
	for i, e := range all {
		rank[e.g.Name] = i
	}
	slices.SortStableFunc(now, func(a, b string) int {
		return rank[pl.groupOf(a, all)] - rank[pl.groupOf(b, all)]
	})
	if changed || !slices.Equal(listed, now) {
		var rest []string
		for i := range pl.ex.Tiles {
			if t := &pl.ex.Tiles[i]; !has(seen, t.Key) && !userMade(t) {
				rest = append(rest, t.Key)
			}
		}
		if len(order) > 0 {
			pl.do("The cards' order", func(ctx context.Context, t Target) error {
				keys := make([]string, 0, len(order)+len(rest))
				for _, f := range order {
					if k := f(); k != "" {
						keys = append(keys, k)
					}
				}
				return t.SetHomeOrder(ctx, append(keys, rest...))
			})
		}
	}
}

// has says a key is in a map, whatever its value (a line: 0 in a document built in code).
func has[V any](m map[string]V, k string) bool {
	_, ok := m[k]
	return ok
}

// userMade says a card is the user's own: a link, or a card made for widgets
// with no address (kind "card", decision 0101). Both are stored as Manual
// and removed when a document leaves them out (decision 0103).
func userMade(t *homeimport.Tile) bool { return t.Kind == "link" || t.Kind == "card" }

// found says a key names a card Rackward found (a service or a source), which a
// later scan may no longer find. A link's key is the user's own: one that's
// gone is a mistake in the document.
func found(key string) bool {
	return strings.HasPrefix(key, "service:") || strings.HasPrefix(key, "source:")
}

// groupOf is the group the document puts a card in.
func (pl *planner) groupOf(key string, all []entry) string {
	for _, e := range all {
		for _, c := range e.g.Cards {
			if c.Key == key {
				return e.g.Name
			}
		}
	}
	return ""
}

// tileOf is a card's stored choices as the document has them.
func tileOf(c *Card, group string) store.HomeTile {
	t := store.HomeTile{Name: c.Name, Category: group, URL: c.URL, Pinned: c.Pinned, Description: c.Description,
		Icon: c.Icon, Color: strings.ToLower(c.Color), ColorStyle: c.ColorStyle, Show: c.Show.store()}
	if c.Span > 1 {
		t.Span = c.Span
	}
	if c.Hidden {
		h := true
		t.Hidden = &h
	}
	return t
}

func (pl *planner) newLink(c *Card, group string, order *[]func() string) {
	switch {
	case c.Name == "":
		pl.bad(c.line, "a new link needs a name")
		return
	case c.URL == "" && c.Widgets != nil && len(*c.Widgets) > 0: // a card for widgets (decision 0101)
	case !httpURL(c.URL):
		pl.bad(c.line, "%s: a new link needs a url starting with http:// or https:// (or widgets, for a card without one)", c.Name)
		return
	case c.Icon != "" && !bundled(c.Icon):
		pl.bad(c.line, "%s: %q isn't a bundled icon", c.Name, c.Icon)
		return
	}
	nt := tileOf(c, group)
	key := new(string)
	*order = append(*order, func() string { return *key })
	pl.do("Link "+c.Name+": added to "+group, func(ctx context.Context, t Target) error {
		k, err := t.AddHomeLink(ctx, nt)
		*key = k
		return err
	})
	if c.Widgets != nil {
		pl.widgets(*c.Widgets, c.Name, func() string { return *key }, nil)
	}
}

// card plans one card's choices.
func (pl *planner) card(c *Card, t *homeimport.Tile, group string) {
	link := userMade(t) // stored as Manual: the store refuses a link: key otherwise
	if !link && c.URL != "" && !httpURL(c.URL) {
		pl.bad(c.line, "%s: a click target url must start with http:// or https://", cmpOr(c.Name, t.Name))
	}
	st := store.HomeTile{Key: t.Key}
	if t.Stored != nil {
		st = *t.Stored
	}
	st.Manual = link
	nt := st
	if c.Name != t.Name {
		nt.Name = c.Name
	}
	if group != category(t) {
		nt.Category = group
	}
	if c.Hidden != t.Hidden {
		h := c.Hidden
		nt.Hidden = &h
		if !link && h == t.AutoHidden {
			nt.Hidden = nil
		}
	}
	d := tileOf(c, group)
	nt.Pinned, nt.Description, nt.Icon, nt.Span, nt.Color, nt.ColorStyle, nt.Show = d.Pinned, d.Description, d.Icon, d.Span, d.Color, d.ColorStyle, d.Show
	if st.Span <= 1 && nt.Span <= 1 {
		nt.Span = st.Span
	}
	if link {
		nt.URL = c.URL
	} else if u := c.URL; u == "" && st.URL != "" && st.URL != cmpOr(t.Found, t.URL) {
		nt.URL, nt.Follow = "", true // url: was taken out: forget the stored click target, so the card follows discovery even when the app's address moves later
	} else if u != "" && u != st.URL {
		nt.URL = u // url: sets the click target in front of the discovered address
	}
	var what []string
	if nt.Name != st.Name {
		what = append(what, "name")
	}
	if nt.Category != st.Category {
		what = append(what, "into "+group)
	}
	if (nt.Hidden == nil) != (st.Hidden == nil) || (nt.Hidden != nil && st.Hidden != nil && *nt.Hidden != *st.Hidden) {
		what = append(what, map[bool]string{true: "hidden", false: "shown"}[c.Hidden])
	}
	if nt.Pinned != st.Pinned {
		what = append(what, map[bool]string{true: "pinned", false: "unpinned"}[nt.Pinned])
	}
	if nt.URL != st.URL {
		what = append(what, "url")
	}
	for _, f := range []struct {
		name string
		a, b any
	}{{"description", st.Description, nt.Description}, {"icon", st.Icon, nt.Icon}, {spanText(nt.Span), st.Span, nt.Span},
		{"color", st.Color, nt.Color}, {"color style", st.ColorStyle, nt.ColorStyle}, {"lines shown", showText(st.Show), showText(nt.Show)}} {
		if f.a != f.b {
			what = append(what, f.name)
		}
	}
	if len(what) == 0 {
		return
	}
	pl.do(cmpOr(c.Name, t.Name)+": "+strings.Join(what, ", "), func(ctx context.Context, tg Target) error {
		return tg.SetHomeTile(ctx, nt)
	})
}

// spanText is a card's new width, as the list of changes says it.
func spanText(span int) string {
	if span <= 1 {
		return "1 column wide"
	}
	return fmt.Sprintf("%d columns wide", span)
}

// showText is a card's line choices as one comparable string.
func showText(c store.CardShow) string {
	f := func(b *bool) string {
		if b == nil {
			return "-"
		}
		return fmt.Sprint(*b)
	}
	return f(c.Address) + f(c.Device) + f(c.Guest) + f(c.Description)
}

// --- widgets ---

// widgetConfig is a widget of the document as the manager takes it.
func (pl *planner) widgetConfig(w *Widget) (widgets.Config, bool) {
	c := widgets.Config{Slug: strings.TrimSpace(w.Kind), URL: strings.TrimSpace(w.URL), Insecure: w.Insecure,
		Settings: w.Settings, Interval: w.Interval, ListLen: w.ListLen, Fields: []widgets.FieldChoice{}, Custom: []widgets.Custom{}}
	if c.Settings == nil {
		c.Settings = map[string]string{}
	}
	ok := true
	conv := func(name string, from []map[string]any, to any) {
		if len(from) == 0 {
			return
		}
		b, err := json.Marshal(from)
		if err == nil {
			dec := json.NewDecoder(bytes.NewReader(b))
			dec.DisallowUnknownFields()
			err = dec.Decode(to)
		}
		if err != nil {
			pl.bad(w.line, "%s: %s: %v", w.Kind, name, err)
			ok = false
		}
	}
	conv("fields", w.Fields, &c.Fields)
	conv("custom", w.Custom, &c.Custom)
	if w.Borrow != "" {
		from, name, cut := strings.Cut(w.Borrow, "/")
		if !cut || (from != "source" && from != "media") || name == "" {
			pl.bad(w.line, "%s: borrow is source/<a source's name> or media/<a media app's name>", w.Kind)
			ok = false
		}
		c.Borrow = &widgets.BorrowRef{From: from, Name: name}
	}
	if len(w.Keys) > 0 {
		c.Secrets = map[string]*string{}
		for k, v := range w.Keys {
			c.Secrets[k] = &v
		}
	}
	return c, ok
}

// sameWidget says whether a widget of the document asks for nothing new.
func sameWidget(a, b widgets.Config) bool {
	j := func(v any) string { s, _ := json.Marshal(v); return string(s) }
	bor := func(r *widgets.BorrowRef) string {
		if r == nil {
			return ""
		}
		return r.From + "/" + r.Name
	}
	return len(b.Secrets) == 0 && a.URL == b.URL && a.Insecure == b.Insecure && maps.Equal(a.Settings, b.Settings) &&
		j(a.Fields) == j(b.Fields) && j(a.Custom) == j(b.Custom) && a.Interval == b.Interval && a.ListLen == b.ListLen &&
		bor(a.Borrow) == bor(b.Borrow)
}

// secretsStay refuses a new address without its keys: a stored one isn't sent
// to another server (decision 0131).
func (pl *planner) secretsStay(w *Widget, card string, cur, next widgets.Config) bool {
	_, again := widgets.SecretsAgain(cur, next)
	if len(again) > 0 {
		pl.bad(w.line, "%s: the %s widget has a new address: add its %s again under keys (a stored one isn't sent to another address)",
			card, w.Kind, strings.Join(again, " and "))
	}
	return len(again) == 0
}

// widgets plans a card's widgets: changed, added, removed and their order.
// widgetOK says whether the save would take a new (id 0) or changed widget: a
// document that can't be applied is refused before anything changes (issue 53).
func (pl *planner) widgetOK(w *Widget, card string, id int64, c widgets.Config) bool {
	if pl.t == nil {
		return true
	}
	c.Settings, c.Fields, c.Custom = maps.Clone(c.Settings), slices.Clone(c.Fields), slices.Clone(c.Custom) // checking fills defaults in
	if err := pl.t.CheckWidget(id, c); err != nil {
		pl.bad(w.line, "%s: %s: %v", card, w.Kind, err)
		return false
	}
	return true
}

func (pl *planner) widgets(doc []Widget, card string, key func() string, have []widgets.Config) {
	byID := map[int64]widgets.Config{}
	for _, w := range have {
		byID[w.ID] = w
	}
	if len(doc) > store.MaxWidgetsPerTile {
		pl.bad(doc[store.MaxWidgetsPerTile].line, "%s: a card holds %d widgets at most", card, store.MaxWidgetsPerTile)
		return
	}
	seen := map[int64]bool{}
	var ids []func() int64
	moved := false
	// Removed first: a full card has no room for a new one until then.
	var kept []int64
	for _, w := range have {
		if !slices.ContainsFunc(doc, func(d Widget) bool { return d.ID == w.ID }) {
			id := w.ID
			moved = true
			pl.do(card+": the "+w.Slug+" widget removed (left out)", func(ctx context.Context, t Target) error { return t.RemoveWidget(ctx, id) })
			continue
		}
		kept = append(kept, w.ID)
	}
	for i := range doc {
		w := &doc[i]
		_, known := widgets.Get(strings.TrimSpace(w.Kind))
		if !known {
			pl.bad(w.line, "%s: %q isn't a widget Rackward has", card, w.Kind)
			continue
		}
		c, ok := pl.widgetConfig(w)
		if !ok {
			continue
		}
		if w.ID > 0 {
			cur, mine := byID[w.ID]
			switch {
			case !mine:
				pl.bad(w.line, "%s: widget %d isn't on this card (a new widget has no id)", card, w.ID)
				continue
			case seen[w.ID]:
				pl.bad(w.line, "%s: widget %d is here twice", card, w.ID)
				continue
			case cur.Slug != c.Slug:
				pl.bad(w.line, "%s: widget %d is %s; to change its kind, remove it and add a new one", card, w.ID, cur.Slug)
				continue
			}
			seen[w.ID] = true
			id := w.ID
			ids = append(ids, func() int64 { return id })
			c.Tile = cur.Tile
			if !pl.secretsStay(w, card, cur, c) {
				continue
			}
			if !sameWidget(cur, c) && pl.widgetOK(w, card, id, c) {
				pl.do(card+": the "+w.Kind+" widget", func(ctx context.Context, t Target) error { return t.UpdateWidget(ctx, id, c) })
			}
			continue
		}
		if !pl.widgetOK(w, card, 0, c) {
			continue
		}
		id := new(int64)
		ids = append(ids, func() int64 { return *id })
		moved = true
		pl.do(card+": a new "+w.Kind+" widget", func(ctx context.Context, t Target) error {
			c.Tile = key()
			if c.Tile == "" {
				return fmt.Errorf("the card wasn't added")
			}
			n, err := t.AddWidget(ctx, c)
			*id = n
			return err
		})
	}
	var listed []int64
	for _, f := range ids {
		if id := f(); id > 0 {
			listed = append(listed, id)
		}
	}
	if (moved || !slices.Equal(kept, listed)) && len(ids) > 1 {
		pl.do(card+": the widgets' order", func(ctx context.Context, t Target) error {
			pos := 0
			for _, f := range ids {
				if id := f(); id > 0 {
					pos++
					if err := t.MoveWidget(ctx, id, pos); err != nil {
						return err
					}
				}
			}
			return nil
		})
	}
}

// --- bookmarks ---

func (pl *planner) bookmarks(all []entry) {
	have := map[int64]store.HomeBookmark{}
	for _, b := range pl.ex.Bookmarks {
		have[b.ID] = b
	}
	seen := map[int64]bool{}
	var ids []func() int64
	added := false
	for _, e := range all {
		for i := range e.g.Bookmarks {
			b := &e.g.Bookmarks[i]
			nb := store.HomeBookmark{ID: b.ID, Group: e.g.Name, Name: strings.TrimSpace(b.Name), Abbr: strings.TrimSpace(b.Abbr),
				Icon: strings.TrimSpace(b.Icon), URL: strings.TrimSpace(b.URL), Description: strings.TrimSpace(b.Description)}
			switch {
			case nb.Name == "":
				pl.bad(b.line, "a bookmark needs a name")
				continue
			case !httpURL(nb.URL):
				pl.bad(b.line, "%s: a bookmark's url starts with http:// or https://", nb.Name)
				continue
			case len([]rune(nb.Abbr)) > 3:
				pl.bad(b.line, "%s: abbr is up to 3 characters", nb.Name)
				continue
			case nb.Icon != "" && !bundled(nb.Icon):
				pl.bad(b.line, "%s: %q isn't a bundled icon", nb.Name, nb.Icon)
				continue
			}
			if b.ID > 0 {
				cur, ok := have[b.ID]
				switch {
				case !ok:
					pl.bad(b.line, "%s: no bookmark has the id %d (a new one has no id)", nb.Name, b.ID)
					continue
				case seen[b.ID]:
					pl.bad(b.line, "%s: the bookmark %d is here twice", nb.Name, b.ID)
					continue
				}
				seen[b.ID] = true
				id := b.ID
				ids = append(ids, func() int64 { return id })
				nb.Position = cur.Position
				if cur != nb {
					pl.do("Bookmark "+nb.Name, func(ctx context.Context, t Target) error { return t.UpdateHomeBookmark(ctx, nb) })
				}
				continue
			}
			id := new(int64)
			ids = append(ids, func() int64 { return *id })
			added = true
			pl.do("Bookmark "+nb.Name+": added to "+nb.Group, func(ctx context.Context, t Target) error {
				n, err := t.AddHomeBookmark(ctx, nb)
				*id = n
				return err
			})
		}
	}
	var kept []int64
	for _, b := range pl.ex.Bookmarks {
		if !seen[b.ID] {
			id := b.ID
			pl.do("Bookmark "+b.Name+": removed (left out)", func(ctx context.Context, t Target) error { return t.DeleteHomeBookmark(ctx, id) })
			continue
		}
		kept = append(kept, b.ID)
	}
	if len(ids) > 1 && (added || !slices.Equal(kept, resolve(ids))) {
		pl.do("The bookmarks' order", func(ctx context.Context, t Target) error { return t.SetHomeBookmarkOrder(ctx, resolve(ids)) })
	}
}

// resolve is the ids known so far, in order.
func resolve(ids []func() int64) []int64 {
	out := []int64{}
	for _, f := range ids {
		if id := f(); id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// --- the info strip ---

func (pl *planner) info(doc []Info) {
	if len(doc) > store.MaxInfoItems {
		pl.bad(doc[store.MaxInfoItems].line, "the info strip holds at most %d items", store.MaxInfoItems)
		return
	}
	n := 0
	for i := range doc {
		if doc[i].Widget == nil {
			continue
		}
		if n++; n > store.MaxWidgetsPerTile {
			pl.bad(doc[i].line, "the info strip holds at most %d widgets", store.MaxWidgetsPerTile)
			return
		}
	}
	have := map[int64]store.HomeInfo{}
	for _, h := range pl.ex.Info {
		have[h.ID] = h
	}
	cfgs := map[int64]widgets.Config{}
	for _, w := range pl.ex.Widgets {
		cfgs[w.ID] = w
	}
	seen := map[int64]bool{}
	var ids []func() int64
	added := false
	// Removed first, as on a card.
	var kept []int64
	for _, h := range pl.ex.Info {
		if !slices.ContainsFunc(doc, func(d Info) bool { return d.ID == h.ID }) {
			id := h.ID
			pl.do("Info strip: "+h.Kind+" removed (left out)", func(ctx context.Context, t Target) error {
				wid, err := t.DeleteHomeInfo(ctx, id)
				if err == nil && wid > 0 {
					err = t.RemoveWidget(ctx, wid)
				}
				return err
			})
			continue
		}
		kept = append(kept, h.ID)
	}
	for i := range doc {
		it := &doc[i]
		it.Kind = strings.TrimSpace(it.Kind)
		page := slices.Contains(store.InfoKinds, it.Kind)
		if !page && it.Kind != "widget" {
			pl.bad(it.line, "kind is greeting, datetime, logo, search or widget")
			continue
		}
		if page && it.Widget != nil {
			pl.bad(it.line, "%s has no widget: widget: goes with kind: widget", it.Kind)
			continue
		}
		set := it.Settings
		if set == nil {
			set = map[string]string{}
		}
		if page {
			if err := pl.t.CheckInfo(it.Kind, set); err != nil {
				pl.bad(it.line, "%s: %v", it.Kind, err)
				continue
			}
		} else if slices.ContainsFunc(slices.Collect(maps.Keys(set)), func(k string) bool { return k != "label" || len([]rune(set[k])) > 60 }) {
			pl.bad(it.line, "an info widget's settings: only a label of up to 60 characters (the rest goes under widget:)")
			continue
		}
		var wc widgets.Config
		if it.Widget != nil {
			d, known := widgets.Get(strings.TrimSpace(it.Widget.Kind))
			if !known || !d.Info {
				pl.bad(it.Widget.line, "%q isn't a widget for the info strip", it.Widget.Kind)
				continue
			}
			c, ok := pl.widgetConfig(it.Widget)
			if !ok {
				continue
			}
			wc = c
		}
		if it.ID > 0 {
			cur, ok := have[it.ID]
			switch {
			case !ok:
				pl.bad(it.line, "no info item has the id %d (a new one has no id)", it.ID)
				continue
			case seen[it.ID]:
				pl.bad(it.line, "the info item %d is here twice", it.ID)
				continue
			case cur.Kind != it.Kind:
				pl.bad(it.line, "info item %d is %s; to change its kind, remove it and add a new one", it.ID, cur.Kind)
				continue
			}
			seen[it.ID] = true
			id := it.ID
			ids = append(ids, func() int64 { return id })
			if !maps.Equal(cur.Settings, set) && (len(cur.Settings) > 0 || len(set) > 0) {
				pl.do("Info strip: "+it.Kind+" settings", func(ctx context.Context, t Target) error { return t.UpdateHomeInfo(ctx, id, set) })
			}
			if it.Widget != nil {
				w := cfgs[cur.WidgetID]
				if w.Slug != wc.Slug {
					pl.bad(it.Widget.line, "this item's widget is %s; to change its kind, remove the item and add a new one", w.Slug)
					continue
				}
				wid := cur.WidgetID
				wc.Tile = store.InfoWidgetTile
				if !pl.secretsStay(it.Widget, "the info strip", w, wc) {
					continue
				}
				if !sameWidget(w, wc) && pl.widgetOK(it.Widget, "the info strip", wid, wc) {
					pl.do("Info strip: the "+wc.Slug+" widget", func(ctx context.Context, t Target) error { return t.UpdateWidget(ctx, wid, wc) })
				}
			}
			continue
		}
		if !page && it.Widget == nil {
			pl.bad(it.line, "a new info widget needs widget: with its kind")
			continue
		}
		if !page {
			wc.Tile = store.InfoWidgetTile
			if !pl.widgetOK(it.Widget, "the info strip", 0, wc) {
				continue
			}
		}
		id := new(int64)
		ids = append(ids, func() int64 { return *id })
		added = true
		kind := it.Kind
		pl.do("Info strip: a new "+cmpOr(wc.Slug, kind), func(ctx context.Context, t Target) error {
			h := store.HomeInfo{Kind: kind, Settings: set}
			if kind == "widget" {
				wc.Tile = store.InfoWidgetTile
				wid, err := t.AddWidget(ctx, wc)
				if err != nil {
					return err
				}
				h.WidgetID = wid
				n, err := t.AddHomeInfo(ctx, h)
				if err != nil {
					_ = t.RemoveWidget(ctx, wid)
				}
				*id = n
				return err
			}
			n, err := t.AddHomeInfo(ctx, h)
			*id = n
			return err
		})
	}
	if len(ids) > 1 && (added || !slices.Equal(kept, resolve(ids))) {
		pl.do("The info strip's order", func(ctx context.Context, t Target) error { return t.SetHomeInfoOrder(ctx, resolve(ids)) })
	}
}
