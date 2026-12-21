// Package homeimport reads a Homepage (gethomepage/homepage) configuration
// into Rackward's Home, and writes Home back out in Homepage's format (M36,
// decisions 0065, 0072). It knows Homepage's four files: services.yaml,
// bookmarks.yaml, widgets.yaml (the info strip) and settings.yaml.
//
// Plan reads the files and says what an import would do: the groups, the
// cards (matched to the cards Rackward discovered by host and port), their
// widgets, the bookmarks, the info strip and the page's look, plus every
// option it doesn't know, every {{HOMEPAGE_VAR_*}} it needs a value for, and
// every change that would replace a choice already made (a Conflict). Apply
// carries a plan out; it replaces a choice only when its conflict is listed.
// A plan never carries a secret back to the page: keys go only into the
// widgets Apply adds, which seal them.
package homeimport

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/icons"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// Files are Homepage's configuration files, as pasted or uploaded.
type Files struct {
	Services  string `json:"services"`
	Bookmarks string `json:"bookmarks"`
	Widgets   string `json:"widgets"`
	Settings  string `json:"settings"`
}

// Var is a placeholder the files use: {{HOMEPAGE_VAR_NAME}} (a value) or
// {{HOMEPAGE_FILE_NAME}} (a file's contents, pasted).
type Var struct {
	Name string `json:"name"`
	File bool   `json:"file"`
	Set  bool   `json:"set"`
}

// Tile is a card Rackward has now, for matching and conflicts.
type Tile struct {
	home.Tile
	// Stored is the user's stored choices for it (nil = none).
	Stored *store.HomeTile
}

// Existing is what Home holds now.
type Existing struct {
	Tiles     []Tile
	Widgets   []widgets.Config
	Lendables []widgets.Lendable
	Groups    []store.HomeGroup
	Bookmarks []store.HomeBookmark
	Info      []store.HomeInfo
	Look      home.Look
	// LookSet: the look was changed from the default before.
	LookSet bool
	// Internet: widgets that call internet services are allowed.
	Internet bool
	// Layout is the layout this is, "" for the main one (decision 0109): Home
	// as YAML's document for it names it, and a link it leaves out is hidden
	// there, not removed.
	Layout string
}

// Plan is what an import would do.
type Plan struct {
	Vars      []Var       `json:"vars"`
	Groups    []Group     `json:"groups"`
	Bookmarks []BookGroup `json:"bookmarks"`
	Info      []Info      `json:"info"`
	Look      *home.Look  `json:"look,omitempty"`
	Changes   []string    `json:"look_changes"`
	Unknown   []string    `json:"unknown"`
	Conflicts []Conflict  `json:"conflicts"`
	Problems  []string    `json:"problems"`
	Counts    Counts      `json:"counts"`
	order     []string    // every group in Homepage's order (layout first)
	look      home.Look   // the look after import (Look is nil when settings.yaml changes nothing)
	lookKeys  []string    // the look's fields the import sets
}

// Counts sums up a plan.
type Counts struct {
	Groups    int `json:"groups"`
	Matched   int `json:"matched"`
	Links     int `json:"links"`
	Skipped   int `json:"skipped"`
	Widgets   int `json:"widgets"`
	Bookmarks int `json:"bookmarks"`
	Info      int `json:"info"`
}

// Group is one group of cards, with its layout.
type Group struct {
	Name   string  `json:"name"`
	Layout *Layout `json:"layout,omitempty"`
	Cards  []Card  `json:"cards"`
	// Parent is the group it's nested in (decision 0082); a group nested
	// deeper goes in its top group, as Rackward's sections are one level.
	Parent string `json:"parent,omitempty"`
}

// Layout is a group's settings from settings.yaml's layout.
type Layout struct {
	Style      string `json:"style"`
	Columns    int    `json:"columns"`
	Icon       string `json:"icon,omitempty"`
	Tab        string `json:"tab,omitempty"`
	Collapsed  bool   `json:"collapsed,omitempty"`
	HideHeader bool   `json:"hide_header,omitempty"`
}

// Card is one Homepage service.
type Card struct {
	Name        string `json:"name"`
	Group       string `json:"group"`
	Href        string `json:"href,omitempty"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"` // a bundled icon's name
	// Action: "update" (a card Rackward found: Match), "link" (a new link)
	// or "skip" (Why).
	Action    string   `json:"action"`
	Match     string   `json:"match,omitempty"`
	MatchName string   `json:"match_name,omitempty"`
	MatchBy   string   `json:"match_by,omitempty"` // "address" | "container" | "link"
	Why       string   `json:"why,omitempty"`
	Widgets   []Widget `json:"widgets"`
}

