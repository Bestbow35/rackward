package homeyaml

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// existing is a small Home: two cards Rackward found (one with a widget and
// its key), a link, a stacked group, a bookmark and a greeting.
func existing() homeimport.Existing {
	link := store.HomeTile{Key: "link:1", Name: "Wiki", Category: "Docs", URL: "https://wiki.example.invalid", Manual: true}
	return homeimport.Existing{
		Tiles: []homeimport.Tile{
			{Tile: home.Tile{Key: "service:1", Kind: "service", Name: "Sonarr", AppName: "Sonarr", Category: "Downloads",
				URL: "http://10.0.0.20:8989/"}},
			{Tile: home.Tile{Key: "service:2", Kind: "service", Name: "Plex", AppName: "Plex", Category: "Media",
				URL: "http://10.0.0.21:32400/web"}},
			{Tile: home.Tile{Key: "link:1", Kind: "link", Name: "Wiki", Category: "Docs", URL: "https://wiki.example.invalid"},
				Stored: &link},
		},
		Widgets: []widgets.Config{{ID: 7, Tile: "service:1", Slug: "sonarr", URL: "http://10.0.0.20:8989",
			Settings: map[string]string{}, SecretsSet: map[string]bool{"key": true}, Fields: []widgets.FieldChoice{},
			Custom: []widgets.Custom{}, Interval: 60, Position: 1}},
		Groups:    []store.HomeGroup{{Name: "Media", Position: 1, Style: "column"}},
		Bookmarks: []store.HomeBookmark{{ID: 1, Group: "Docs", Name: "Manual", URL: "https://docs.example.invalid", Position: 1}},
		Info:      []store.HomeInfo{{ID: 1, Kind: "greeting", Position: 1, Settings: map[string]string{"text": "Hi"}}},
		Look:      home.DefaultLook(),
	}
}

// fake records what Apply asks for.
type fake struct {
	calls []string
	links int
	tiles []store.HomeTile // what SetHomeTile was given
}

func (f *fake) log(format string, a ...any) { f.calls = append(f.calls, fmt.Sprintf(format, a...)) }

func (f *fake) SetUISetting(_ context.Context, key, _ string) error {
	f.log("look %s", key)
	return nil
}
func (f *fake) SetHomeGroup(_ context.Context, g store.HomeGroup) error {
	f.log("group %s parent=%s width=%d style=%s", g.Name, g.Parent, g.Width, g.Style)
	return nil
}
func (f *fake) DeleteHomeGroup(_ context.Context, name string) error {
	f.log("ungroup %s", name)
	return nil
}
func (f *fake) SetHomeGroupOrder(_ context.Context, names []string) error {
	f.log("group order %s", strings.Join(names, ","))
	return nil
}
func (f *fake) SetHomeTile(_ context.Context, t store.HomeTile) error {
	f.tiles = append(f.tiles, t)
	f.log("tile %s name=%s category=%s", t.Key, t.Name, t.Category)
	return nil
}
func (f *fake) AddHomeLink(_ context.Context, t store.HomeTile) (string, error) {
	f.links++
	key := fmt.Sprintf("link:%d", 100+f.links)
	f.log("link %s %s", key, t.Name)
	return key, nil
}
func (f *fake) RemoveLink(_ context.Context, key string) error { f.log("unlink %s", key); return nil }
func (f *fake) SetHomeOrder(_ context.Context, keys []string) error {
	f.log("order %s", strings.Join(keys, ","))
	return nil
}
func (f *fake) AddHomeBookmark(_ context.Context, b store.HomeBookmark) (int64, error) {
	f.log("bookmark %s", b.Name)
	return 50, nil
}
func (f *fake) UpdateHomeBookmark(_ context.Context, b store.HomeBookmark) error {
	f.log("rebookmark %d", b.ID)
	return nil
}
func (f *fake) DeleteHomeBookmark(_ context.Context, id int64) error {
	f.log("unbookmark %d", id)
	return nil
}
func (f *fake) SetHomeBookmarkOrder(_ context.Context, ids []int64) error {
	f.log("bookmark order %v", ids)
	return nil
}
func (f *fake) AddHomeInfo(_ context.Context, h store.HomeInfo) (int64, error) {
	f.log("info %s", h.Kind)
	return 60, nil
}
func (f *fake) UpdateHomeInfo(_ context.Context, id int64, _ map[string]string) error {
	f.log("reinfo %d", id)
	return nil
}
func (f *fake) DeleteHomeInfo(_ context.Context, id int64) (int64, error) {
	f.log("uninfo %d", id)
	return 0, nil
}
func (f *fake) SetHomeInfoOrder(_ context.Context, ids []int64) error {
	f.log("info order %v", ids)
	return nil
}
func (f *fake) AddWidget(_ context.Context, c widgets.Config) (int64, error) {
	f.log("widget %s on %s keys=%d", c.Slug, c.Tile, len(c.Secrets))
	return 70, nil
}
func (f *fake) UpdateWidget(_ context.Context, id int64, c widgets.Config) error {
	f.log("rewidget %d keys=%d", id, len(c.Secrets))
	return nil
}
func (f *fake) MoveWidget(_ context.Context, id int64, pos int) error {
	f.log("move %d %d", id, pos)
	return nil
}
func (f *fake) RemoveWidget(_ context.Context, id int64) error { f.log("unwidget %d", id); return nil }
func (f *fake) CheckInfo(string, map[string]string) error      { return nil }
func (f *fake) CheckWidget(int64, widgets.Config) error        { return nil }

