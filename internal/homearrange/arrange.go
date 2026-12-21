// Package homearrange proposes a layout for Home (decision 0106): "Arrange
// Home for me". It is pure and deterministic: from Home as it is
// (homeimport.Existing) and the widgets the page suggests (allSuggested in
// web/src/HomeWidgets.tsx: cards whose app a source or media app can read,
// borrowing its login), it builds a Home as YAML document (homeyaml.Doc). The
// API checks that document with homeyaml.Check, so the proposal is shown as
// the same list of changes as any YAML document, and applies it with
// homeyaml.Apply after saving a version (decision 0105).
//
// What it changes: each group's width, layout and columns so rows fill; the
// order of the cards in a group (cards with widgets first); a wide card for a
// widget with many figures; the suggested widgets; and it hides likely
// duplicates, each with its reason. What it never changes: a card's name,
// icon, colour, description, address or group, the groups' order, bookmarks,
// the info strip and the page settings. It never hides a recognised app, a
// link, a card made for widgets, a pinned card or one the user chose to show.
package homearrange

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/homeyaml"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// Suggestion is a widget the page suggests for a card: its kind and the
// source or media app whose login it borrows (no key is typed).
type Suggestion struct {
	Tile     string             `json:"tile"`
	Slug     string             `json:"slug"`
	Borrow   *widgets.BorrowRef `json:"borrow"`
	Settings map[string]string  `json:"settings,omitempty"` // the kind's defaults
	Insecure bool               `json:"insecure,omitempty"`
}

// Proposal is the document to check and apply, and why it hides and adds
// what it does, in words.
type Proposal struct {
	Doc     *homeyaml.Doc
	Reasons []string
}

// WideFigures is how many figures make a widget's card two columns wide: a
// card one column wide holds three figures in a row at 1280 px.
const WideFigures = 4

// Arrange proposes a layout for Home.
func Arrange(ex homeimport.Existing, suggested []Suggestion) Proposal {
	doc := homeyaml.Current(ex)
	doc.Page, doc.Info = nil, nil // left as they are
	a := &arranger{ex: ex, tiles: map[string]*homeimport.Tile{}, apps: map[string][]string{}}
	for i := range ex.Tiles {
		t := &ex.Tiles[i]
		a.tiles[t.Key] = t
		if t.App != "" && t.DeviceID != "" && !t.Hidden {
			name := cmp.Or(t.AppName, t.App)
			if !slices.Contains(a.apps[t.DeviceID], name) {
				a.apps[t.DeviceID] = append(a.apps[t.DeviceID], name)
			}
		}
	}
	for _, list := range a.apps {
		sort.Strings(list)
	}
	byTile := map[string]Suggestion{}
	for _, s := range suggested {
		if _, seen := byTile[s.Tile]; !seen {
			byTile[s.Tile] = s
		}
	}
	groups := *doc.Groups
	for i := range groups {
		a.group(&groups[i], byTile)
	}
	a.pack(groups, false)
	return Proposal{Doc: doc, Reasons: a.reasons}
}

type arranger struct {
	ex      homeimport.Existing
	tiles   map[string]*homeimport.Tile
	apps    map[string][]string // device → the recognised apps on it
	reasons []string
}

// group arranges one group's cards, then the groups inside it.
func (a *arranger) group(g *homeyaml.Group, suggested map[string]Suggestion) {
	for i := range g.Cards {
		c := &g.Cards[i]
		a.duplicate(c)
		a.widget(c, suggested)
		a.wide(c)
	}
	// Cards with widgets first, wide ones before the others: a row starts with
	// them and cards one column wide fill what is left, at any number of
	// columns (a wide card after them would leave a hole at the row's end).
	// The rest keep their order.
	rank := func(c homeyaml.Card) int {
		switch {
		case c.Hidden || !hasWidgets(c):
			return 2
		case c.Span > 1:
			return 0
		}
		return 1
	}
	slices.SortStableFunc(g.Cards, func(x, y homeyaml.Card) int { return rank(x) - rank(y) })
	for i := range g.Groups {
		a.group(&g.Groups[i], suggested)
	}
	a.pack(g.Groups, true)
}

func hasWidgets(c homeyaml.Card) bool { return c.Widgets != nil && len(*c.Widgets) > 0 }

// wideColumns is the columns of a full-row group with a wide card: even, so
// wide cards first fill whole rows (seen on a real Home: 5 columns at 1920 px
// left a hole after two wide cards).
const wideColumns = 4

// hasWide says a group shows a card more than one column wide.
func hasWide(g homeyaml.Group) bool {
	return slices.ContainsFunc(g.Cards, func(c homeyaml.Card) bool { return !c.Hidden && c.Span > 1 })
}

// duplicate hides a card that is likely a second way into an app already on
// Home: a port Rackward found without recognising its app, on a device that
// has a recognised one.
func (a *arranger) duplicate(c *homeyaml.Card) {
	t := a.tiles[c.Key]
	switch {
	case t == nil, c.Hidden, c.Pinned, hasWidgets(*c):
		return
	case t.Kind != "service" || t.App != "" || t.DeviceID == "":
		return // a recognised app, a source, a link or a card of its own
	case t.Stored != nil && t.Stored.Hidden != nil && !*t.Stored.Hidden:
		return // the user chose to show it
	}
	apps := a.apps[t.DeviceID]
	if len(apps) == 0 {
		return
	}
	c.Hidden = true
	where := cmp.Or(t.DeviceName, "its device")
	port := ""
	if _, p, ok := strings.Cut(t.Address, ":"); ok && p != "" {
		port = "port " + p + " "
	}
	a.reasons = append(a.reasons, fmt.Sprintf("Hide %s: %son %s, which already has %s. Show it again from Hidden cards.",
		c.Name, port, where, joinNames(apps)))
}