// Widget is a widget an import would add.
type Widget struct {
	Type string `json:"type"` // Homepage's
	Slug string `json:"slug,omitempty"`
	Name string `json:"name,omitempty"`
	// Keys: the secret inputs the files give a value for (never the values).
	Keys []string `json:"keys,omitempty"`
	// Missing: secret inputs it needs that the files don't give: typed in afterwards.
	Missing []string `json:"missing,omitempty"`
	Borrow  string   `json:"borrow,omitempty"` // a source or media app it uses instead of a key
	Unknown []string `json:"unknown,omitempty"`
	Problem string   `json:"problem,omitempty"` // it can't be added (why)
	cfg     widgets.Config
}

// Info is one item of the info strip.
type Info struct {
	Type     string            `json:"type"` // Homepage's
	Kind     string            `json:"kind"` // greeting | datetime | logo | search | widget
	Settings map[string]string `json:"settings"`
	Widget   *Widget           `json:"widget,omitempty"`
	Problem  string            `json:"problem,omitempty"`
}

// BookGroup is one group of bookmarks.
type BookGroup struct {
	Name  string     `json:"name"`
	Items []Bookmark `json:"items"`
}

// Bookmark is one bookmark.
type Bookmark struct {
	store.HomeBookmark
	Why string `json:"why,omitempty"` // skipped
}

// Conflict is a change that would replace a choice already made. Apply makes
// it only when its ID is in Options.Overwrite.
type Conflict struct {
	ID      string `json:"id"`
	What    string `json:"what"`
	Current string `json:"current"`
	New     string `json:"new"`
}

// Options are what the user chose in the preview.
type Options struct {
	Vars      map[string]string `json:"vars"`
	Overwrite []string          `json:"overwrite"`
	// HideOthers hides the discovered cards the import doesn't name.
	HideOthers bool `json:"hide_others"`
}

// Make reads the files into a plan against what Home holds now.
func Make(f Files, vals map[string]string, ex Existing) *Plan {
	p := &Plan{Groups: []Group{}, Bookmarks: []BookGroup{}, Info: []Info{}, Changes: []string{}, Unknown: []string{},
		Conflicts: []Conflict{}, Problems: []string{}, Vars: []Var{}}
	seen := map[string]bool{}
	docs := map[string]*yaml.Node{}
	for _, file := range []struct{ name, text string }{{"services.yaml", f.Services}, {"bookmarks.yaml", f.Bookmarks},
		{"widgets.yaml", f.Widgets}, {"settings.yaml", f.Settings}} {
		n, err := parse(file.name, file.text)
		if err != nil {
			p.Problems = append(p.Problems, err.Error())
			continue
		}
		substitute(n, vals, seen)
		docs[file.name] = n
	}
	for name, file := range seen {
		p.Vars = append(p.Vars, Var{Name: name, File: file, Set: vals[name] != ""})
	}
	sort.Slice(p.Vars, func(i, j int) bool { return p.Vars[i].Name < p.Vars[j].Name })

	set := docs["settings.yaml"]
	providers := map[string]string{}
	for _, e := range pairs(field(set, "providers")) {
		if s := text(e.v); s != "" && !unresolved(s) {
			providers[e.k] = s
		}
	}
	layouts, layoutOrder := p.layouts(field(set, "layout"))
	p.services(docs["services.yaml"], layouts, ex, providers)
	p.bookmarks(docs["bookmarks.yaml"], ex)
	p.infoStrip(docs["widgets.yaml"], ex, providers)
	p.settings(set, ex, layoutOrder, layouts)
	// Groups in Homepage's order: the layout's, then the files'.
	for _, g := range layoutOrder {
		p.addOrder(g)
	}
	for _, g := range p.Groups {
		p.addOrder(g.Name)
	}
	for _, g := range p.Bookmarks {
		p.addOrder(g.Name)
	}
	// Bookmark groups and groups only in the layout keep their layout.
	for _, name := range layoutOrder {
		if !slices.ContainsFunc(p.Groups, func(g Group) bool { return g.Name == name }) {
			p.Groups = append(p.Groups, Group{Name: name, Layout: layouts[name], Cards: []Card{}})
		}
	}
	p.conflicts(ex)
	p.count()
	return p
}