func plan(t *testing.T, text string) *Plan {
	t.Helper()
	d, err := Read([]byte(text))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return Check(d, existing(), &fake{})
}

// Home written out and read back changes nothing, and says which keys it keeps without showing them.
func TestRoundTrip(t *testing.T) {
	b, err := Write(existing())
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{"keys kept: key", "key: service:1 # Sonarr http://10.0.0.20:8989/", "layout: column",
		"url: https://wiki.example.invalid", "kind: greeting"} {
		if !strings.Contains(text, want) {
			t.Errorf("the document lacks %q:\n%s", want, text)
		}
	}
	p := plan(t, text)
	if len(p.Changes) > 0 || len(p.Problems) > 0 {
		t.Errorf("a round trip changes %v, problems %v", p.Changes, p.Problems)
	}
	// An empty document changes nothing either.
	if p := plan(t, ""); len(p.Changes) > 0 || len(p.Problems) > 0 {
		t.Errorf("empty: %v %v", p.Changes, p.Problems)
	}
}

func TestProblems(t *testing.T) {
	for _, c := range []struct {
		doc  string
		line int
		want string
	}{
		{"groups:\n  - name: Media\n    width: 2/5\n", 2, "width is auto"},
		{"groups:\n  - name: Media\n    colour: red\n", 3, `"colour" isn't a setting here`},
		{"pages: {}\n", 1, "isn't a section"},
		{"groups:\n  - name: A\n    groups:\n      - name: B\n        groups:\n          - name: C\n", 6, "one level deep"},
		{"groups:\n  - name: A\n  - name: A\n", 3, "here twice"},
		{"groups:\n  - name: A\n    cards:\n      - key: link:99\n        name: X\n", 4, "no card has the key"},
		{"groups:\n  - name: A\n    cards:\n      - key: service:1\n        name: S\n      - key: service:1\n        name: S\n", 6, "here twice"},
		{"groups:\n  - name: A\n    cards:\n      - name: New\n        url: ftp://x.invalid\n", 4, "http://"},
		{"groups:\n  - name: A\n    cards:\n      - key: service:1\n        name: S\n        widgets:\n          - kind: nope\n", 7, "isn't a widget"},
		{"page:\n  status: loud\n", 0, "status"},
		{"info:\n  - kind: clock\n", 2, "kind is greeting"},
		{"groups: [\n", 1, ""},
	} {
		d, err := Read([]byte(c.doc))
		var probs []Problem
		if err != nil {
			var p Problem
			if !errors.As(err, &p) {
				t.Fatalf("%q: %v isn't a Problem", c.doc, err)
			}
			probs = []Problem{p}
		} else {
			probs = Check(d, existing(), &fake{}).Problems
		}
		if len(probs) == 0 || probs[0].Line != c.line || !strings.Contains(probs[0].Text, c.want) {
			t.Errorf("%q: %+v, want line %d %q", c.doc, probs, c.line, c.want)
		}
	}
}

