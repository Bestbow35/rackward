// Package homeshare is a Home layout that is safe to post (decision 0110): the
// page settings but the title, the groups and their look, and each recognised
// app's place, span, hidden and pinned, by app (plex, radarr), never by this
// install's keys. Export builds the file from an allow-list of fields; Read
// parses one strictly; Propose lays a file over Home as it is and returns a
// Home as YAML document (homeyaml.Doc) for homeyaml.Check, with what matched,
// what is missing and what stays put. It is pure: the API passes Home
// (homeimport.Existing) and applies the plan after saving a version.
package homeshare

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/homeyaml"
)

// Version is the file's kind and format.
const Version = "layout/1"

// Limits on a file: the size Home as YAML takes, and bounded lists.
const (
	MaxSize   = homeyaml.MaxSize
	MaxGroups = 200
	MaxCards  = 2000
	maxText   = 40
)

// File is a shared layout. Only these fields exist: Read refuses any other.
type File struct {
	Rackward string  `yaml:"rackward"`
	Page     *Page   `yaml:"page,omitempty"`
	Groups   []Group `yaml:"groups"`
}

// Page is the page settings a layout shares: home.Look but the title.
type Page struct {
	Tabs            []string `yaml:"tabs,omitempty"`
	Target          string   `yaml:"target,omitempty"`
	Status          string   `yaml:"status,omitempty"`
	Stats           *bool    `yaml:"stats,omitempty"`
	Live            *bool    `yaml:"live,omitempty"`
	Problems        *bool    `yaml:"problems,omitempty"`
	Pages           *bool    `yaml:"pages,omitempty"`
	ShowAddress     *bool    `yaml:"show_address,omitempty"`
	ShowDevice      *bool    `yaml:"show_device,omitempty"`
	ShowGuest       *bool    `yaml:"show_guest,omitempty"`
	ShowDescription *bool    `yaml:"show_description,omitempty"`
	EqualHeights    *bool    `yaml:"equal_heights,omitempty"`
	FullWidth       *bool    `yaml:"full_width,omitempty"`
	MaxGroupColumns int      `yaml:"max_group_columns,omitempty"`
	BgBlur          *int     `yaml:"bg_blur,omitempty"`
	BgSaturate      *int     `yaml:"bg_saturate,omitempty"`
	BgBrightness    *int     `yaml:"bg_brightness,omitempty"`
	BgOpacity       *int     `yaml:"bg_opacity,omitempty"`
	CardBlur        string   `yaml:"card_blur,omitempty"`
	HeaderStyle     string   `yaml:"header_style,omitempty"`
	QuickLaunch     *bool    `yaml:"quick_launch,omitempty"`
	CardSize        string   `yaml:"card_size,omitempty"`
	BgScope         string   `yaml:"bg_scope,omitempty"`
	SideOpacity     *int     `yaml:"side_opacity,omitempty"`
	CardColor       string   `yaml:"card_color,omitempty"`
	CardOpacity     *int     `yaml:"card_opacity,omitempty"`
	Background      string   `yaml:"background,omitempty"` // a built-in wallpaper's name
}

// Group is a group, in page order; Section is the group it sits in.
type Group struct {
	Name       string `yaml:"name"`
	Section    string `yaml:"section,omitempty"`
	Width      string `yaml:"width,omitempty"`
	Layout     string `yaml:"layout,omitempty"`
	Columns    int    `yaml:"columns,omitempty"`
	Icon       string `yaml:"icon,omitempty"`
	Tab        string `yaml:"tab,omitempty"`
	HideHeader bool   `yaml:"hide_header,omitempty"`
	Folded     bool   `yaml:"folded,omitempty"`
	Cards      []Card `yaml:"cards,omitempty"`
}

// Card is a recognised app's place, in its group's order.
type Card struct {
	App    string `yaml:"app"`
	Span   int    `yaml:"span,omitempty"`
	Hidden bool   `yaml:"hidden,omitempty"`
	Pinned bool   `yaml:"pinned,omitempty"`
}

const header = `A Rackward Home layout, safe to share: page settings (not the title),
groups, and where each recognised app goes. No addresses, names, keys,
links, bookmarks, widgets or notes. To use it in Rackward:
Home → Edit → More → Import a shared layout.`

