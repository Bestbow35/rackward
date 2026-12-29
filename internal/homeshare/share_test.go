package homeshare

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/homeyaml"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// fake is a Target for Check only: it applies nothing.
type fake struct{ homeyaml.Target }

func (fake) CheckInfo(string, map[string]string) error { return nil }
func (fake) CheckWidget(int64, widgets.Config) error   { return nil }

func tile(key, kind, app, name, group, url string) homeimport.Tile {
	return homeimport.Tile{Tile: home.Tile{Key: key, Kind: kind, App: app, AppName: name, Name: name, Category: group, URL: url,
		DeviceName: "nas-private-01", Address: "10.66.0.9"}}
}

// A Home full of things that must never be shared.
func private() homeimport.Existing {
	look := home.DefaultLook()
	look.Title, look.Wallpaper, look.CardSize, look.Tabs = "Smithfield family lab", "dusk", "lg", []string{"Media"}
	plexStored := store.HomeTile{Key: "service:68", Name: "Grandma's movies", Description: "ask jdoe-secret first", Span: 2}
	link := store.HomeTile{Key: "link:1", Name: "Router admin", URL: "https://router.smithfield.example.com/", Manual: true}
	ex := homeimport.Existing{
		Tiles: []homeimport.Tile{
			tile("service:68", "service", "plex", "Grandma's movies", "Media", "http://10.66.0.21:32400/web"),
			tile("service:70", "service", "radarr", "Radarr", "Downloads", "http://radarr.smithfield.example.com/"),
			tile("service:71", "service", "", "mystery-box :9000", "Other", "http://10.66.0.30:9000/"),
			tile("source:core-switch-smithfield", "source", "unifi", "UniFi", "Network", "https://10.66.0.1/"),
			{Tile: home.Tile{Key: "link:1", Kind: "link", Name: "Router admin", Category: "Media", URL: "https://router.smithfield.example.com/"},
				Stored: &link},
		},
		Widgets: []widgets.Config{{ID: 3, Tile: "service:68", Slug: "plex", URL: "http://10.66.0.21:32400",
			Settings: map[string]string{"user": "jdoe-secret"}, SecretsSet: map[string]bool{"token": true},
			Fields: []widgets.FieldChoice{}, Custom: []widgets.Custom{}, Interval: 60, Position: 1}},
		Groups:    []store.HomeGroup{{Name: "Media", Position: 1, Width: 8, Style: "row", Columns: 3, Tab: "Media"}},
		Bookmarks: []store.HomeBookmark{{ID: 1, Group: "Media", Name: "Bank", URL: "https://bank.smithfield.example.com"}},
		Info:      []store.HomeInfo{{ID: 1, Kind: "greeting", Settings: map[string]string{"text": "Hi Smithfields"}}},
		Look:      look,
	}
	ex.Tiles[0].Stored = &plexStored
	return ex
}

// The export has the layout and nothing else: no address, domain, device, source or card name, key, link, bookmark,
// widget setting, note or title. Read back, it lays over the same Home without a change.
func TestExportIsSafe(t *testing.T) {
	ex := private()
	b, err := Export(ex)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, bad := range []string{"10.66.", "smithfield", "Smithfield", "nas-private", "core-switch", "Grandma", "jdoe",
		"mystery", "Router admin", "Bank", "service:", "source:", "link:", "token", "32400", "Hi "} {
		if strings.Contains(text, bad) {
			t.Errorf("the export holds %q:\n%s", bad, text)
		}
	}
	for _, want := range []string{"rackward: layout/1", "app: plex", "app: radarr", "app: unifi", "name: Media", "background: dusk", "card_size: lg"} {
		if !strings.Contains(text, want) {
			t.Errorf("the export lacks %q:\n%s", want, text)
		}
	}
	f, err := Read(b)
	if err != nil {
		t.Fatal(err)
	}
	doc, rep := Propose(f, ex)
	p := homeyaml.Check(doc, ex, fake{})
	if len(p.Changes) != 0 || len(p.Problems) != 0 {
		t.Errorf("its own layout over the same Home: changes %v, problems %v", p.Changes, p.Problems)
	}
	if len(rep.Matched) != 3 || len(rep.Missing) != 0 {
		t.Errorf("report: %+v", rep)
	}
}