func (p *Plan) addOrder(name string) {
	if !slices.Contains(p.order, name) {
		p.order = append(p.order, name)
	}
}

func (p *Plan) unknown(format string, a ...any) {
	p.Unknown = append(p.Unknown, fmt.Sprintf(format, a...))
}

// field is a mapping's value for a key (nil when absent).
func field(n *yaml.Node, key string) *yaml.Node {
	for _, e := range pairs(n) {
		if e.k == key {
			return e.v
		}
	}
	return nil
}

// layouts reads settings.yaml's layout (a mapping, or a list of one-key
// mappings), nested groups included, in order.
func (p *Plan) layouts(n *yaml.Node) (map[string]*Layout, []string) {
	out := map[string]*Layout{}
	var order []string
	var walk func(n *yaml.Node, depth int)
	add := func(name string, v *yaml.Node, depth int) {
		l := &Layout{Style: "column"} // Homepage's groups are columns unless style: row
		for _, e := range pairs(v) {
			switch e.k {
			case "style":
				if text(e.v) == "row" {
					l.Style = "row"
				}
			case "columns":
				if c, ok := intOf(e.v); ok && c >= 0 {
					l.Columns = min(c, 8)
				}
			case "icon":
				if ic, ok := bundledIcon(text(e.v)); ok {
					l.Icon = ic
				} else if text(e.v) != "" {
					p.unknown("settings.yaml: layout %s: icon %q isn't a bundled icon", name, text(e.v))
				}
			case "tab":
				l.Tab = text(e.v)
			case "initiallyCollapsed":
				l.Collapsed, _ = boolOf(e.v)
			case "header":
				if b, ok := boolOf(e.v); ok {
					l.HideHeader = !b
				}
			default:
				if e.v != nil && (e.v.Kind == yaml.MappingNode) {
					walk(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: e.k}, e.v}}, depth+1)
					continue
				}
				p.unknown("settings.yaml: layout %s: %s", name, e.k)
			}
		}
		if _, dup := out[name]; !dup {
			order = append(order, name)
		}
		out[name] = l
	}
	walk = func(n *yaml.Node, depth int) {
		if depth > 4 {
			return
		}
		if n != nil && n.Kind == yaml.SequenceNode {
			for _, it := range items(n) {
				if k, v, ok := single(it); ok {
					add(k, v, depth)
				}
			}
			return
		}
		for _, e := range pairs(n) {
			add(e.k, e.v, depth)
		}
	}
	walk(n, 0)
	return out, order
}

// services reads services.yaml: groups (a nested group sits inside its top
// group, decision 0082) of services.
func (p *Plan) services(n *yaml.Node, layouts map[string]*Layout, ex Existing, providers map[string]string) {
	used := map[string]bool{} // tiles already matched
	var group func(name, top string, list *yaml.Node, depth int)
	group = func(name, top string, list *yaml.Node, depth int) {
		if len([]rune(name)) > 40 {
			p.Problems = append(p.Problems, fmt.Sprintf("services.yaml: group %q is longer than 40 characters: skipped", name))
			return
		}
		// A group comes before the groups nested in it.
		at := len(p.Groups)
		p.Groups = append(p.Groups, Group{Name: name, Layout: layouts[name], Cards: []Card{}, Parent: top})
		inner := cmp.Or(top, name)
		cards := []Card{}
		for _, it := range items(list) {
			sname, v, ok := single(it)
			if !ok {
				continue
			}
			if v != nil && v.Kind == yaml.SequenceNode { // a nested group
				if depth < 4 {
					if depth > 0 {
						p.unknown("services.yaml: %s / %s is nested two deep: it goes inside %s", name, sname, inner)
					}
					group(sname, inner, v, depth+1)
				}
				continue
			}
			cards = append(cards, p.card(name, sname, v, ex, used, providers))
		}
		p.Groups[at].Cards = cards
	}
	for _, it := range items(n) {
		if name, v, ok := single(it); ok {
			group(name, "", v, 0)
		}
	}
	if n != nil && n.Kind != yaml.SequenceNode {
		p.Problems = append(p.Problems, "services.yaml: expected a list of groups")
	}
}