// shared says a card may go in a file: one Rackward found and recognised.
func shared(t *homeimport.Tile) bool {
	return t != nil && t.App != "" && (t.Kind == "service" || t.Kind == "source")
}

// Export writes the layout of Home as it is (one layout: decision 0109), from
// the allow-list of fields above.
func Export(ex homeimport.Existing) ([]byte, error) {
	f := File{Rackward: Version, Page: pageOf(ex.Look), Groups: []Group{}}
	tiles := map[string]*homeimport.Tile{}
	for i := range ex.Tiles {
		tiles[ex.Tiles[i].Key] = &ex.Tiles[i]
	}
	var walk func(gs []homeyaml.Group, section string)
	walk = func(gs []homeyaml.Group, section string) {
		for _, g := range gs {
			out := Group{Name: g.Name, Section: section, Width: g.Width, Layout: g.Layout, Columns: g.Columns, Icon: g.Icon,
				Tab: g.Tab, HideHeader: g.HideHeader, Folded: g.Folded}
			for _, c := range g.Cards {
				if t := tiles[c.Key]; shared(t) {
					out.Cards = append(out.Cards, Card{App: t.App, Span: c.Span, Hidden: c.Hidden, Pinned: c.Pinned})
				}
			}
			f.Groups = append(f.Groups, out)
			walk(g.Groups, g.Name)
		}
	}
	walk(*homeyaml.Current(ex).Groups, "")
	var buf bytes.Buffer
	for _, l := range strings.Split(header, "\n") {
		buf.WriteString("# " + l + "\n")
	}
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	return buf.Bytes(), enc.Close()
}

func pageOf(l home.Look) *Page {
	b := func(v bool) *bool { return &v }
	n := func(v int) *int { return &v }
	return &Page{Tabs: l.Tabs, Target: l.Target, Status: l.Status, Stats: b(l.Stats), Live: b(l.Live), Problems: b(l.Problems), Pages: b(l.Pages),
		ShowAddress: b(l.ShowAddress), ShowDevice: b(l.ShowDevice), ShowGuest: b(l.ShowGuest),
		ShowDescription: b(l.ShowDescription), EqualHeights: b(l.EqualHeights), FullWidth: b(l.FullWidth),
		MaxGroupColumns: l.MaxGroupColumns, BgBlur: n(l.BgBlur), BgSaturate: n(l.BgSaturate), BgBrightness: n(l.BgBrightness),
		BgOpacity: n(l.BgOpacity), CardBlur: l.CardBlur, HeaderStyle: l.HeaderStyle, QuickLaunch: b(l.QuickLaunch),
		CardSize: l.CardSize, BgScope: l.BgScope, SideOpacity: n(l.SideOpacity), CardColor: l.CardColor,
		CardOpacity: n(l.CardOpacity), Background: l.Wallpaper}
}

// over lays a file's page settings over a look (the title stays).
func (p *Page) over(l home.Look) home.Look {
	set := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	num := func(dst *int, v *int) {
		if v != nil {
			*dst = *v
		}
	}
	if p.Tabs != nil {
		l.Tabs = slices.Clone(p.Tabs)
	}
	l.Target, l.Status = cmp.Or(p.Target, l.Target), cmp.Or(p.Status, l.Status)
	set(&l.Stats, p.Stats)
	set(&l.Live, p.Live)
	set(&l.Problems, p.Problems)
	set(&l.Pages, p.Pages)
	set(&l.ShowAddress, p.ShowAddress)
	set(&l.ShowDevice, p.ShowDevice)
	set(&l.ShowGuest, p.ShowGuest)
	set(&l.ShowDescription, p.ShowDescription)
	set(&l.EqualHeights, p.EqualHeights)
	set(&l.FullWidth, p.FullWidth)
	set(&l.QuickLaunch, p.QuickLaunch)
	if p.MaxGroupColumns != 0 {
		l.MaxGroupColumns = p.MaxGroupColumns
	}
	num(&l.BgBlur, p.BgBlur)
	num(&l.BgSaturate, p.BgSaturate)
	num(&l.BgBrightness, p.BgBrightness)
	num(&l.BgOpacity, p.BgOpacity)
	num(&l.SideOpacity, p.SideOpacity)
	num(&l.CardOpacity, p.CardOpacity)
	// A string left out keeps today's; these say "" for their default, so the file says it.
	l.CardBlur, l.CardSize, l.BgScope = p.CardBlur, p.CardSize, p.BgScope
	l.HeaderStyle = cmp.Or(p.HeaderStyle, l.HeaderStyle)
	l.CardColor, l.Wallpaper = p.CardColor, p.Background
	return l
}