// Another Home: apps match by app, in page order; an app it lacks is missing; its other cards stay; its title stays.
func TestImportMatchesByApp(t *testing.T) {
	file := []byte(`rackward: layout/1
page:
  card_size: sm
  background: tide
groups:
  - name: Watch
    width: full
    cards:
      - app: sonarr
        span: 2
      - app: plex
      - app: sonarr
  - name: Fetch
    section: Watch
    cards:
      - app: lidarr
`)
	f, err := Read(file)
	if err != nil {
		t.Fatal(err)
	}
	ex := homeimport.Existing{Tiles: []homeimport.Tile{
		tile("service:1", "service", "plex", "Plex", "Media", "http://10.0.0.21:32400/"),
		tile("service:2", "service", "sonarr", "Sonarr", "Downloads", "http://10.0.0.22:8989/"),
		tile("service:3", "service", "sonarr", "Sonarr 4K", "Downloads", "http://10.0.0.23:8989/"),
		tile("service:4", "service", "grafana", "Grafana", "Monitoring", "http://10.0.0.24:3000/"),
	}, Look: home.DefaultLook()}
	ex.Look.Title = "Mine"
	doc, rep := Propose(f, ex)
	if strings.Join(rep.Matched, ", ") != "Sonarr → Watch, Plex → Watch, Sonarr 4K → Watch" ||
		strings.Join(rep.Missing, ", ") != "Lidarr" || strings.Join(rep.Staying, ", ") != "Grafana" {
		t.Errorf("report: %+v", rep)
	}
	if doc.Page.Title != "Mine" || doc.Page.CardSize != "sm" || doc.Page.Wallpaper != "tide" {
		t.Errorf("page: %+v", doc.Page.Look)
	}
	p := homeyaml.Check(doc, ex, fake{})
	if len(p.Problems) != 0 || len(p.Changes) == 0 {
		t.Fatalf("plan: changes %v, problems %v", p.Changes, p.Problems)
	}
	gs := *doc.Groups
	if gs[0].Name != "Watch" || len(gs[0].Cards) != 3 || gs[0].Cards[0].Key != "service:2" || gs[0].Cards[0].Span != 2 ||
		len(gs[0].Groups) != 1 || gs[0].Groups[0].Name != "Fetch" {
		t.Errorf("groups: %+v", gs)
	}
}

// Untrusted: anything but the format is refused, before it reaches Home.
func TestReadIsStrict(t *testing.T) {
	for name, text := range map[string]string{
		"empty":         "",
		"no kind":       "groups: []\n",
		"another kind":  "rackward: layout/9\ngroups: []\n",
		"unknown field": "rackward: layout/1\ngroups: []\nwidgets: []\n",
		"card url":      "rackward: layout/1\ngroups:\n  - name: A\n    cards:\n      - app: plex\n        url: http://10.0.0.1/\n",
		"bad app":       "rackward: layout/1\ngroups:\n  - name: A\n    cards:\n      - app: \"../x\"\n",
		"two docs":      "rackward: layout/1\ngroups: []\n---\nrackward: layout/1\n",
		"no name":       "rackward: layout/1\ngroups:\n  - cards: []\n",
		"title":         "rackward: layout/1\npage:\n  title: Mine\ngroups: []\n",
		"too big":       "rackward: layout/1\n#" + strings.Repeat("x", MaxSize) + "\n",
	} {
		if _, err := Read([]byte(text)); err == nil {
			t.Errorf("%s: read", name)
		}
	}
}