// card reads one service, and matches it to a card Rackward has.
func (p *Plan) card(groupName, name string, v *yaml.Node, ex Existing, used map[string]bool, providers map[string]string) Card {
	c := Card{Name: name, Group: groupName, Widgets: []Widget{}}
	where := "services.yaml: " + groupName + " / " + name
	var urls []string
	container := ""
	var wnodes []*yaml.Node
	for _, e := range pairs(v) {
		switch e.k {
		case "href":
			c.Href = text(e.v)
			urls = append(urls, c.Href)
		case "description":
			c.Description = truncate(text(e.v), 200)
		case "icon":
			if ic, ok := bundledIcon(text(e.v)); ok {
				c.Icon = ic
			} else if text(e.v) != "" {
				p.unknown("%s: icon %q isn't a bundled icon (pick or upload one in Rackward)", where, text(e.v))
			}
		case "widget":
			wnodes = append(wnodes, e.v)
		case "widgets":
			wnodes = append(wnodes, items(e.v)...)
		case "ping", "siteMonitor":
			urls = append(urls, text(e.v))
			p.unknown("%s: %s (Rackward checks every app it finds itself)", where, e.k)
		case "container":
			container = text(e.v)
		case "server":
			p.unknown("%s: server (Rackward reads Docker hosts as sources)", where)
		case "weight", "id":
		default:
			p.unknown("%s: %s", where, e.k)
		}
	}
	for _, wn := range wnodes {
		if u := text(field(wn, "url")); u != "" {
			urls = append(urls, u)
		}
	}
	// Match: the address (host and port), then a link with the same address,
	// then the container's name.
	if t := matchTile(ex.Tiles, urls, container, used); t != nil {
		used[t.Key] = true
		c.Action, c.Match, c.MatchName = "update", t.Key, t.Name
		c.MatchBy = "address"
		if t.Kind == "link" {
			c.MatchBy = "link"
		} else if container != "" && strings.EqualFold(t.DeviceName, container) && !anyHostMatch(t, urls) {
			c.MatchBy = "container"
		}
	} else {
		href := c.Href
		if !webURL(href) {
			for _, u := range urls {
				if webURL(u) {
					href = u
					break
				}
			}
		}
		switch {
		case unresolved(href):
			c.Action, c.Why = "skip", "its address uses a placeholder: give its value"
		case !webURL(href):
			c.Action, c.Why = "skip", "no card Rackward found matches it, and it has no http(s) address for a link"
		default:
			c.Action, c.Href = "link", href
		}
	}
	tile := c.Match
	for _, wn := range wnodes {
		w := p.serviceWidget(where, wn, ex, providers)
		w.cfg.Tile = tile
		c.Widgets = append(c.Widgets, w)
		if c.Action == "skip" && c.Href == "" && len(urls) == 0 && w.Problem == "" {
			c.Action, c.Why = "link", "" // a card that only holds widgets, like a calendar (decision 0101)
		}
	}
	return c
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// webURL: an http(s) address.
func webURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !unresolved(s)
}

// hostPort is an address's lowercased host and port (the scheme's default
// when none is given); "" when it has none.
func hostPort(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" {
		if h, p, err := net.SplitHostPort(strings.TrimSpace(s)); err == nil { // a tile's host:port
			return strings.ToLower(h) + ":" + p
		}
		return ""
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	if port == "" {
		return ""
	}
	return strings.ToLower(u.Hostname()) + ":" + port
}

// tileAddrs are every address a card opens on.
func tileAddrs(t *Tile) []string {
	var out []string
	for _, s := range append([]string{t.URL, t.Domain, t.Address}, alsoURLs(t)...) {
		if hp := hostPort(s); hp != "" {
			out = append(out, hp)
		}
	}
	return out
}

func alsoURLs(t *Tile) []string {
	var out []string
	for _, a := range t.Also {
		out = append(out, a.URL)
	}
	return out
}

func anyHostMatch(t *Tile, urls []string) bool {
	addrs := tileAddrs(t)
	for _, u := range urls {
		if hp := hostPort(u); hp != "" && slices.Contains(addrs, hp) {
			return true
		}
	}
	return false
}