// A widget's new address without its key is a problem of the document, not a
// surprise half-way through applying it (decision 0131).
func TestNewAddressNeedsItsKey(t *testing.T) {
	doc := func(url, keys string) string {
		return "groups:\n  - name: Media\n    cards:\n      - key: service:1\n        name: Sonarr\n        widgets:\n          - id: 7\n            kind: sonarr\n            url: " +
			url + "\n" + keys
	}
	if p := plan(t, doc("http://10.9.9.9:8989", "")); len(p.Problems) != 1 || p.Problems[0].Line != 7 || !strings.Contains(p.Problems[0].Text, "add its") {
		t.Errorf("problems: %+v", p.Problems)
	}
	for _, d := range []string{doc("http://10.0.0.20:8989/sonarr", ""), doc("http://10.9.9.9:8989", "            keys: {key: NEW}\n")} {
		if p := plan(t, d); len(p.Problems) > 0 {
			t.Errorf("%s: %+v", d, p.Problems)
		}
	}
}

// A section with two groups side by side, a renamed card, a new link with a widget, a key given, and what's
// left out removed.
func TestApply(t *testing.T) {
	doc := `
groups:
  - name: Services
    groups:
      - name: Media
        width: 1/4
        layout: column
        cards:
          - key: service:2
            name: Plex Server
          - name: Jellyseerr
            url: http://10.0.0.30:5055
            widgets:
              - kind: sonarr
                url: http://10.0.0.30:8989
                keys: {key: PLANTED}
      - name: Downloads
        width: 3/4
        cards:
          - key: service:1
            name: Sonarr
            widgets:
              - id: 7
                kind: sonarr
                url: http://10.0.0.20:8989
                interval: 60
                keys: {key: NEW}
info: []
`
	d, err := Read([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	p := Check(d, existing(), &fake{})
	if len(p.Problems) > 0 {
		t.Fatalf("problems: %v", p.Problems)
	}
	f := &fake{}
	r := Apply(context.Background(), p, f)
	if len(r.Problems) > 0 {
		t.Errorf("apply: %v", r.Problems)
	}
	for _, want := range []string{
		"group Media parent=Services width=3 style=column",
		"group Downloads parent=Services width=9 style=",
		"tile service:2 name=Plex Server category=", // its group is what it shows already: kept automatic
		"link link:101 Jellyseerr",
		"widget sonarr on link:101 keys=1",
		"rewidget 7 keys=1",
		"unlink link:1", // the Wiki link was left out
		"unbookmark 1",  // so was the Docs bookmark
		"uninfo 1",      // and the greeting
		"order service:2,link:101,service:1",
	} {
		if !slices.Contains(f.calls, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(f.calls, "\n"))
		}
	}
	// The groups inside the section are saved after the groups on the page.
	at := func(prefix string) int {
		return slices.IndexFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
	}
	if at("group Services") > at("group Media") && at("group Services") >= 0 {
		t.Errorf("a section's group saved before the section:\n%s", strings.Join(f.calls, "\n"))
	}
	// Keys never come back in the plan.
	for _, c := range p.Changes {
		if strings.Contains(c, "PLANTED") || strings.Contains(c, "NEW") {
			t.Errorf("a key in the plan: %q", c)
		}
	}
}

// A card a scan no longer finds is skipped with a warning; the rest applies (decision 0103).
func TestGoneCardIsSkipped(t *testing.T) {
	doc := `
groups:
  - name: Media
    cards:
      - key: service:2
        name: Plex Server
      - key: service:68
        name: Radarr
        widgets:
          - kind: radarr
            url: http://10.0.0.40:7878
      - key: source:gone
        name: Old NAS
  - name: Downloads
    cards:
      - key: service:1
        name: Sonarr
  - name: Docs
    cards:
      - key: link:1
        name: Wiki
        url: https://wiki.example.invalid
`
	d, err := Read([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	p := Check(d, existing(), &fake{})
	if len(p.Problems) > 0 {
		t.Fatalf("problems: %v", p.Problems)
	}
	if len(p.Warnings) != 2 || p.Warnings[0].Line != 7 || !strings.Contains(p.Warnings[0].Text, "Radarr") ||
		!strings.Contains(p.Warnings[0].Text, "skipped") || p.Warnings[1].Line != 12 {
		t.Fatalf("warnings: %+v", p.Warnings)
	}
	f := &fake{}
	r := Apply(context.Background(), p, f)
	if len(r.Problems) > 0 || len(r.Warnings) != 2 {
		t.Errorf("apply: problems %v, warnings %v", r.Problems, r.Warnings)
	}
	if !slices.Contains(f.calls, "tile service:2 name=Plex Server category=") {
		t.Errorf("the rest didn't apply:\n%s", strings.Join(f.calls, "\n"))
	}
	for _, c := range f.calls {
		if strings.Contains(c, "service:68") || strings.Contains(c, "source:gone") || strings.HasPrefix(c, "widget ") {
			t.Errorf("a skipped card was applied: %q", c)
		}
	}
	// A document with problems keeps its warnings but has no changes.
	d, _ = Read([]byte("groups:\n  - name: A\n    cards:\n      - key: service:68\n        name: X\n      - key: link:99\n        name: Y\n"))
	if p := Check(d, existing(), &fake{}); len(p.Problems) != 1 || len(p.Warnings) != 1 || len(p.Changes) != 0 {
		t.Errorf("problems %v, warnings %v, changes %v", p.Problems, p.Warnings, p.Changes)
	}
}

// withCard is existing() with a card made only for a widget (no address, decision 0101).
func withCard() homeimport.Existing {
	ex := existing()
	st := store.HomeTile{Key: "link:2", Name: "Notes", Category: "Desk", Manual: true}
	ex.Tiles = append(ex.Tiles, homeimport.Tile{Tile: home.Tile{Key: "link:2", Kind: "card", Name: "Notes", Category: "Desk"}, Stored: &st})
	ex.Widgets = append(ex.Widgets, widgets.Config{ID: 8, Tile: "link:2", Slug: "note", Settings: map[string]string{"text": "Hi"},
		SecretsSet: map[string]bool{}, Fields: []widgets.FieldChoice{}, Custom: []widgets.Custom{}, Interval: 900, Position: 1})
	return ex
}

// A card made for widgets is the user's own, like a link: kept by a round trip, edited as one, removed when left out;
// a card Rackward found stays when left out (decision 0103).
func TestWidgetCard(t *testing.T) {
	check := func(doc string) *Plan {
		t.Helper()
		d, err := Read([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		p := Check(d, withCard(), &fake{})
		if len(p.Problems) > 0 {
			t.Fatalf("problems: %v", p.Problems)
		}
		return p
	}
	b, err := Write(withCard())
	if err != nil {
		t.Fatal(err)
	}
	if p := check(string(b)); len(p.Changes) > 0 {
		t.Errorf("a round trip changes %v", p.Changes)
	}

	// Renamed: stored as the user's own card, which the store requires for a link: key.
	renamed := strings.Replace(string(b), "name: Notes", "name: Desk notes", 1)
	if renamed == string(b) {
		t.Fatalf("the card isn't in the document:\n%s", b)
	}
	f := &fake{}
	if r := Apply(context.Background(), check(renamed), f); len(r.Problems) > 0 {
		t.Fatalf("apply: %v", r.Problems)
	}
	i := slices.IndexFunc(f.tiles, func(x store.HomeTile) bool { return x.Key == "link:2" })
	if i < 0 || !f.tiles[i].Manual || f.tiles[i].Name != "Desk notes" {
		t.Errorf("the card was saved as %+v", f.tiles)
	}

	// Left out: the card goes (its widget with it, in the real target), listed as a removal. Plex, a card
	// Rackward found, is left out too and stays.
	doc := `
groups:
  - name: Downloads
    cards:
      - key: service:1
        name: Sonarr
  - name: Docs
    cards:
      - key: link:1
        name: Wiki
        url: https://wiki.example.invalid
`
	p := check(doc)
	if !slices.Contains(p.Changes, "Card Notes: removed (left out)") {
		t.Errorf("changes: %v", p.Changes)
	}
	f = &fake{}
	Apply(context.Background(), p, f)
	if !slices.Contains(f.calls, "unlink link:2") {
		t.Errorf("the card wasn't removed:\n%s", strings.Join(f.calls, "\n"))
	}
	for _, c := range f.calls {
		if strings.Contains(c, "unlink service:2") || strings.HasPrefix(c, "order ") && strings.Contains(c, "link:2") {
			t.Errorf("%q", c)
		}
	}
	if !slices.Contains(f.calls, "order service:1,link:1,service:2") {
		t.Errorf("Plex isn't kept at the end of the order:\n%s", strings.Join(f.calls, "\n"))
	}
}

// The lines a card shows (decision 0104): the page's show_ settings and a card's own show:, written, read back
// unchanged, and changed by a document.
func TestCardLines(t *testing.T) {
	ex := existing()
	no := false
	st := *ex.Tiles[2].Stored
	st.Show = store.CardShow{Address: &no}
	ex.Tiles[2].Stored = &st
	ex.Look.ShowGuest = false
	b, err := Write(ex)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{"show: {address: false}", "show_guest: false", "show_address: true"} {
		if !strings.Contains(text, want) {
			t.Errorf("the document lacks %q:\n%s", want, text)
		}
	}
	check := func(doc string) *Plan {
		t.Helper()
		d, err := Read([]byte(doc))
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		return Check(d, ex, &fake{})
	}
	if p := check(text); len(p.Changes) > 0 || len(p.Problems) > 0 {
		t.Errorf("a round trip: %v %v", p.Changes, p.Problems)
	}
	// The card's choice changed, the page's guest line back on.
	changed := strings.Replace(strings.Replace(text, "show: {address: false}", "show: {address: true, description: false}", 1),
		"show_guest: false", "show_guest: true", 1)
	p := check(changed)
	if len(p.Problems) > 0 || !slices.Contains(p.Changes, "Wiki: lines shown") || !slices.Contains(p.Changes, "Page settings: show_guest") {
		t.Fatalf("changes %v, problems %v", p.Changes, p.Problems)
	}
	f := &fake{}
	Apply(context.Background(), p, f)
	i := slices.IndexFunc(f.tiles, func(x store.HomeTile) bool { return x.Key == "link:1" })
	if i < 0 || f.tiles[i].Show.Address == nil || !*f.tiles[i].Show.Address || f.tiles[i].Show.Description == nil ||
		*f.tiles[i].Show.Description || f.tiles[i].Show.Device != nil {
		t.Errorf("saved %+v", f.tiles)
	}
	// Left out: the card follows the page again.
	if p := check(strings.Replace(text, "        show: {address: false}\n", "", 1)); !slices.Contains(p.Changes, "Wiki: lines shown") {
		t.Errorf("show left out: %v", p.Changes)
	}
	// A line show: doesn't have is a problem, at its line.
	bad := strings.Replace(text, "show: {address: false}", "show: {ip: false}", 1)
	if _, err := Read([]byte(bad)); err == nil || !strings.Contains(err.Error(), `"ip" isn't a setting`) {
		t.Errorf("an unknown line: %v", err)
	}
}

// A document built in code (no lines) checks like one read from a file: Home as it is changes nothing
// (decision 0106: Arrange Home builds its document in code).
func TestCurrentChangesNothing(t *testing.T) {
	ex := existing()
	ex.Groups = append(ex.Groups, store.HomeGroup{Name: "Docs", Position: 2})
	p := Check(Current(ex), ex, &fake{})
	if len(p.Changes) > 0 || len(p.Problems) > 0 || len(p.Warnings) > 0 {
		t.Errorf("changes %q, problems %+v, warnings %+v", p.Changes, p.Problems, p.Warnings)
	}
	d := Current(ex)
	gs := append(*d.Groups, (*d.Groups)[0])
	d.Groups = &gs
	if p := Check(d, ex, &fake{}); len(p.Problems) == 0 {
		t.Error("a group twice, in code: no problem")
	}
}

// Decision 0108: page.background names a built-in wallpaper; anything else is a problem, image data included.
func TestPageBackground(t *testing.T) {
	ex := existing()
	for _, tc := range []struct {
		value   string
		problem bool
	}{{"dusk", false}, {`""`, false}, {"sunset", true}, {"data:image/png;base64,iVBORw0KGgo=", true}, {"https://example.invalid/bg.jpg", true}} {
		doc, err := Read([]byte("page:\n  background: " + tc.value + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", tc.value, err)
		}
		p := Check(doc, ex, &fake{})
		if (len(p.Problems) > 0) != tc.problem {
			t.Errorf("%s: problems %+v", tc.value, p.Problems)
		}
		if tc.value == "dusk" && !slices.Contains(p.Changes, "Page settings: background") {
			t.Errorf("dusk: %q", p.Changes)
		}
	}
	ex.Look.Wallpaper = "tide"
	b, err := Write(ex)
	if err != nil || !strings.Contains(string(b), "background: tide") {
		t.Errorf("written: %v\n%s", err, b)
	}
}

// Decision 0109: a layout's document names its layout, is refused on another, and hides a link it leaves out
// (the main layout's removes it).
func TestLayoutDocument(t *testing.T) {
	ex := existing()
	ex.Layout = "Wall tablet"
	b, err := Write(ex)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\nlayout: Wall tablet\n") {
		t.Fatalf("no layout line:\n%s", b)
	}
	d, err := Read(b)
	if err != nil {
		t.Fatal(err)
	}
	if p := Check(d, ex, &fake{}); len(p.Changes) != 0 || len(p.Problems) != 0 {
		t.Errorf("its own document: changes %v, problems %v", p.Changes, p.Problems)
	}
	for _, other := range []string{"", "Phone"} {
		o := existing()
		o.Layout = other
		if p := Check(d, o, &fake{}); len(p.Problems) != 1 || !strings.Contains(p.Problems[0].Text, "Wall tablet") {
			t.Errorf("checked against %q: %v", other, p.Problems)
		}
	}
	if p := Check(&Doc{}, ex, &fake{}); len(p.Problems) != 1 {
		t.Errorf("a document without layout: on a layout: %v", p.Problems)
	}

	// The link left out: hidden here, not removed.
	d = Current(ex)
	for i := range *d.Groups {
		g := &(*d.Groups)[i]
		g.Cards = slices.DeleteFunc(g.Cards, func(c Card) bool { return c.Key == "link:1" })
	}
	p := Check(d, ex, &fake{})
	f := &fake{}
	r := Apply(context.Background(), p, f)
	hid := slices.ContainsFunc(f.tiles, func(t store.HomeTile) bool { return t.Key == "link:1" && t.Hidden != nil && *t.Hidden })
	if !hid || slices.Contains(f.calls, "unlink link:1") || len(r.Warnings) == 0 {
		t.Errorf("a link left out of a layout's document: calls %v, warnings %v", f.calls, r.Warnings)
	}
}

// The "needs attention" card's settings (decision 0114) are written, read back unchanged, and changed by a document.
func TestAttentionSettings(t *testing.T) {
	ex := existing()
	st := store.HomeTile{Key: "link:2", Name: "Look here", Category: "Desk", Manual: true}
	ex.Tiles = append(ex.Tiles, homeimport.Tile{Tile: home.Tile{Key: "link:2", Kind: "card", Name: "Look here", Category: "Desk"}, Stored: &st})
	ex.Widgets = append(ex.Widgets, widgets.Config{ID: 8, Tile: "link:2", Slug: "attention",
		Settings:   map[string]string{"stalled": "false", "app_messages": "true"},
		SecretsSet: map[string]bool{}, Fields: []widgets.FieldChoice{}, Custom: []widgets.Custom{}, Interval: 60, Position: 1})
	b, err := Write(ex)
	if err != nil {
		t.Fatal(err)
	}
	check := func(doc string) *Plan {
		t.Helper()
		d, err := Read([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		p := Check(d, ex, &fake{})
		if len(p.Problems) > 0 {
			t.Fatalf("problems: %v", p.Problems)
		}
		return p
	}
	if p := check(string(b)); len(p.Changes) > 0 {
		t.Errorf("a round trip changes %v", p.Changes)
	}
	// Written by hand, without quotes.
	doc := strings.Replace(string(b), `app_messages: "true"`, "app_messages: false", 1)
	if doc == string(b) {
		t.Fatalf("the setting isn't in the document:\n%s", b)
	}
	f := &fake{}
	if r := Apply(context.Background(), check(doc), f); len(r.Problems) > 0 {
		t.Fatalf("apply: %v", r.Problems)
	}
	if !slices.Contains(f.calls, "rewidget 8 keys=0") {
		t.Errorf("the widget wasn't changed:\n%s", strings.Join(f.calls, "\n"))
	}
}

// A found card's url: is its click target, not a new address (issue: url: was ignored
// on service cards). It overrides the discovered URL, round-trips through Write, and
// drops back to discovery when taken out.
func TestServiceCardURLOverride(t *testing.T) {
	doc := "groups:\n  - name: Downloads\n    cards:\n      - key: service:1\n        url: https://door.example.invalid:18443/\ninfo: []\n"
	p := plan(t, doc)
	if len(p.Problems) > 0 {
		t.Fatalf("problems: %v", p.Problems)
	}
	if !slices.Contains(p.Changes, "Sonarr: url") {
		t.Errorf("changes: %v", p.Changes)
	}
	f := &fake{}
	if r := Apply(context.Background(), p, f); len(r.Problems) > 0 {
		t.Fatalf("apply: %v", r.Problems)
	}
	want := store.HomeTile{}
	for _, tl := range f.tiles {
		if tl.Key == "service:1" {
			want = tl
		}
	}
	if want.URL != "https://door.example.invalid:18443/" {
		t.Errorf("stored url: %q", want.URL)
	}
	// With the override stored, the same document changes nothing and exports back.
	ex := existing()
	ex.Tiles[0].Stored = &want
	if p := planDoc(t, doc2(t, ex), ex); len(p.Changes) > 0 || len(p.Problems) > 0 {
		t.Errorf("round trip: %v %v", p.Changes, p.Problems)
	}
	b, err := Write(ex)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "url: https://door.example.invalid:18443/") {
		t.Errorf("the export drops the click target:\n%s", b)
	}
	// Taking the url out hands the click back to discovery.
	ex2 := existing()
	ex2.Tiles[0].Stored = &want
	p = planDoc(t, "groups:\n  - name: Downloads\n    cards:\n      - key: service:1\ninfo: []\n", ex2)
	if !slices.Contains(p.Changes, "Sonarr: url") {
		t.Errorf("taking the url out: %v", p.Changes)
	}
	f2 := &fake{}
	Apply(context.Background(), p, f2)
	back := false
	for _, tl := range f2.tiles {
		// Nothing is stored as the click target, so a move by discovery is followed too.
		if tl.Key == "service:1" && tl.URL == "" && tl.Follow {
			back = true
		}
	}
	if !back {
		t.Errorf("the click did not go back to discovery: %+v", f2.tiles)
	}
	// A click target is still a URL.
	p = plan(t, "groups:\n  - name: Downloads\n    cards:\n      - key: service:1\n        url: 10.0.0.20:8989\ninfo: []\n")
	if len(p.Problems) == 0 || !strings.Contains(p.Problems[0].Text, "http") {
		t.Errorf("bad scheme: %+v", p.Problems)
	}
	// The live shape: the tile was already built with the override applied, so
	// the found address rides along in Found and only there.
	ex3 := existing()
	ex3.Tiles[0].Found = "http://10.0.0.20:8989/"
	ex3.Tiles[0].URL = "https://door.example.invalid:18443/"
	ex3.Tiles[0].Stored = &want
	if p := planDoc(t, doc2(t, ex3), ex3); len(p.Changes) > 0 || len(p.Problems) > 0 {
		t.Errorf("live shape round trip: %v %v", p.Changes, p.Problems)
	}
	p = planDoc(t, "groups:\n  - name: Downloads\n    cards:\n      - key: service:1\ninfo: []\n", ex3)
	if !slices.Contains(p.Changes, "Sonarr: url") {
		t.Errorf("live shape revert: %v", p.Changes)
	}
	f3 := &fake{}
	Apply(context.Background(), p, f3)
	for _, tl := range f3.tiles {
		if tl.Key == "service:1" && (tl.URL != "" || !tl.Follow) {
			t.Errorf("live shape reverted to url=%q follow=%v, want cleared", tl.URL, tl.Follow)
		}
	}
}

// planDoc plans text against a caller-built snapshot instead of existing().
func planDoc(t *testing.T, text string, ex homeimport.Existing) *Plan {
	t.Helper()
	d, err := Read([]byte(text))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return Check(d, ex, &fake{})
}

// doc2 writes ex back out so the round trip tests the export with a stored override.
func doc2(t *testing.T, ex homeimport.Existing) string {
	t.Helper()
	b, err := Write(ex)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
