package homeimport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

func readFiles(t *testing.T) Files {
	t.Helper()
	dir := filepath.Join("..", "..", "testdata", "homeimport")
	rd := func(n string) string {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return Files{Services: rd("services.yaml"), Bookmarks: rd("bookmarks.yaml"), Widgets: rd("widgets.yaml"), Settings: rd("settings.yaml")}
}

// existing is a Home with three discovered cards: Sonarr (matched by
// address, renamed by the user), Jellyfin and Grafana (not in the files).
func existing() Existing {
	return Existing{
		Tiles: []Tile{
			{Tile: home.Tile{Key: "service:1", Kind: "service", Name: "My Sonarr", App: "sonarr", Category: "Media",
				URL: "http://10.0.0.20:8989", Address: "10.0.0.20:8989", Renamed: true},
				Stored: &store.HomeTile{Key: "service:1", Name: "My Sonarr"}},
			{Tile: home.Tile{Key: "service:2", Kind: "service", Name: "Jellyfin", App: "jellyfin", Category: "Media",
				URL: "http://10.0.0.21:8096", Address: "10.0.0.21:8096", DeviceName: "jellyfin"}},
			{Tile: home.Tile{Key: "service:3", Kind: "service", Name: "Grafana", App: "grafana", Category: "Monitoring",
				URL: "http://10.0.0.50:3000", Address: "10.0.0.50:3000"}},
		},
		Groups: []store.HomeGroup{{Name: "Media", Columns: 2}},
		Look:   home.DefaultLook(),
	}
}

func cardOf(p *Plan, name string) *Card {
	for gi := range p.Groups {
		for ci := range p.Groups[gi].Cards {
			if p.Groups[gi].Cards[ci].Name == name {
				return &p.Groups[gi].Cards[ci]
			}
		}
	}
	return nil
}

func TestPlan(t *testing.T) {
	p := Make(readFiles(t), map[string]string{"HOMEPAGE_VAR_SONARR_KEY": "PLANTED-sonarr"}, existing())
	if len(p.Problems) > 0 {
		t.Fatalf("problems: %v", p.Problems)
	}
	var names []string
	for _, g := range p.Groups {
		names = append(names, g.Name)
	}
	// A nested group comes after the group it's in; a layout-only group (Docs) last.
	if want := []string{"Media", "Infrastructure", "Lab", "Docs"}; !slices.Equal(names, want) {
		t.Errorf("groups: %v, want %v", names, want)
	}
	// It sits inside that group (decision 0082).
	for _, g := range p.Groups {
		if want := map[string]string{"Lab": "Infrastructure"}[g.Name]; g.Parent != want {
			t.Errorf("%s is inside %q, want %q", g.Name, g.Parent, want)
		}
	}
	if c := cardOf(p, "Sonarr"); c == nil || c.Action != "update" || c.Match != "service:1" || c.Icon != "sonarr" ||
		len(c.Widgets) != 1 || c.Widgets[0].Slug != "sonarr" || !slices.Equal(c.Widgets[0].Keys, []string{"key"}) {
		t.Errorf("Sonarr: %+v", c)
	}
	// Its key comes from a file nobody gave: typed in later.
	if c := cardOf(p, "Jellyfin"); c == nil || c.Match != "service:2" || len(c.Widgets) != 1 ||
		!slices.Equal(c.Widgets[0].Missing, []string{"key"}) {
		t.Errorf("Jellyfin: %+v", c)
	}
	// Homepage's username/password become the token's ID and secret.
	if c := cardOf(p, "Proxmox"); c == nil || c.Action != "link" || len(c.Widgets) != 1 || c.Widgets[0].Slug != "proxmox" ||
		!slices.Equal(c.Widgets[0].Missing, []string{"token_secret"}) {
		t.Errorf("Proxmox: %+v", c)
	}
	if c := cardOf(p, "Broken"); c == nil || c.Action != "skip" {
		t.Errorf("Broken: %+v", c)
	}
	var vars []string
	for _, v := range p.Vars {
		vars = append(vars, v.Name)
		if v.Name == "HOMEPAGE_VAR_SONARR_KEY" && !v.Set {
			t.Errorf("a given value isn't marked: %+v", v)
		}
		if v.Name == "HOMEPAGE_FILE_JELLYFIN_KEY" && !v.File {
			t.Errorf("a file's value isn't marked: %+v", v)
		}
	}
	if !slices.Contains(vars, "HOMEPAGE_VAR_PVE_SECRET") || !slices.Contains(vars, "HOMEPAGE_FILE_JELLYFIN_KEY") {
		t.Errorf("vars: %v", vars)
	}
	if len(p.Bookmarks) != 1 || len(p.Bookmarks[0].Items) != 3 || p.Bookmarks[0].Items[2].Why == "" {
		t.Errorf("bookmarks (javascript: is skipped): %+v", p.Bookmarks)
	}
	kinds := map[string]Info{}
	for _, i := range p.Info {
		kinds[i.Type] = i
	}
	if kinds["greeting"].Settings["text"] != "Hello lab" || kinds["logo"].Settings["icon"] != "proxmox" ||
		kinds["search"].Settings["provider"] != "duckduckgo,google" || kinds["resources"].Widget == nil ||
		kinds["resources"].Problem != "" {
		t.Errorf("info: %+v", p.Info)
	}
	// Internet widgets wait for the switch; Kubernetes isn't taken.
	if kinds["openmeteo"].Problem == "" || kinds["kubernetes"].Problem == "" {
		t.Errorf("info problems: %+v %+v", kinds["openmeteo"], kinds["kubernetes"])
	}
	if p.Look == nil || p.Look.Title != "Lab home" || p.Look.Target != "_self" || p.Look.HeaderStyle != "boxed" ||
		!slices.Equal(p.Look.Tabs, []string{"Media", "Lab"}) {
		t.Errorf("look: %+v", p.Look)
	}
	if slices.Contains(p.Changes, "status") {
		t.Errorf("an unchanged setting is a change: %v", p.Changes)
	}
	if !slices.ContainsFunc(p.Unknown, func(s string) bool { return strings.Contains(s, "color") }) {
		t.Errorf("unknown: %v", p.Unknown)
	}
	// The user's own name for Sonarr and Media's columns are conflicts.
	var ids []string
	for _, c := range p.Conflicts {
		ids = append(ids, c.ID)
	}
	if !slices.Contains(ids, "tile:service:1:name") || !slices.Contains(ids, "group:Media") {
		t.Errorf("conflicts: %v", ids)
	}
}

func TestPlanInternetAllowed(t *testing.T) {
	ex := existing()
	ex.Internet = true
	p := Make(readFiles(t), nil, ex)
	for _, i := range p.Info {
		if i.Type == "openmeteo" && (i.Problem != "" || i.Settings["label"] != "Home") {
			t.Errorf("openmeteo with the switch on: %+v", i)
		}
	}
}

func TestPlanBadYAML(t *testing.T) {
	p := Make(Files{Services: "- a: [", Settings: strings.Repeat("x", 2<<20)}, nil, existing())
	if len(p.Problems) != 2 {
		t.Errorf("problems: %v", p.Problems)
	}
}

// target records what Apply writes.
type target struct {
	tiles     []store.HomeTile
	links     []store.HomeTile
	order     []string
	groups    []store.HomeGroup
	bookmarks []store.HomeBookmark
	info      []store.HomeInfo
	settings  map[string]string
	widgets   []widgets.Config
}

func (f *target) SetHomeTile(_ context.Context, t store.HomeTile) error {
	f.tiles = append(f.tiles, t)
	return nil
}
func (f *target) AddHomeLink(_ context.Context, t store.HomeTile) (string, error) {
	f.links = append(f.links, t)
	return "link:" + t.Name, nil
}
func (f *target) SetHomeOrder(_ context.Context, keys []string) error { f.order = keys; return nil }
func (f *target) SetHomeGroup(_ context.Context, g store.HomeGroup) error {
	f.groups = append(f.groups, g)
	return nil
}
func (f *target) SetHomeGroupOrder(context.Context, []string) error { return nil }
func (f *target) AddHomeBookmark(_ context.Context, b store.HomeBookmark) (int64, error) {
	f.bookmarks = append(f.bookmarks, b)
	return int64(len(f.bookmarks)), nil
}
func (f *target) UpdateHomeBookmark(context.Context, store.HomeBookmark) error { return nil }
func (f *target) AddHomeInfo(_ context.Context, h store.HomeInfo) (int64, error) {
	f.info = append(f.info, h)
	return int64(len(f.info)), nil
}
func (f *target) DeleteHomeInfo(context.Context, int64) (int64, error) { return 0, nil }
func (f *target) SetUISetting(_ context.Context, k, v string) error {
	if f.settings == nil {
		f.settings = map[string]string{}
	}
	f.settings[k] = v
	return nil
}
func (f *target) AddWidget(_ context.Context, c widgets.Config) (int64, error) {
	d, ok := widgets.Get(c.Slug)
	if !ok {
		return 0, errors.New("no kind")
	}
	// As the manager: a required secret must be given, unless a source lends it.
	for _, in := range d.Inputs {
		if in.Secret && in.Required && c.Borrow == nil && (c.Secrets[in.Name] == nil || *c.Secrets[in.Name] == "") {
			return 0, errors.New(in.Name + " is required")
		}
	}
	f.widgets = append(f.widgets, c)
	return int64(100 + len(f.widgets)), nil
}
func (f *target) RemoveWidget(context.Context, int64) error { return nil }

func TestApply(t *testing.T) {
	ctx := context.Background()
	ex := existing()
	vals := map[string]string{"HOMEPAGE_VAR_SONARR_KEY": "PLANTED-sonarr", "HOMEPAGE_VAR_PVE_SECRET": "PLANTED-pve"}
	p := Make(readFiles(t), vals, ex)
	f := &target{}
	r := Apply(ctx, p, ex, Options{Vars: vals, HideOthers: true}, f)
	if len(r.Problems) > 0 {
		t.Fatalf("problems: %v", r.Problems)
	}
	if r.Cards != 2 || r.Links != 3 || r.Bookmarks != 2 || !r.Look || r.Kept < 2 {
		t.Errorf("result: %+v", r)
	}
	// The conflicts weren't ticked: Sonarr keeps the user's name, Media its columns.
	for _, st := range f.tiles {
		if st.Key == "service:1" && st.Name != "My Sonarr" {
			t.Errorf("a kept name was replaced: %+v", st)
		}
	}
	for _, g := range f.groups {
		if g.Name == "Media" {
			t.Errorf("a kept group layout was replaced: %+v", g)
		}
	}
	// Grafana isn't in the files: hidden.
	if !slices.ContainsFunc(f.tiles, func(st store.HomeTile) bool { return st.Key == "service:3" && st.Hidden != nil && *st.Hidden }) {
		t.Errorf("hide others: %+v", f.tiles)
	}
	// The keys go into the widgets (the manager seals them); the missing one is listed.
	var sonarr, pve *widgets.Config
	for i := range f.widgets {
		switch f.widgets[i].Slug {
		case "sonarr":
			sonarr = &f.widgets[i]
		case "proxmox":
			pve = &f.widgets[i]
		}
	}
	if sonarr == nil || sonarr.Secrets["key"] == nil || *sonarr.Secrets["key"] != "PLANTED-sonarr" || sonarr.Tile != "service:1" {
		t.Errorf("sonarr: %+v", sonarr)
	}
	if pve == nil || pve.Settings["token_id"] != "api@pam!homepage" || pve.Secrets["token_secret"] == nil {
		t.Errorf("proxmox: %+v", pve)
	}
	// Jellyfin's key is in a file nobody gave: left out, and listed.
	if !slices.ContainsFunc(r.KeysNeeded, func(s string) bool { return strings.Contains(s, "Jellyfin") }) {
		t.Errorf("keys needed: %v", r.KeysNeeded)
	}
	if slices.ContainsFunc(f.widgets, func(c widgets.Config) bool { return c.Slug == "jellyfin" }) {
		t.Error("a widget without its key was added")
	}
	// The info strip: the page kinds, and resources on the info tile.
	var kinds []string
	for _, h := range f.info {
		kinds = append(kinds, h.Kind)
	}
	if want := []string{"logo", "greeting", "datetime", "search", "widget"}; !slices.Equal(kinds, want) {
		t.Errorf("info: %v, want %v", kinds, want)
	}
	if !slices.ContainsFunc(f.widgets, func(c widgets.Config) bool { return c.Slug == "resources" && c.Tile == store.InfoWidgetTile }) {
		t.Errorf("resources: %+v", f.widgets)
	}
	if !strings.Contains(f.settings[home.SettingLook], `"title":"Lab home"`) {
		t.Errorf("look: %q", f.settings[home.SettingLook])
	}
}

func TestApplyOverwrite(t *testing.T) {
	ex := existing()
	p := Make(readFiles(t), nil, ex)
	f := &target{}
	Apply(context.Background(), p, ex, Options{Overwrite: []string{"tile:service:1:name", "group:Media"}}, f)
	if !slices.ContainsFunc(f.tiles, func(st store.HomeTile) bool { return st.Key == "service:1" && st.Name == "Sonarr" }) {
		t.Errorf("a ticked name wasn't replaced: %+v", f.tiles)
	}
	if !slices.ContainsFunc(f.groups, func(g store.HomeGroup) bool { return g.Name == "Media" && g.Columns == 3 && g.Tab == "Media" }) {
		t.Errorf("a ticked group wasn't replaced: %+v", f.groups)
	}
}

func TestSuggest(t *testing.T) {
	s := Suggest(map[string]string{
		"homepage.name":                "Sonarr",
		"homepage.group":               "Media",
		"homepage.icon":                "sonarr.png",
		"homepage.href":                "http://10.0.0.20:8989",
		"homepage.widget.type":         "sonarr",
		"homepage.widget.url":          "http://10.0.0.20:8989",
		"homepage.instance.other.name": "Elsewhere",
		"traefik.enable":               "true",
	}, Existing{})
	if s == nil || s.Name != "Sonarr" || s.Group != "Media" || s.Icon != "sonarr" || len(s.Widgets) != 1 ||
		s.Widgets[0].Slug != "sonarr" || !slices.Contains(s.Widgets[0].Missing, "key") {
		t.Errorf("suggest: %+v", s)
	}
	s = Suggest(map[string]string{"homepage.widgets[1].type": "glances", "homepage.widgets[0].type": "sonarr"}, Existing{})
	if s == nil || len(s.Widgets) != 2 || s.Widgets[0].Type != "sonarr" {
		t.Errorf("indexed: %+v", s)
	}
	if Suggest(map[string]string{"traefik.enable": "true"}, Existing{}) != nil {
		t.Error("labels that say nothing")
	}
}

func TestExportRoundTrip(t *testing.T) {
	key := "PLANTED-never-exported"
	files, err := Export(ExportInput{
		Cards: []ExportCard{
			{Key: "service:1", Name: "Sonarr", Group: "Media", URL: "http://10.0.0.20:8989", Icon: "sonarr", Description: "TV"},
			{Key: "link:wiki", Name: "Wiki", Group: "Infrastructure", URL: "http://10.0.0.30:3000"},
		},
		Groups: []store.HomeGroup{{Name: "Media", Columns: 3, Tab: "Media"}, {Name: "Docs", Style: "column", HideHeader: true}},
		Order:  []string{"Media", "Infrastructure", "Docs"},
		Widgets: []widgets.Config{
			{ID: 1, Tile: "service:1", Slug: "sonarr", URL: "http://10.0.0.20:8989", Settings: map[string]string{},
				SecretsSet: map[string]bool{"key": true}, Secrets: map[string]*string{"key": &key}},
			{ID: 2, Tile: store.InfoWidgetTile, Slug: "resources", Settings: map[string]string{"disk": "/"}},
		},
		Bookmarks: []store.HomeBookmark{{Group: "Docs", Name: "Code", Abbr: "CO", URL: "https://git.example.invalid/"}},
		Info: []store.HomeInfo{
			{Kind: "greeting", Settings: map[string]string{"text": "Hi"}},
			{Kind: "widget", WidgetID: 2, Settings: map[string]string{"label": "Server"}},
		},
		Look: func() home.Look { l := home.DefaultLook(); l.Title = "Exported"; l.Tabs = []string{"Media"}; return l }(),
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if strings.Contains(string(b), "PLANTED") {
			t.Errorf("%s carries a secret:\n%s", name, b)
		}
	}
	if !strings.Contains(string(files["services.yaml"]), "{{HOMEPAGE_VAR_") {
		t.Errorf("the key isn't a placeholder:\n%s", files["services.yaml"])
	}
	// Reading the export back gives the same Home.
	p := Make(Files{Services: string(files["services.yaml"]), Bookmarks: string(files["bookmarks.yaml"]),
		Widgets: string(files["widgets.yaml"]), Settings: string(files["settings.yaml"])}, nil,
		Existing{Tiles: []Tile{{Tile: home.Tile{Key: "service:1", Kind: "service", Name: "Sonarr", Category: "Media",
			URL: "http://10.0.0.20:8989", Address: "10.0.0.20:8989"}}}, Look: home.DefaultLook()})
	if len(p.Problems) > 0 {
		t.Fatalf("problems: %v", p.Problems)
	}
	if c := cardOf(p, "Sonarr"); c == nil || c.Action != "update" || c.Icon != "sonarr" || len(c.Widgets) != 1 || c.Widgets[0].Slug != "sonarr" {
		t.Errorf("Sonarr: %+v", c)
	}
	if c := cardOf(p, "Wiki"); c == nil || c.Action != "link" {
		t.Errorf("Wiki: %+v", c)
	}
	if len(p.Bookmarks) != 1 || p.Bookmarks[0].Items[0].Abbr != "CO" {
		t.Errorf("bookmarks: %+v", p.Bookmarks)
	}
	if len(p.Info) != 2 || p.Info[0].Settings["text"] != "Hi" || p.Info[1].Widget == nil || p.Info[1].Settings["label"] != "Server" {
		t.Errorf("info: %+v", p.Info)
	}
	if p.Look == nil || p.Look.Title != "Exported" || !slices.Equal(p.Look.Tabs, []string{"Media"}) {
		t.Errorf("look: %+v", p.Look)
	}
	for _, g := range p.Groups {
		if g.Name == "Docs" && (g.Layout == nil || g.Layout.Style != "column" || !g.Layout.HideHeader) {
			t.Errorf("Docs: %+v", g.Layout)
		}
		if g.Name == "Media" && (g.Layout == nil || g.Layout.Columns != 3 || g.Layout.Tab != "Media") {
			t.Errorf("Media: %+v", g.Layout)
		}
	}
}
