package homearrange

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeimport"
	"github.com/Bestbow35/rackward/internal/homeyaml"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// tile is a card Rackward found: "service:N" on a device, its app recognised when app isn't "".
func tile(key, name, cat, dev, app, addr string) homeimport.Tile {
	t := home.Tile{Key: key, Kind: "service", Name: name, Category: cat, DeviceID: dev, App: app, Address: addr,
		URL: "http://" + addr + "/"}
	if dev != "" {
		t.DeviceName = strings.ToLower(strings.ReplaceAll(dev, "dev", "host-"))
	}
	if app != "" {
		t.AppName = name
	}
	return homeimport.Tile{Tile: t}
}

func link(key, name, cat string) homeimport.Tile {
	st := store.HomeTile{Key: key, Name: name, Category: cat, URL: "https://" + strings.ToLower(name) + ".example.invalid", Manual: true}
	return homeimport.Tile{Tile: home.Tile{Key: key, Kind: "link", Name: name, Category: cat, URL: st.URL}, Stored: &st}
}

func widget(id int64, tile, slug string, fields ...string) widgets.Config {
	w := widgets.Config{ID: id, Tile: tile, Slug: slug, Settings: map[string]string{}, Fields: []widgets.FieldChoice{},
		Custom: []widgets.Custom{}, Interval: 60, Position: int(id)}
	for _, f := range fields {
		w.Fields = append(w.Fields, widgets.FieldChoice{Key: f})
	}
	return w
}

func borrow(tile, slug, name string) Suggestion {
	return Suggestion{Tile: tile, Slug: slug, Borrow: &widgets.BorrowRef{From: "source", Name: name}}
}

// layout is the groups' widths, layouts and columns, and each one's shown cards in order with their spans.
func layout(d *homeyaml.Doc) []string {
	var out []string
	var walk func(gs []homeyaml.Group, in string)
	walk = func(gs []homeyaml.Group, in string) {
		for _, g := range gs {
			var cards []string
			for _, c := range g.Cards {
				switch {
				case c.Hidden:
				case c.Span > 1:
					cards = append(cards, fmt.Sprintf("%s×%d", c.Name, c.Span))
				default:
					cards = append(cards, c.Name)
				}
			}
			out = append(out, fmt.Sprintf("%s%s %s %s %d: %s", in, g.Name, g.Width, g.Layout, g.Columns, strings.Join(cards, ",")))
			walk(g.Groups, in+"  ")
		}
	}
	walk(*d.Groups, "")
	return out
}

