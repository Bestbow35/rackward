// Package homeversion says in words what restoring a version of Home would
// change (decision 0105). It is pure: it compares two store.HomeSnapshot
// values (Home now and the version) and names cards, widgets, groups,
// bookmarks and info items, never their addresses, settings or keys. The
// store saves and restores versions; the API lists them with these words.
package homeversion

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// Changes is what restoring `to` (a version) over `from` (Home now) changes,
// in words, in a stable order: the page, cards, widgets, groups, bookmarks
// and the info strip. names are the cards' names as Home shows them now, by
// key (a card Rackward found has no name stored unless the user gave one).
func Changes(from, to store.HomeSnapshot, names map[string]string) []string {
	c := &differ{from: from, to: to, names: names}
	c.page()
	c.tiles()
	c.icons()
	c.widgetRows()
	c.groups()
	c.bookmarks()
	c.info()
	c.layouts()
	if c.out == nil {
		return []string{}
	}
	return c.out
}

type differ struct {
	from, to store.HomeSnapshot
	names    map[string]string
	out      []string
}

func (c *differ) add(format string, a ...any) { c.out = append(c.out, fmt.Sprintf(format, a...)) }

// byKey indexes a table's rows by a key made of some of their columns.
func byKey(rows []store.HomeRow, cols ...string) map[string]store.HomeRow {
	m := map[string]store.HomeRow{}
	for _, r := range rows {
		var parts []string
		for _, col := range cols {
			parts = append(parts, fmt.Sprint(r[col]))
		}
		m[strings.Join(parts, "/")] = r
	}
	return m
}

