package home

import (
	"strconv"
	"testing"
)

func tilesByName(ts []Tile) map[string]Tile {
	m := map[string]Tile{}
	for _, t := range ts {
		m[t.Name] = t
	}
	return m
}

func ptr[T any](v T) *T { return &v }

func TestBuildFoldsOneAppPerDevice(t *testing.T) {
	in := Input{
		Services: []Service{
			{ID: 1, DeviceID: "g1", DeviceName: "proxy-01", IsGuest: true, Port: 80, Target: "http://10.0.0.12:80/", Status: "up"},
			{ID: 2, DeviceID: "g1", DeviceName: "proxy-01", IsGuest: true, Port: 443, Target: "https://10.0.0.12:443/", Insecure: true, Status: "up"},
			{ID: 3, DeviceID: "g1", DeviceName: "proxy-01", IsGuest: true, Port: 9100, Target: "http://10.0.0.12:9100/", Status: "up"},
		},
		Reads: map[string]Read{
			"service:1": {OK: true, App: "nginx-proxy-manager", IconHash: "aa"},
			"service:2": {OK: true, App: "nginx-proxy-manager"},
			"service:3": {OK: true, App: "node-exporter"},
		},
	}
	ts := Build(in)
	if len(ts) != 2 {
		t.Fatalf("want 2 tiles, got %+v", ts)
	}
	npm := tilesByName(ts)["Nginx Proxy Manager"]
	if npm.Key != "service:2" || npm.URL != "https://10.0.0.12:443/" || len(npm.Also) != 1 || npm.Also[0].Label != ":80" {
		t.Errorf("HTTPS should be the tile, HTTP the alternative: %+v", npm)
	}
	if npm.IconKey != "service:1" || npm.Category != CatNetwork {
		t.Errorf("icon from any member, category from the app: %+v", npm)
	}
	ne := tilesByName(ts)["Node Exporter"]
	if !ne.Hidden || !ne.AutoHidden {
		t.Errorf("metrics endpoint should start hidden: %+v", ne)
	}
}

func TestBuildFoldsPortForwards(t *testing.T) {
	// A router VM forwards the *arr ports to the guests that run them.
	svc := func(id int64, dev, name string, port int, ip string) Service {
		return Service{ID: id, DeviceID: dev, DeviceName: name, IsGuest: true, Port: port,
			Target: "http://" + ip + ":" + itoaPort(port) + "/", Status: "up"}
	}
	in := Input{
		Services: []Service{
			svc(1, "r", "openwrt", 7878, "10.0.9.1"), svc(2, "r", "openwrt", 8989, "10.0.9.1"),
			svc(3, "a", "radarr", 7878, "10.0.1.21"), svc(4, "a", "radarr", 9100, "10.0.1.21"),
			svc(5, "b", "sonarr", 8989, "10.0.1.48"),
		},
		Reads: map[string]Read{
			"service:1": {OK: true, App: "radarr"}, "service:2": {OK: true, App: "sonarr"},
			"service:3": {OK: true, App: "radarr"}, "service:4": {OK: true, App: "node-exporter"},
			"service:5": {OK: true}, // 401 with no realm: the guest's name says sonarr
		},
	}
	ts := Build(in)
	names := tilesByName(ts)
	if len(ts) != 3 {
		t.Fatalf("want radarr, sonarr and a hidden exporter, got %+v", ts)
	}
	r := names["Radarr"]
	if r.DeviceName != "radarr" || len(r.Also) != 1 || r.Also[0].Label != "via openwrt" {
		t.Errorf("radarr: %+v", r)
	}
	if s := names["Sonarr"]; s.DeviceName != "sonarr" || len(s.Also) != 1 {
		t.Errorf("sonarr (by its guest's name, forward folded): %+v", s)
	}
}

// A renamed guest keeps its app and its icon (decision 0142).
func TestBuildRenamedGuest(t *testing.T) {
	tiles := Build(Input{
		Services: []Service{{ID: 1, DeviceID: "s", DeviceName: "TV shows", SourceName: "sonarr", IsGuest: true, Port: 80, Target: "http://10.0.0.31/"}},
		Reads:    map[string]Read{"service:1": {OK: true}},
	})
	if len(tiles) != 1 || tiles[0].App != "sonarr" || tiles[0].DeviceName != "TV shows" {
		t.Errorf("tiles: %+v", tiles)
	}
}