var appName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)

// Read parses a shared layout strictly: one document, only the fields above,
// at most MaxSize, bounded lists. What the values mean is checked later, by
// homeyaml.Check, as for any document.
func Read(data []byte) (*File, error) {
	if len(data) > MaxSize {
		return nil, homeyaml.Problem{Text: "the file is larger than 1 MiB"}
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, homeyaml.Problem{Text: "the file is empty"}
		}
		return nil, homeyaml.Problem{Text: "not a shared layout: " + strings.TrimPrefix(err.Error(), "yaml: ")}
	}
	var more any
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return nil, homeyaml.Problem{Text: "a shared layout is one document"}
	}
	if f.Rackward != Version {
		return nil, homeyaml.Problem{Text: fmt.Sprintf("not a shared layout: it starts with rackward: %s", Version)}
	}
	if len(f.Groups) > MaxGroups {
		return nil, homeyaml.Problem{Text: fmt.Sprintf("more than %d groups", MaxGroups)}
	}
	cards := 0
	for _, g := range f.Groups {
		if g.Name == "" || len([]rune(g.Name)) > maxText || len([]rune(g.Section)) > maxText {
			return nil, homeyaml.Problem{Text: fmt.Sprintf("a group's name is 1 to %d characters", maxText)}
		}
		cards += len(g.Cards)
		for _, c := range g.Cards {
			if !appName.MatchString(c.App) {
				return nil, homeyaml.Problem{Text: fmt.Sprintf("%q isn't an app's name (like plex or radarr)", c.App)}
			}
		}
	}
	if cards > MaxCards {
		return nil, homeyaml.Problem{Text: fmt.Sprintf("more than %d cards", MaxCards)}
	}
	if f.Page != nil && len(f.Page.Tabs) > 50 {
		return nil, homeyaml.Problem{Text: "more than 50 tabs"}
	}
	return &f, nil
}

// Report is what importing a file does to the cards, in words.
type Report struct {
	Matched []string `json:"matched"` // "Plex → Media"
	Missing []string `json:"missing"` // apps in the file this Home doesn't have
	Staying []string `json:"staying"` // shown cards the file doesn't name: they stay where they are
}