// matchTile finds the card a service is: by host and port first, then by
// its container's name. A card is matched once.
func matchTile(tiles []Tile, urls []string, container string, used map[string]bool) *Tile {
	for i := range tiles {
		t := &tiles[i]
		if !used[t.Key] && anyHostMatch(t, urls) {
			return t
		}
	}
	if container == "" {
		return nil
	}
	for i := range tiles {
		t := &tiles[i]
		if !used[t.Key] && t.Kind == "service" && strings.EqualFold(t.DeviceName, container) {
			return t
		}
	}
	return nil
}

// bundledIcon maps Homepage's icon setting to a bundled icon: a
// dashboard-icons name ("sonarr.png", "sonarr") is one; prefixed packs
// (mdi-, si-, sh-) and addresses are not.
func bundledIcon(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || strings.Contains(s, "/") || strings.HasPrefix(s, "mdi-") || strings.HasPrefix(s, "si-") ||
		strings.HasPrefix(s, "sh-") {
		return "", false
	}
	for _, ext := range []string{".png", ".svg", ".webp"} {
		s = strings.TrimSuffix(s, ext)
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "-light"), "-dark")
	if ic, ok := icons.ForApp(s); ok {
		return ic.App, true
	}
	for _, ic := range icons.Search(s, 20) {
		if ic.Name == s || ic.App == s || slices.Contains(ic.Aliases, s) {
			return ic.App, true
		}
	}
	return "", false
}

// bookmarks reads bookmarks.yaml: groups of {name: [{abbr, href, icon, description}]}.
func (p *Plan) bookmarks(n *yaml.Node, ex Existing) {
	for _, it := range items(n) {
		gname, list, ok := single(it)
		if !ok {
			continue
		}
		g := BookGroup{Name: gname, Items: []Bookmark{}}
		for _, bi := range items(list) {
			name, v, ok := single(bi)
			if !ok {
				continue
			}
			b := Bookmark{HomeBookmark: store.HomeBookmark{Group: gname, Name: name}}
			props := v
			if l := items(v); len(l) > 0 { // Homepage wraps the properties in a one-item list
				props = l[0]
			}
			for _, e := range pairs(props) {
				switch e.k {
				case "href":
					b.URL = text(e.v)
				case "abbr":
					b.Abbr = truncate(text(e.v), 3)
				case "description":
					b.Description = truncate(text(e.v), 200)
				case "icon":
					if ic, ok := bundledIcon(text(e.v)); ok {
						b.Icon = ic
					} else if text(e.v) != "" {
						p.unknown("bookmarks.yaml: %s / %s: icon %q isn't a bundled icon", gname, name, text(e.v))
					}
				case "target":
					p.unknown("bookmarks.yaml: %s / %s: target (Home's own setting applies)", gname, name)
				default:
					p.unknown("bookmarks.yaml: %s / %s: %s", gname, name, e.k)
				}
			}
			if !webURL(b.URL) {
				b.Why = "no http(s) address"
			}
			g.Items = append(g.Items, b)
		}
		p.Bookmarks = append(p.Bookmarks, g)
	}
	_ = ex
}

// tailwind blur sizes in px (Homepage's background and card blur).
var blurPX = map[string]int{"none": 0, "xs": 2, "sm": 4, "": 8, "md": 12, "lg": 16, "xl": 20, "2xl": 20, "3xl": 20}