func itoaPort(p int) string { return strconv.Itoa(p) }

func TestBuildNames(t *testing.T) {
	in := Input{
		Services: []Service{
			{ID: 1, DeviceID: "g", DeviceName: "shop", IsGuest: true, Port: 3000, Target: "http://10.0.0.20:3000/"},
			{ID: 2, DeviceID: "g", DeviceName: "shop", IsGuest: true, Port: 9000, Target: "http://10.0.0.20:9000/"},
			{ID: 3, DeviceID: "x", DeviceName: "Router admin page", Name: "Router admin", Port: 80, Target: "http://10.0.0.1/"},
			{ID: 4, DeviceID: "s1", DeviceName: "sonarr", IsGuest: true, Port: 8989, Target: "http://10.0.0.31:8989/"},
			{ID: 5, DeviceID: "s2", DeviceName: "sonarr-4k", IsGuest: true, Port: 8989, Target: "http://10.0.0.32:8989/"},
			{ID: 6, DeviceID: "p", DeviceName: "media", IsGuest: true, Port: 32400, Target: "https://10.0.0.40:32400/"},
		},
		Reads: map[string]Read{
			"service:1": {OK: true, Title: "corner-shop"}, "service:2": {OK: true},
			"service:3": {OK: true, App: "openwrt"},
			"service:4": {OK: true, App: "sonarr"}, "service:5": {OK: true, App: "sonarr"},
			"service:6": {OK: true, App: "plex"},
		},
	}
	names := tilesByName(Build(in))
	for _, n := range []string{"corner-shop", "shop · :9000", "Router admin", "Sonarr · sonarr", "Sonarr · sonarr-4k", "Plex"} {
		if _, ok := names[n]; !ok {
			t.Errorf("no tile %q in %v", n, keys(names))
		}
	}
	if names["Router admin"].App != "openwrt" {
		t.Error("a config service keeps its name and still gets its app")
	}
	if u := names["Plex"].URL; u != "https://10.0.0.40:32400/web" {
		t.Errorf("plex opens on /web: %s", u)
	}
}

func keys(m map[string]Tile) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestBuildSources(t *testing.T) {
	in := Input{
		Services: []Service{{ID: 1, DeviceID: "nas-vm", DeviceName: "nas", Port: 443, Target: "https://10.0.0.20:443/", Status: "up"}},
		Sources: []Source{
			{Name: "pve-01", Kind: "proxmox", URL: "https://10.0.0.10:8006", Status: "up"},
			{Name: "nas", Kind: "truenas", URL: "wss://10.0.0.20", Status: "up"}, // the same UI as service 1
			{Name: "gw", Kind: "unifi", URL: "10.0.0.1", Status: "down"},
		},
		Reads: map[string]Read{"source:pve-01": {OK: true, IconHash: "bb"}},
	}
	ts := Build(in)
	names := tilesByName(ts)
	if len(ts) != 3 {
		t.Fatalf("want 3 tiles, got %+v", ts)
	}
	pve := names["Proxmox VE"]
	if pve.Kind != "source" || pve.URL != "https://10.0.0.10:8006/" || pve.IconKey != "source:pve-01" || pve.Status != "up" {
		t.Errorf("proxmox: %+v", pve)
	}
	if n := names["TrueNAS"]; n.Kind != "service" || n.ServiceID != 1 {
		t.Errorf("a source's UI that is a service stays the service: %+v", n)
	}
	if g := names["UniFi"]; g.URL != "https://10.0.0.1/" || g.Status != "down" {
		t.Errorf("unifi: %+v", g)
	}
}