// Propose lays a file over Home as it is: its page settings (the title
// stays), its groups in its order (Home's other groups after them, as they
// are, with their bookmarks), and each of its apps matched to a card of that
// app here, in page order. Cards it doesn't name stay in their groups.
func Propose(f *File, ex homeimport.Existing) (*homeyaml.Doc, Report) {
	rep := Report{Matched: []string{}, Missing: []string{}, Staying: []string{}}
	doc := homeyaml.Current(ex)
	doc.Info = nil
	if f.Page != nil {
		doc.Page = &homeyaml.Page{Look: f.Page.over(ex.Look)}
	} else {
		doc.Page = nil
	}
	tiles := map[string]*homeimport.Tile{}
	for i := range ex.Tiles {
		tiles[ex.Tiles[i].Key] = &ex.Tiles[i]
	}

	// Home's groups, flat, with the section each sits in; and its cards of each app, in page order.
	type flat struct {
		g       homeyaml.Group
		section string
	}
	var have []flat
	var walk func(gs []homeyaml.Group, section string)
	walk = func(gs []homeyaml.Group, section string) {
		for _, g := range gs {
			kids := g.Groups
			g.Groups = nil
			have = append(have, flat{g, section})
			walk(kids, g.Name)
		}
	}
	walk(*doc.Groups, "")
	byApp := map[string][]string{} // app → card keys, page order
	for _, h := range have {
		for _, c := range h.g.Cards {
			if t := tiles[c.Key]; shared(t) {
				byApp[t.App] = append(byApp[t.App], c.Key)
			}
		}
	}

	// Match the file's cards.
	moved := map[string]Card{}    // key → its place in the file
	target := map[string]string{} // key → the file's group
	var fileOrder []string        // matched keys, in the file's order
	for _, g := range f.Groups {
		for _, c := range g.Cards {
			keys := byApp[c.App]
			if len(keys) == 0 {
				name := c.App
				if a := home.AppBySlug(c.App); a != nil {
					name = a.Name
				}
				rep.Missing = append(rep.Missing, name)
				continue
			}
			k := keys[0]
			byApp[c.App] = keys[1:]
			moved[k], target[k] = c, g.Name
			fileOrder = append(fileOrder, k)
			rep.Matched = append(rep.Matched, fmt.Sprintf("%s → %s", cardName(tiles[k]), g.Name))
		}
	}

	// The groups: the file's, then Home's others. A group keeps its bookmarks and the cards that stay in it.
	cardOf := map[string]homeyaml.Card{}
	for _, h := range have {
		for _, c := range h.g.Cards {
			cardOf[c.Key] = c
		}
	}
	index := map[string]int{}
	var out []flat
	put := func(fl flat) {
		key := strings.ToLower(fl.g.Name)
		if i, ok := index[key]; ok {
			out[i] = fl
			return
		}
		index[key] = len(out)
		out = append(out, fl)
	}
	existing := map[string]homeyaml.Group{}
	for _, h := range have {
		existing[strings.ToLower(h.g.Name)] = h.g
	}
	for _, g := range f.Groups {
		ng := existing[strings.ToLower(g.Name)]
		ng.Name, ng.Width, ng.Layout, ng.Columns, ng.Icon = g.Name, g.Width, g.Layout, g.Columns, g.Icon
		ng.Tab, ng.HideHeader, ng.Folded = g.Tab, g.HideHeader, g.Folded
		var mine []homeyaml.Card // the file's cards for it, in the file's order
		for _, k := range fileOrder {
			if strings.EqualFold(target[k], g.Name) {
				c, m := cardOf[k], moved[k]
				c.Span, c.Hidden, c.Pinned = m.Span, m.Hidden, m.Pinned
				mine = append(mine, c)
			}
		}
		// The cards that stay keep their places; the file's take the places of the ones it moves, then the end.
		var cards []homeyaml.Card
		for _, c := range ng.Cards {
			if _, gone := moved[c.Key]; !gone {
				cards = append(cards, c)
			} else if strings.EqualFold(target[c.Key], g.Name) && len(mine) > 0 {
				cards, mine = append(cards, mine[0]), mine[1:]
			}
		}
		ng.Cards = append(cards, mine...)
		put(flat{ng, g.Section})
	}
	for _, h := range have {
		if _, ok := index[strings.ToLower(h.g.Name)]; ok {
			continue
		}
		g := h.g
		g.Cards = slices.DeleteFunc(slices.Clone(g.Cards), func(c homeyaml.Card) bool { _, gone := moved[c.Key]; return gone })
		put(flat{g, h.section})
	}
	for _, h := range have {
		for _, c := range h.g.Cards {
			if _, gone := moved[c.Key]; !gone && !c.Hidden {
				rep.Staying = append(rep.Staying, cardName(tiles[c.Key]))
			}
		}
	}

	// Nest them again, one level: a group sits in its section when that one is on the page.
	top := map[string]bool{}
	for _, fl := range out {
		if fl.section == "" {
			top[strings.ToLower(fl.g.Name)] = true
		}
	}
	var groups []homeyaml.Group
	at := map[string]int{}
	for _, fl := range out {
		if fl.section == "" || !top[strings.ToLower(fl.section)] {
			at[strings.ToLower(fl.g.Name)] = len(groups)
			groups = append(groups, fl.g)
		}
	}
	for _, fl := range out {
		if fl.section != "" && top[strings.ToLower(fl.section)] {
			i := at[strings.ToLower(fl.section)]
			groups[i].Groups = append(groups[i].Groups, fl.g)
		}
	}
	doc.Groups = &groups
	return doc, rep
}

func cardName(t *homeimport.Tile) string {
	if t == nil {
		return "a card"
	}
	return cmp.Or(t.Name, t.AppName, t.App)
}