func joinNames(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	}
	return strings.Join(list[:len(list)-1], ", ") + " and " + list[len(list)-1]
}

// widget adds the widget the page suggests for a card without one.
func (a *arranger) widget(c *homeyaml.Card, suggested map[string]Suggestion) {
	s, ok := suggested[c.Key]
	if !ok || c.Hidden || hasWidgets(*c) || s.Borrow == nil || (s.Borrow.From != "source" && s.Borrow.From != "media") || s.Borrow.Name == "" {
		return // only where a source or media app lends the login (decision 0079)
	}
	d, ok := widgets.Get(s.Slug)
	if !ok {
		return
	}
	w := homeyaml.Widget{Kind: s.Slug, Borrow: s.Borrow.From + "/" + s.Borrow.Name, Insecure: s.Insecure}
	if len(s.Settings) > 0 {
		w.Settings = s.Settings
	}
	list := []homeyaml.Widget{w}
	c.Widgets = &list
	a.reasons = append(a.reasons, fmt.Sprintf("Add a %s widget to %s: it uses the login %s already has, no key to type.",
		d.Name, c.Name, s.Borrow.Name))
}

// figures is how many figures a widget shows: its own choice, else its kind's defaults.
func figures(w homeyaml.Widget) int {
	if len(w.Fields) > 0 {
		return len(w.Fields)
	}
	if d, ok := widgets.Get(w.Kind); ok {
		return len(d.DefaultFields())
	}
	return 0
}

// wide gives a card two columns when a widget on it shows many figures, unless
// the user set its width.
func (a *arranger) wide(c *homeyaml.Card) {
	if c.Hidden || !hasWidgets(*c) || c.Span > 1 {
		return
	}
	if t := a.tiles[c.Key]; t != nil && t.Stored != nil && t.Stored.Span > 1 {
		return
	}
	most := 0
	for _, w := range *c.Widgets {
		most = max(most, figures(w))
	}
	if most >= WideFigures {
		c.Span = 2
	}
}

// units is how many card columns a group's shown cards take; a group of only
// bookmarks takes one.
func units(g homeyaml.Group) int {
	n := 0
	for _, c := range g.Cards {
		if !c.Hidden {
			n += max(1, c.Span)
		}
	}
	if n == 0 && len(g.Bookmarks) > 0 {
		n = 1
	}
	return n
}

// pack gives groups widths that fill their rows. A group of four or more
// cards (or a section) takes the whole row, its cards as many as fit (a fixed
// number of columns suits one screen width only), or wideColumns when it has a
// wide card. Up to four smaller groups
// share a row by their size, their cards side by side where they fit. A tab
// change starts a new row (groups on other tabs aren't drawn together).
func (a *arranger) pack(groups []homeyaml.Group, inner bool) {
	var run []*homeyaml.Group
	flush := func() {
		share(run)
		run = nil
	}
	for i := range groups {
		g := &groups[i]
		n := units(*g)
		if len(run) > 0 && run[0].Tab != g.Tab {
			flush()
		}
		switch {
		case len(g.Groups) > 0 && !inner: // a section: the whole row, its groups inside packed the same way
			flush()
			g.Width = "full"
			if hasWide(*g) { // its own cards, as a full-row group's
				g.Layout, g.Columns = "row", wideColumns
			}
		case n == 0:
			// nothing shown: left as it is
		case n >= 4:
			flush()
			g.Width, g.Layout, g.Columns = "full", "row", 0
			if hasWide(*g) {
				// As many as fit can be odd (5 at 1920 px): a wide card after
				// two others then leaves a hole. An even number never does
				// with wide cards first; 4 suits 1280 px too, and a phone
				// lays cards its own way.
				g.Columns = wideColumns
			}
		default:
			run = append(run, g)
			if len(run) == 4 {
				flush()
			}
		}
	}
	flush()
}

// splits are the ways a row of twelfths is shared by 2, 3 or 4 groups, using
// the widths a group can take.
var splits = map[int][][]int{
	1: {{12}},
	2: {{6, 6}, {4, 8}, {8, 4}, {3, 9}, {9, 3}},
	3: {{4, 4, 4}, {6, 3, 3}, {3, 6, 3}, {3, 3, 6}},
	4: {{3, 3, 3, 3}},
}

var names = map[int]string{3: "1/4", 4: "1/3", 6: "1/2", 8: "2/3", 9: "3/4", 12: "full"}

// share sets a row of small groups' widths by their sizes (the split closest
// to each one's share of the cards, the first on a tie) and lays each one's
// cards side by side when they fit, else stacked.
func share(run []*homeyaml.Group) {
	if len(run) == 0 {
		return
	}
	total := 0
	for _, g := range run {
		total += units(*g)
	}
	best, err := splits[len(run)][0], math.Inf(1)
	for _, s := range splits[len(run)] {
		e := 0.0
		for i, g := range run {
			e += math.Abs(float64(s[i])/12 - float64(units(*g))/float64(total))
		}
		if e < err-1e-9 {
			best, err = s, e
		}
	}
	for i, g := range run {
		n := units(*g)
		g.Width = names[best[i]]
		switch {
		case len(run) == 1: // alone in its row: cards at their own width
			g.Layout, g.Columns = "row", 0
		case best[i] >= 3*n: // a quarter of the row per card: room for them side by side
			g.Layout, g.Columns = "row", n
		default:
			g.Layout, g.Columns = "column", 0
		}
	}
}