// settings reads settings.yaml into the look.
func (p *Plan) settings(n *yaml.Node, ex Existing, layoutOrder []string, layouts map[string]*Layout) {
	l := ex.Look
	if !ex.LookSet {
		l = home.DefaultLook()
	}
	setKey := func(k string) { p.lookKeys = append(p.lookKeys, k) }
	for _, e := range pairs(n) {
		switch e.k {
		case "title":
			l.Title = truncate(text(e.v), 80)
			setKey("title")
		case "background":
			if e.v.Kind == yaml.ScalarNode {
				p.unknown("settings.yaml: background image: upload it in Home's page settings (Rackward doesn't fetch it)")
				continue
			}
			for _, b := range pairs(e.v) {
				switch b.k {
				case "image":
					p.unknown("settings.yaml: background image: upload it in Home's page settings (Rackward doesn't fetch it)")
				case "blur":
					if px, ok := blurPX[text(b.v)]; ok {
						l.BgBlur = px
						setKey("bg_blur")
					}
				case "saturate":
					if v, ok := intOf(b.v); ok {
						l.BgSaturate = clamp(v, 0, 200)
						setKey("bg_saturate")
					}
				case "brightness":
					if v, ok := intOf(b.v); ok {
						l.BgBrightness = clamp(v, 0, 200)
						setKey("bg_brightness")
					}
				case "opacity":
					if v, ok := intOf(b.v); ok {
						l.BgOpacity = clamp(v, 0, 100)
						setKey("bg_opacity")
					}
				default:
					p.unknown("settings.yaml: background: %s", b.k)
				}
			}
		case "cardBlur":
			switch s := text(e.v); s {
			case "xs", "sm":
				l.CardBlur = "sm"
			case "", "md":
				l.CardBlur = "md"
			case "lg":
				l.CardBlur = "lg"
			default:
				l.CardBlur = "xl"
			}
			setKey("card_blur")
		case "headerStyle":
			switch text(e.v) {
			case "boxed", "boxedWidgets":
				l.HeaderStyle = "boxed"
			case "clean":
				l.HeaderStyle = "clean"
			default:
				l.HeaderStyle = "underlined"
			}
			setKey("header_style")
		case "target":
			l.Target = "_blank"
			if t := text(e.v); t == "_self" || t == "_top" {
				l.Target = "_self"
			}
			setKey("target")
		case "statusStyle":
			l.Status = "text"
			if text(e.v) == "dot" {
				l.Status = "dot"
			}
			setKey("status")
		case "showStats":
			l.Stats, _ = boolOf(e.v)
			setKey("stats")
		case "useEqualHeights":
			l.EqualHeights, _ = boolOf(e.v)
			setKey("equal_heights")
		case "fullWidth":
			l.FullWidth, _ = boolOf(e.v)
			setKey("full_width")
		case "maxGroupColumns":
			if v, ok := intOf(e.v); ok {
				l.MaxGroupColumns = clamp(v, 1, 8)
				setKey("max_group_columns")
			}
		case "layout", "providers":
		case "quicklaunch":
			l.QuickLaunch = true
			setKey("quick_launch")
			for _, q := range pairs(e.v) {
				p.unknown("settings.yaml: quicklaunch: %s (Home's quick launch filters cards and bookmarks)", q.k)
			}
		case "theme", "color":
			p.unknown("settings.yaml: %s (Rackward's own themes stay)", e.k)
		default:
			p.unknown("settings.yaml: %s", e.k)
		}
	}
	// Tabs, in the layout's order.
	for _, g := range layoutTabs(layoutOrder, layouts) {
		if !slices.Contains(l.Tabs, g) {
			l.Tabs = append(l.Tabs, g)
			setKey("tabs")
		}
	}
	if err := l.Clean(); err != nil {
		p.Problems = append(p.Problems, "settings.yaml: "+err.Error())
		return
	}
	p.look = l
	// Only what differs from Home's look now is a change.
	now, next := lookFields(ex.Look), lookFields(l)
	for _, k := range dedupe(p.lookKeys) {
		if !reflect.DeepEqual(now[k], next[k]) {
			p.Changes = append(p.Changes, k)
		}
	}
	if len(p.Changes) > 0 {
		p.Look = &l
	}
}

// lookFields is a look's settings by their JSON names.
func lookFields(l home.Look) map[string]any {
	b, _ := json.Marshal(l)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

func dedupe(s []string) []string {
	var out []string
	for _, v := range s {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// layoutTabs lists the tabs the layout names, in its order.
func layoutTabs(order []string, layouts map[string]*Layout) []string {
	var out []string
	for _, name := range order {
		if l := layouts[name]; l != nil && l.Tab != "" && !slices.Contains(out, l.Tab) {
			out = append(out, l.Tab)
		}
	}
	return out
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

// count sums the plan up.
func (p *Plan) count() {
	for _, g := range p.Groups {
		if len(g.Cards) > 0 {
			p.Counts.Groups++
		}
		for _, c := range g.Cards {
			switch c.Action {
			case "update":
				p.Counts.Matched++
			case "link":
				p.Counts.Links++
			default:
				p.Counts.Skipped++
			}
			if c.Action != "skip" {
				for _, w := range c.Widgets {
					if w.Problem == "" {
						p.Counts.Widgets++
					}
				}
			}
		}
	}
	for _, g := range p.Bookmarks {
		for _, b := range g.Items {
			if b.Why == "" {
				p.Counts.Bookmarks++
			}
		}
	}
	for _, i := range p.Info {
		if i.Problem == "" {
			p.Counts.Info++
		}
	}
}