func TestBuildAppliesChoices(t *testing.T) {
	in := Input{
		Services: []Service{
			{ID: 1, DeviceID: "g", DeviceName: "mon", Port: 3000, Target: "http://10.0.0.5:3000/"},
			{ID: 2, DeviceID: "g", DeviceName: "mon", Port: 9090, Target: "http://10.0.0.5:9090/"},
			{ID: 3, DeviceID: "g", DeviceName: "mon", Port: 9100, Target: "http://10.0.0.5:9100/"},
			{ID: 4, DeviceID: "h", DeviceName: "web", Port: 80, Target: "http://10.0.0.6/"},
			{ID: 5, DeviceID: "h", DeviceName: "web", Port: 443, Target: "https://10.0.0.6/"},
		},
		Reads: map[string]Read{
			"service:1": {App: "grafana"}, "service:2": {App: "prometheus"}, "service:3": {App: "node-exporter"},
			"service:4": {App: "homepage"}, "service:5": {App: "homepage"},
		},
		Choices: []Choice{
			{Key: "service:1", Name: "Dashboards", Category: "Mine", Position: 2},
			{Key: "service:2", Hidden: ptr(true)},
			{Key: "service:3", Hidden: ptr(false)},
			{Key: "service:4", Pinned: true}, // stored when :80 was the tile; :443 is now
			{Key: "link:1", Name: "Wiki", URL: "https://wiki.example.com", Category: "Docs", Manual: true, Position: 1},
		},
	}
	ts := Build(in)
	if ts[0].Name != "Homepage" || !ts[0].Pinned || ts[0].Key != "service:4" {
		t.Errorf("pinned first, under the key that holds the choice: %+v", ts[0])
	}
	if ts[1].Kind != "link" || ts[1].Name != "Wiki" || ts[1].Category != "Docs" {
		t.Errorf("then by position: %+v", ts[1])
	}
	if ts[2].Name != "Dashboards" || !ts[2].Renamed || ts[2].Category != "Mine" || !ts[2].Recat {
		t.Errorf("renamed: %+v", ts[2])
	}
	names := tilesByName(ts)
	if !names["Prometheus"].Hidden || names["Node Exporter"].Hidden {
		t.Errorf("hidden choices: %+v / %+v", names["Prometheus"], names["Node Exporter"])
	}
}

// A link added by hand gets the app it opens (its icon and widgets follow), and keeps its own name.
func TestBuildRecognisesLinks(t *testing.T) {
	ts := Build(Input{Choices: []Choice{
		{Key: "link:1", Name: "House", URL: "http://homeassistant.lan:8123", Manual: true},
		{Key: "link:2", Name: "Router admin", URL: "https://10.0.0.1", Manual: true},
	}})
	byKey := map[string]Tile{}
	for _, x := range ts {
		byKey[x.Key] = x
	}
	if x := byKey["link:1"]; x.Kind != "link" || x.App != "home-assistant" || x.AppName != "Home Assistant" || x.Name != "House" {
		t.Errorf("recognised link: %+v", x)
	}
	if x := byKey["link:2"]; x.App != "" || x.AppName != "" {
		t.Errorf("unrecognised link: %+v", x)
	}
}

// A link whose page was read is the app the page is, whatever it's called, and shows the page's own icon.
func TestBuildLinkFromItsPage(t *testing.T) {
	ts := Build(Input{
		Choices: []Choice{{Key: "link:1", Name: "House", URL: "http://10.0.0.20:8123", Manual: true}},
		Reads:   map[string]Read{"link:1": {OK: true, App: "home-assistant", Title: "Home Assistant", IconHash: "ab12"}},
	})
	if len(ts) != 1 || ts[0].App != "home-assistant" || ts[0].IconKey != "link:1" || ts[0].IconHash != "ab12" || ts[0].Name != "House" {
		t.Errorf("%+v", ts)
	}
}