func TestArrange(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ex      homeimport.Existing
		sug     []Suggestion
		want    []string // layout
		reasons []string
	}{{
		name: "small groups share a row by their size, cards side by side",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "Grafana", "Monitoring", "dev1", "grafana", "10.0.0.11:3000"),
			tile("service:2", "Sonarr", "Downloads", "dev2", "sonarr", "10.0.0.12:8989"),
			tile("service:3", "Radarr", "Downloads", "dev2", "radarr", "10.0.0.12:7878"),
			tile("service:4", "Lidarr", "Downloads", "dev2", "lidarr", "10.0.0.12:8686"),
		}},
		want: []string{"Downloads 3/4 row 3: Sonarr,Radarr,Lidarr", "Monitoring 1/4 row 1: Grafana"},
	}, {
		name: "a group of four takes the row, as many as fit; a lone small group after it too",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "A1", "Apps", "dev1", "a1", "10.0.0.11:81"),
			tile("service:2", "A2", "Apps", "dev1", "a2", "10.0.0.11:82"),
			tile("service:3", "A3", "Apps", "dev1", "a3", "10.0.0.11:83"),
			tile("service:4", "A4", "Apps", "dev1", "a4", "10.0.0.11:84"),
			tile("service:5", "B1", "Tools", "dev2", "b1", "10.0.0.12:81"),
			tile("service:6", "B2", "Tools", "dev2", "b2", "10.0.0.12:82"),
		}, Groups: []store.HomeGroup{{Name: "Apps", Columns: 2, Width: 6, Position: 1}, {Name: "Tools", Position: 2}}},
		want: []string{"Apps full row 0: A1,A2,A3,A4", "Tools full row 0: B1,B2"},
	}, {
		name: "four small groups share a row in quarters, stacked where their cards don't fit",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "A", "G1", "dev1", "a", "10.0.0.11:81"),
			tile("service:2", "B", "G2", "dev1", "b", "10.0.0.11:82"),
			tile("service:3", "C", "G3", "dev1", "c", "10.0.0.11:83"),
			tile("service:4", "D1", "G4", "dev1", "d1", "10.0.0.11:84"),
			tile("service:5", "D2", "G4", "dev1", "d2", "10.0.0.11:85"),
			tile("service:6", "E", "G5", "dev1", "e", "10.0.0.11:86"),
		}},
		want: []string{"G1 1/4 row 1: A", "G2 1/4 row 1: B", "G3 1/4 row 1: C", "G4 1/4 column 0: D1,D2", "G5 full row 0: E"},
	}, {
		name: "a tab starts a new row",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "A", "G1", "dev1", "a", "10.0.0.11:81"),
			tile("service:2", "B", "G2", "dev1", "b", "10.0.0.11:82"),
		}, Groups: []store.HomeGroup{{Name: "G1", Position: 1}, {Name: "G2", Position: 2, Tab: "Media"}}},
		want: []string{"G1 full row 0: A", "G2 full row 0: B"},
	}, {
		name: "a section takes the row; its groups share it",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "A", "G1", "dev1", "a", "10.0.0.11:81"),
			tile("service:2", "B", "G2", "dev1", "b", "10.0.0.11:82"),
		}, Groups: []store.HomeGroup{{Name: "Lab", Position: 1, Width: 6}, {Name: "G1", Parent: "Lab", Position: 2},
			{Name: "G2", Parent: "Lab", Position: 3}}},
		want: []string{"Lab full  0: ", "  G1 1/2 row 1: A", "  G2 1/2 row 1: B"},
	}, {
		name: "a section's own wide cards get even columns too",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "Radarr", "Lab", "dev1", "radarr", "10.0.0.11:7878"),
			tile("service:2", "A", "G1", "dev1", "a", "10.0.0.11:81"),
		}, Widgets: []widgets.Config{widget(1, "service:1", "radarr")},
			Groups: []store.HomeGroup{{Name: "Lab", Position: 1}, {Name: "G1", Parent: "Lab", Position: 2}}},
		want: []string{"Lab full row 4: Radarr×2", "  G1 full row 0: A"},
	}, {
		name: "cards with widgets first, wide ones first; four figures or more make a wide card, unless the user set the width",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "Plain", "Apps", "dev1", "plain", "10.0.0.11:81"),
			tile("service:2", "Sonarr", "Apps", "dev1", "sonarr", "10.0.0.11:8989"),   // 3 figures
			tile("service:3", "Radarr", "Apps", "dev1", "radarr", "10.0.0.11:7878"),   // 4 figures
			tile("service:4", "Chosen", "Apps", "dev1", "radarr2", "10.0.0.11:7879"),  // 2 figures chosen
			tile("service:5", "Plex", "Apps", "dev1", "plex", "10.0.0.11:32400"),      // 4, but set to 3 wide
			tile("service:6", "Proxmox", "Apps", "dev1", "proxmox", "10.0.0.11:8006"), // 4, but hidden
		}, Widgets: []widgets.Config{widget(1, "service:2", "sonarr"), widget(2, "service:3", "radarr"),
			widget(3, "service:4", "radarr", "wanted", "queued"), widget(4, "service:5", "plex"), widget(5, "service:6", "proxmox")}},
		want: []string{"Apps full row 4: Radarr×2,Plex×3,Sonarr,Chosen,Plain"},
	}, {
		name: "extra ports on a device with a recognised app are hidden, each with its reason",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "Proxmox", "Infra", "dev1", "proxmox", "10.0.0.11:8006"),
			tile("service:2", "pve :3128", "Infra", "dev1", "", "10.0.0.11:3128"),
			tile("service:3", "nas :5000", "Infra", "dev2", "", "10.0.0.12:5000"),      // no app on its device
			tile("service:4", "pve :111", "Infra", "dev1", "", "10.0.0.11:111"),        // shown by the user
			tile("service:5", "pve :22", "Infra", "dev1", "", "10.0.0.11:22"),          // pinned
			tile("service:6", "pve :9100", "Infra", "dev1", "", "10.0.0.11:9100"),      // hidden already
			tile("service:7", "Grafana", "Infra", "dev1", "grafana", "10.0.0.11:3000"), // an app: never hidden
			link("link:1", "Wiki", "Infra"),
		}},
		want: []string{"Infra full row 0: Proxmox,nas :5000,pve :111,pve :22,Grafana,Wiki"},
		reasons: []string{
			"Hide pve :3128: port 3128 on host-1, which already has Grafana and Proxmox. Show it again from Hidden cards.",
		},
	}, {
		name: "suggested widgets only where a source lends the login, on shown cards without one",
		ex: homeimport.Existing{Tiles: []homeimport.Tile{
			tile("service:1", "Sonarr", "Apps", "dev1", "sonarr", "10.0.0.11:8989"),
			tile("service:2", "Radarr", "Apps", "dev1", "radarr", "10.0.0.11:7878"),
			tile("service:3", "Plex", "Apps", "dev1", "plex", "10.0.0.11:32400"),
			tile("service:4", "Pi-hole", "Apps", "dev1", "pihole", "10.0.0.11:80"),
		}, Widgets: []widgets.Config{widget(1, "service:2", "radarr", "wanted")}},
		sug: []Suggestion{borrow("service:1", "sonarr", "sonarr-01"), borrow("service:2", "radarr", "radarr-01"),
			{Tile: "service:3", Slug: "plex"}, borrow("service:4", "nope", "x"), borrow("service:9", "sonarr", "gone")},
		want:    []string{"Apps full row 0: Sonarr,Radarr,Plex,Pi-hole"},
		reasons: []string{"Add a Sonarr widget to Sonarr: it uses the login sonarr-01 already has, no key to type."},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			// The test's stored choices.
			for i := range tc.ex.Tiles {
				tl := &tc.ex.Tiles[i]
				switch tl.Name {
				case "Plex":
					if strings.HasPrefix(tc.name, "cards with widgets") {
						tl.Stored = &store.HomeTile{Key: tl.Key, Span: 3}
					}
				case "Proxmox":
					tl.Hidden = strings.HasPrefix(tc.name, "cards with widgets")
				case "pve :111":
					f := false
					tl.Stored = &store.HomeTile{Key: tl.Key, Hidden: &f}
				case "pve :22":
					tl.Pinned = true
				case "pve :9100":
					tl.Hidden, tl.AutoHidden = true, true
				}
			}
			tc.ex.Look = home.DefaultLook()
			p := Arrange(tc.ex, tc.sug)
			if got := layout(p.Doc); !slices.Equal(got, tc.want) {
				t.Errorf("layout:\n got %q\nwant %q", got, tc.want)
			}
			if !slices.Equal(p.Reasons, tc.reasons) {
				t.Errorf("reasons:\n got %q\nwant %q", p.Reasons, tc.reasons)
			}
			if p.Doc.Page != nil || p.Doc.Info != nil {
				t.Error("the page or the info strip is in the proposal")
			}
			// The same every time.
			if again := Arrange(tc.ex, tc.sug); !reflect.DeepEqual(again, p) {
				t.Error("two runs differ")
			}
			// It checks as a document: no problem, nothing it would skip.
			pl := homeyaml.Check(p.Doc, tc.ex, nil)
			if len(pl.Problems) > 0 || len(pl.Warnings) > 0 {
				t.Errorf("check: %+v %+v", pl.Problems, pl.Warnings)
			}
		})
	}
}