// keys is the union of two indexes' keys: the version's in its order, then the ones only Home now has.
func keys(rows []store.HomeRow, a, b map[string]store.HomeRow, cols ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rows {
		var parts []string
		for _, col := range cols {
			parts = append(parts, fmt.Sprint(r[col]))
		}
		if k := strings.Join(parts, "/"); !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	var rest []string
	for k := range a {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	for k := range b {
		if !seen[k] && !slices.Contains(rest, k) {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

func str(r store.HomeRow, col string) string {
	if r == nil || r[col] == nil {
		return ""
	}
	return fmt.Sprint(r[col])
}

func same(a, b store.HomeRow, col string) bool { return str(a, col) == str(b, col) }

// field is a column and how a change to it reads.
type field struct{ col, label string }

// changed lists the labels of the fields that differ, each once.
func changed(a, b store.HomeRow, fields []field) []string {
	var out []string
	for _, f := range fields {
		if !same(a, b, f.col) && !slices.Contains(out, f.label) {
			out = append(out, f.label)
		}
	}
	return out
}

// moved says the rows' order differs: the keys both have, in each one's order.
func moved(from, to []store.HomeRow, col, pos string) bool {
	order := func(rows []store.HomeRow, other map[string]store.HomeRow) []string {
		list := slices.Clone(rows)
		slices.SortStableFunc(list, func(a, b store.HomeRow) int { return cmp.Compare(num(a, pos), num(b, pos)) })
		var out []string
		for _, r := range list {
			if _, ok := other[str(r, col)]; ok {
				out = append(out, str(r, col))
			}
		}
		return out
	}
	return !slices.Equal(order(from, byKey(to, col)), order(to, byKey(from, col)))
}

func num(r store.HomeRow, col string) int64 {
	if v, ok := r[col].(int64); ok {
		return v
	}
	return 0
}

// --- the page ---

func (c *differ) page() {
	if c.from.Look == c.to.Look {
		return
	}
	a, _ := json.Marshal(home.ParseLook(c.from.Look))
	b, _ := json.Marshal(home.ParseLook(c.to.Look))
	var ma, mb map[string]any
	_ = json.Unmarshal(a, &ma)
	_ = json.Unmarshal(b, &mb)
	var diff []string
	for k := range mb {
		if fmt.Sprint(ma[k]) != fmt.Sprint(mb[k]) {
			diff = append(diff, k)
		}
	}
	if len(diff) == 0 {
		return
	}
	sort.Strings(diff)
	c.add("Page settings: %s", strings.Join(diff, ", "))
}

// --- cards ---

var tileFields = []field{
	{"name", "name"}, {"category", "group"}, {"url", "address"}, {"hidden", "hidden or shown"}, {"pinned", "favorite"},
	{"description", "description"}, {"icon", "icon"}, {"span", "width"}, {"color", "colour"}, {"color_style", "colour"},
	{"show_address", "lines shown"}, {"show_device", "lines shown"}, {"show_guest", "lines shown"},
	{"show_description", "lines shown"},
}

// cardName is how a card is called: Home's name for it now, else the name stored with it, else its key.
func (c *differ) cardName(key string) string {
	if key == "info" {
		return "the info strip"
	}
	if n := c.names[key]; n != "" {
		return n
	}
	for _, rows := range [][]store.HomeRow{c.to.Tables["home_tile"], c.from.Tables["home_tile"]} {
		for _, r := range rows {
			if str(r, "key") == key && str(r, "name") != "" {
				return str(r, "name")
			}
		}
	}
	return key
}

func own(r store.HomeRow) bool { return str(r, "manual") == "1" }

func ownKind(r store.HomeRow) string {
	if str(r, "url") == "" {
		return "Card"
	}
	return "Link"
}

func (c *differ) tiles() {
	from, to := c.from.Tables["home_tile"], c.to.Tables["home_tile"]
	a, b := byKey(from, "key"), byKey(to, "key")
	for _, k := range keys(to, a, b, "key") {
		now, then := a[k], b[k]
		switch {
		case then != nil && own(then) && (now == nil || !own(now)):
			c.add("%s %s: comes back", ownKind(then), cmp.Or(str(then, "name"), k))
		case now != nil && own(now) && (then == nil || !own(then)):
			c.add("%s %s: removed (added after this version)", ownKind(now), cmp.Or(str(now, "name"), k))
		default: // a card Rackward found (no row: as found), or the same link
			if what := changed(now, then, tileFields); len(what) > 0 {
				c.add("%s: %s", c.cardName(k), strings.Join(what, ", "))
			}
		}
	}
	if moved(from, to, "key", "position") {
		c.add("The cards' order")
	}
}

func (c *differ) icons() {
	from, to := c.from.Tables["home_icon"], c.to.Tables["home_icon"]
	a, b := byKey(from, "tile_key", "variant"), byKey(to, "tile_key", "variant")
	done := map[string]bool{}
	for _, k := range keys(to, a, b, "tile_key", "variant") {
		now, then := a[k], b[k]
		r := then
		if r == nil {
			r = now
		}
		card := c.cardName(str(r, "tile_key"))
		if done[card] {
			continue
		}
		switch {
		case now == nil:
			c.add("%s: its uploaded icon comes back", card)
		case then == nil:
			c.add("%s: uploaded icon removed", card)
		case !same(now, then, "$blob:data") || !same(now, then, "type"):
			c.add("%s: uploaded icon", card)
		default:
			continue
		}
		done[card] = true
	}
}

// --- widgets ---

var widgetFields = []field{
	{"tile_key", "card"}, {"slug", "kind"}, {"secrets", "keys"}, {"url", "settings"}, {"insecure", "settings"},
	{"settings", "settings"}, {"fields", "settings"}, {"custom", "settings"}, {"interval_s", "settings"},
	{"list_len", "settings"}, {"borrow_kind", "settings"}, {"borrow_name", "settings"},
}

func (c *differ) widgetName(r store.HomeRow) string {
	slug := str(r, "slug")
	name := slug
	if d, ok := widgets.Get(slug); ok {
		name = d.Name
	}
	return fmt.Sprintf("The %s widget on %s", name, c.cardName(str(r, "tile_key")))
}

func hasKeys(r store.HomeRow) bool {
	s := strings.TrimSpace(str(r, "secrets"))
	return s != "" && s != "{}"
}

func (c *differ) widgetRows() {
	from, to := c.from.Tables["home_widget"], c.to.Tables["home_widget"]
	a, b := byKey(from, "id"), byKey(to, "id")
	for _, k := range keys(to, a, b, "id") {
		now, then := a[k], b[k]
		switch {
		case now == nil:
			if hasKeys(then) {
				c.add("%s: comes back, with its keys", c.widgetName(then))
			} else {
				c.add("%s: comes back", c.widgetName(then))
			}
		case then == nil:
			c.add("%s: removed (added after this version)", c.widgetName(now))
		default:
			if what := changed(now, then, widgetFields); len(what) > 0 {
				c.add("%s: %s", c.widgetName(then), strings.Join(what, ", "))
			}
		}
	}
	// The order of the widgets on each card.
	for _, card := range c.widgetCards() {
		pick := func(rows []store.HomeRow) []store.HomeRow {
			var out []store.HomeRow
			for _, r := range rows {
				if str(r, "tile_key") == card {
					out = append(out, r)
				}
			}
			return out
		}
		if moved(pick(from), pick(to), "id", "position") {
			c.add("The widgets' order on %s", c.cardName(card))
		}
	}
}

func (c *differ) widgetCards() []string {
	var out []string
	for _, rows := range [][]store.HomeRow{c.to.Tables["home_widget"], c.from.Tables["home_widget"]} {
		for _, r := range rows {
			if k := str(r, "tile_key"); !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// --- groups, bookmarks, the info strip ---

var groupFields = []field{
	{"width", "width"}, {"style", "layout"}, {"columns", "columns"}, {"icon", "icon"}, {"tab", "tab"},
	{"hide_header", "heading"}, {"collapsed", "folded"}, {"parent", "section"}, {"own", "kind"},
}

func (c *differ) groups() {
	from, to := c.from.Tables["home_group"], c.to.Tables["home_group"]
	a, b := byKey(from, "name"), byKey(to, "name")
	for _, k := range keys(to, a, b, "name") {
		now, then := a[k], b[k]
		switch {
		case now == nil:
			c.add("Group %s: its look comes back", k)
		case then == nil:
			c.add("Group %s: back to the usual look", k)
		default:
			if what := changed(now, then, groupFields); len(what) > 0 {
				c.add("Group %s: %s", k, strings.Join(what, ", "))
			}
		}
	}
	if moved(from, to, "name", "position") {
		c.add("The groups' order")
	}
}

// layouts names the other layouts (decision 0109) that come back, go, or
// change: their name, what new cards do, page settings, groups or cards.
func (c *differ) layouts() {
	from, to := c.from.Tables["home_layout"], c.to.Tables["home_layout"]
	a, b := byKey(from, "id"), byKey(to, "id")
	inside := func(s store.HomeSnapshot, table, id string) []store.HomeRow {
		var out []store.HomeRow
		for _, r := range s.Tables[table] {
			if str(r, "layout_id") == id {
				out = append(out, r)
			}
		}
		return out
	}
	rowsDiffer := func(x, y []store.HomeRow) bool {
		if len(x) != len(y) {
			return true
		}
		for i := range x {
			for col, v := range x[i] {
				if fmt.Sprint(v) != fmt.Sprint(y[i][col]) {
					return true
				}
			}
		}
		return false
	}
	for _, k := range keys(to, a, b, "id") {
		now, then := a[k], b[k]
		switch {
		case now == nil:
			c.add("Layout %s: comes back", str(then, "name"))
		case then == nil:
			c.add("Layout %s: removed", str(now, "name"))
		default:
			what := changed(now, then, layoutFields)
			if rowsDiffer(inside(c.from, "home_layout_group", k), inside(c.to, "home_layout_group", k)) {
				what = append(what, "groups")
			}
			if rowsDiffer(inside(c.from, "home_layout_tile", k), inside(c.to, "home_layout_tile", k)) {
				what = append(what, "cards")
			}
			if len(what) > 0 {
				c.add("Layout %s: %s", str(then, "name"), strings.Join(what, ", "))
			}
		}
	}
}

var layoutFields = []field{{"name", "name"}, {"new_cards", "new cards"}, {"look", "page settings"}, {"position", "order"}}

var bookmarkFields = []field{
	{"name", "name"}, {"grp", "group"}, {"url", "address"}, {"abbr", "abbreviation"}, {"icon", "icon"},
	{"description", "description"},
}

func (c *differ) bookmarks() {
	from, to := c.from.Tables["home_bookmark"], c.to.Tables["home_bookmark"]
	a, b := byKey(from, "id"), byKey(to, "id")
	for _, k := range keys(to, a, b, "id") {
		now, then := a[k], b[k]
		switch {
		case now == nil:
			c.add("Bookmark %s: comes back", str(then, "name"))
		case then == nil:
			c.add("Bookmark %s: removed (added after this version)", str(now, "name"))
		default:
			if what := changed(now, then, bookmarkFields); len(what) > 0 {
				c.add("Bookmark %s: %s", str(then, "name"), strings.Join(what, ", "))
			}
		}
	}
	if moved(from, to, "id", "position") {
		c.add("The bookmarks' order")
	}
}

func (c *differ) info() {
	from, to := c.from.Tables["home_info"], c.to.Tables["home_info"]
	a, b := byKey(from, "id"), byKey(to, "id")
	for _, k := range keys(to, a, b, "id") {
		now, then := a[k], b[k]
		switch {
		case now == nil:
			c.add("Info strip: the %s comes back", str(then, "kind"))
		case then == nil:
			c.add("Info strip: the %s removed (added after this version)", str(now, "kind"))
		default:
			if what := changed(now, then, []field{{"kind", "kind"}, {"settings", "settings"}, {"widget_id", "widget"}}); len(what) > 0 {
				c.add("Info strip: the %s: %s", str(then, "kind"), strings.Join(what, ", "))
			}
		}
	}
	if moved(from, to, "id", "position") {
		c.add("The info strip's order")
	}
}