// TestBuildProxiedNames: names kept with their proxy are apps of their own, never the proxy's port forwards (decision 0169).
func TestBuildProxiedNames(t *testing.T) {
	name := func(id int64, dev, host string) Service {
		return Service{ID: id, DeviceID: dev, DeviceName: dev, Host: host, Port: 443, Target: "https://" + host + "/"}
	}
	ts := Build(Input{
		Services: []Service{name(1, "caddy", "sonarr.example.com"), name(2, "caddy", "radarr.example.com"), name(3, "caddy", "who.example.com"), name(4, "sonarr-4k", "sonarr-4k.example.com")},
		Reads:    map[string]Read{"service:1": {OK: true, App: "sonarr"}, "service:2": {OK: true, App: "radarr"}, "service:4": {OK: true, App: "sonarr"}},
	})
	if len(ts) != 4 {
		t.Fatalf("cards %v", keys(tilesByName(ts)))
	}
	if x := tilesByName(ts)["who.example.com"]; x.URL != "https://who.example.com/" || x.App != "" {
		t.Errorf("an app nobody knows %+v", x)
	}
}

// TestBuildClusterNames: an app of a cluster is opened by its name; several names, or a port besides, are one card (decision 0143).
func TestBuildClusterNames(t *testing.T) {
	name := func(id int64, dev, guest, host string) Service {
		return Service{ID: id, DeviceID: dev, DeviceName: "media/" + guest, SourceName: guest, IsGuest: true, Host: host, Port: 443, Target: "https://" + host + "/"}
	}
	tiles := tilesByName(Build(Input{
		Services: []Service{name(1, "j", "jellyfin", "tv.example.com"), name(2, "j", "jellyfin", "films.example.com"), name(3, "s", "corner-shop", "shop.example.com"),
			name(4, "g", "grafana", "graphs.example.com"), {ID: 5, DeviceID: "g", DeviceName: "media/grafana", SourceName: "grafana", IsGuest: true, Port: 30300, Target: "http://10.0.0.11:30300/"}},
		Reads: map[string]Read{"service:4": {OK: true, App: "grafana"}, "service:5": {OK: true, App: "grafana"}},
	}))
	if len(tiles) != 3 {
		t.Fatalf("cards %v", keys(tiles))
	}
	if x := tiles["Jellyfin"]; x.URL != "https://tv.example.com/" || x.Domain != "tv.example.com" || len(x.Also) != 1 || x.Also[0].Label != "films.example.com" {
		t.Errorf("two names %+v", x)
	}
	if x := tiles["shop.example.com"]; x.URL != "https://shop.example.com/" || x.Address != "shop.example.com" || len(x.Also) != 0 {
		t.Errorf("an app nobody knows %+v", x)
	}
	if x := tiles["Grafana"]; x.URL != "https://graphs.example.com/" || len(x.Also) != 1 || x.Also[0].Label != ":30300" {
		t.Errorf("a name and a port %+v", x)
	}
}

// The wall YAML can point a discovered card somewhere else than the found
// address (a reverse-proxy front door). An override equal to the found
// address means "keep following discovery".
func TestBuildURLOverride(t *testing.T) {
	in := Input{
		Services: []Service{{ID: 1, DeviceName: "media", Port: 8989, Target: "http://10.0.0.20:8989/"}},
		Reads:    map[string]Read{"service:1": {OK: true}},
	}
	both := func(url string) Input {
		c := in
		c.Choices = []Choice{{Key: "service:1", URL: url}}
		return c
	}
	if got := Build(both("https://door.example/")); got[0].URL != "https://door.example/" || got[0].Found != "http://10.0.0.20:8989/" {
		t.Errorf("override ignored: %+v", got[0])
	}
	if got := Build(both("http://10.0.0.20:8989/"))[0].URL; got != "http://10.0.0.20:8989/" {
		t.Errorf("found address pinned wrong: %q", got)
	}
	if got := Build(in)[0].URL; got != "http://10.0.0.20:8989/" {
		t.Errorf("plain discovery: %q", got)
	}
	// The freeze this feature had to avoid: url: was taken out, the stored click
	// target came back empty, and discovery later moved the app. The card opens
	// the new address — nothing old is left behind to read as an override.
	moved := Input{
		Services: []Service{{ID: 1, DeviceName: "media", Port: 8989, Target: "http://10.0.0.21:8989/"}},
		Reads:    in.Reads,
		Choices:  []Choice{{Key: "service:1"}},
	}
	if got := Build(moved)[0]; got.URL != "http://10.0.0.21:8989/" || got.Found != "" {
		t.Errorf("a cleared click target froze the old address: %+v", got)
	}
}