// What the user set stays: names, icons, colours, descriptions, addresses and groups; and the groups' order.
func TestArrangeKeepsWhatTheUserSet(t *testing.T) {
	st := store.HomeTile{Key: "service:2", Name: "My shows", Icon: "upload", Color: "#2255aa", ColorStyle: "solid", Description: "Mine", Category: "Desk"}
	ex := homeimport.Existing{Tiles: []homeimport.Tile{
		tile("service:1", "Proxmox", "Infra", "dev1", "proxmox", "10.0.0.11:8006"),
		tile("service:2", "My shows", "Desk", "dev1", "sonarr", "10.0.0.11:8989"),
		tile("service:3", "pve :3128", "Infra", "dev1", "", "10.0.0.11:3128"),
		link("link:1", "Wiki", "Desk"),
	}, Widgets: []widgets.Config{widget(1, "service:2", "sonarr")},
		Groups: []store.HomeGroup{{Name: "Desk", Position: 1}, {Name: "Infra", Position: 2}}, Look: home.DefaultLook()}
	ex.Tiles[1].Stored = &st
	before := homeyaml.Current(ex)
	p := Arrange(ex, []Suggestion{borrow("service:1", "proxmox", "pve-01")})
	type card struct{ group, name, icon, color, style, desc, url string }
	cards := func(d *homeyaml.Doc) []card {
		var out []card
		for _, g := range *d.Groups {
			for _, c := range g.Cards {
				out = append(out, card{g.Name, c.Name, c.Icon, c.Color, c.ColorStyle, c.Description, c.URL})
			}
		}
		slices.SortFunc(out, func(a, b card) int { return strings.Compare(a.name, b.name) })
		return out
	}
	if a, b := cards(before), cards(p.Doc); !slices.Equal(a, b) {
		t.Errorf("cards changed:\n%+v\n%+v", a, b)
	}
	var order []string
	for _, g := range *p.Doc.Groups {
		order = append(order, g.Name)
	}
	if !slices.Equal(order, []string{"Desk", "Infra"}) {
		t.Errorf("groups' order: %v", order)
	}
	pl := homeyaml.Check(p.Doc, ex, nil)
	all := strings.Join(pl.Changes, "\n")
	if len(pl.Problems) > 0 || len(pl.Warnings) > 0 {
		t.Fatalf("check: %+v %+v", pl.Problems, pl.Warnings)
	}
	for _, bad := range []string{"name", "icon", "color", "description", "url", "removed", "moved to"} {
		if strings.Contains(strings.ToLower(all), bad) {
			t.Errorf("a change says %q:\n%s", bad, all)
		}
	}
	for _, want := range []string{"hidden", "a new proxmox widget"} {
		if !strings.Contains(strings.ToLower(all), want) {
			t.Errorf("no change says %q:\n%s", want, all) // the words homeyaml.Check uses
		}
	}
}
