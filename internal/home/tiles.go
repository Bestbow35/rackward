package home

import (
	"cmp"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Service is a web service as the start page needs it.
type Service struct {
	ID         int64
	DeviceID   string
	DeviceName string
	SourceName string // the name its source gives the device: what says which app a guest runs ("" = DeviceName)
	IsGuest    bool   // a VM or container: its name may say which app it runs
	Name       string // the user's name for a service from the config ("" for discovered ones)
	Host       string // checked by its domain name (decisions 0143, 0169): what its card is called when nothing says the app
	Port       int
	Target     string // the check target URL
	Insecure   bool   // HTTPS whose certificate doesn't verify
	Status     string // up | down | unknown | paused
	Uptime24h  *float64
	LatencyMS  *float64
	// Domain is the URL a reverse proxy or tunnel serves this service at
	// (M11), "" if none: the tile opens it, the address becomes an alternative.
	Domain string
}

// Source is a source's web UI.
type Source struct {
	Name     string
	Kind     string
	URL      string
	Insecure bool
	Status   string // up | down | unknown
}

// Read is what a service's page answered (store.WebIdent, without the icon).
type Read struct {
	OK       bool
	App      string
	Title    string
	IconHash string
}

// Choice is the user's choices for a tile, or a link added by hand.
type Choice struct {
	Key      string
	Name     string
	Category string
	URL      string
	Hidden   *bool
	Pinned   bool
	Position int
	Manual   bool
}

// Input is everything a start page is built from.
type Input struct {
	Services []Service
	Sources  []Source
	Reads    map[string]Read // by key: "service:<id>" | "source:<name>"
	Choices  []Choice
	// NewHidden hides a found card without a choice: a layout that keeps
	// cards found after it was made hidden (decision 0109).
	NewHidden bool
}

// Alt is another address of the same tile.
type Alt struct {
	URL   string `json:"url"`
	Label string `json:"label"` // ":80", "via openwrt"
}

// Tile is one app on the start page.
type Tile struct {
	Key        string   `json:"key"`
	Kind       string   `json:"kind"` // service | source | link (added by hand) | card (the same without a URL: it only holds widgets)
	Name       string   `json:"name"`
	App        string   `json:"app,omitempty"` // fingerprint slug
	AppName    string   `json:"app_name,omitempty"`
	Category   string   `json:"category"`
	URL        string   `json:"url"`
	IconKey    string   `json:"icon_key,omitempty"` // a read with an icon
	IconHash   string   `json:"icon_hash,omitempty"`
	Status     string   `json:"status"` // up | down | unknown | paused | "" (links)
	Uptime24h  *float64 `json:"uptime_24h"`
	LatencyMS  *float64 `json:"latency_ms"`
	DeviceID   string   `json:"device_id,omitempty"`
	DeviceName string   `json:"device_name,omitempty"`
	Address    string   `json:"address,omitempty"` // host:port
	Domain     string   `json:"domain,omitempty"`  // the proxied name it opens on (M11)
	ServiceID  int64    `json:"service_id,omitempty"`
	Insecure   bool     `json:"insecure,omitempty"`
	Also       []Alt    `json:"also,omitempty"`
	Found      string   `json:"-"` // the discovered address, once an override replaced it
	Hidden     bool     `json:"hidden"`
	AutoHidden bool     `json:"auto_hidden,omitempty"` // hidden by default (a metrics endpoint)
	Pinned     bool     `json:"pinned"`
	Position   int      `json:"position"`
	Renamed    bool     `json:"renamed,omitempty"`
	Recat      bool     `json:"custom_category,omitempty"` // the user chose the category
	Members    []string `json:"members,omitempty"`         // every key folded into this tile
}

// member is one service or source before folding.
type member struct {
	key      string
	kind     string
	app      *App
	name     string // from the page title ("" = none)
	named    bool   // name is the user's (a service from the config)
	url      string
	host     string
	port     int
	insecure bool
	status   string
	uptime   *float64
	latency  *float64
	devID    string
	devName  string
	srcName  string // its source's name for the device
	guest    bool
	svcID    int64
	iconKey  string
	iconHash string
	domain   string
	label    string // Service.Host
}

// Build makes the start page (decision 0024): one tile per app per device,
// port forwards folded into the app they reach, the user's choices applied.
// Tiles come sorted: pinned first, then by position, category and name.
func Build(in Input) []Tile {
	var ms []member
	for _, s := range in.Services {
		u, err := url.Parse(s.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		m := member{key: "service:" + strconv.FormatInt(s.ID, 10), kind: "service", url: s.Target,
			host: u.Hostname(), port: portOf(u), insecure: s.Insecure, status: s.Status, uptime: s.Uptime24h,
			latency: s.LatencyMS, devID: s.DeviceID, devName: s.DeviceName, srcName: cmp.Or(s.SourceName, s.DeviceName), guest: s.IsGuest, svcID: s.ID,
			name: s.Name, named: s.Name != "", domain: s.Domain, label: s.Host}
		if r, ok := in.Reads[m.key]; ok {
			m.app = AppBySlug(r.App)
			if m.app == nil && !m.named {
				m.name = NameFromTitle(r.Title)
			}
			if r.IconHash != "" {
				m.iconKey, m.iconHash = m.key, r.IconHash
			}
		}
		ms = append(ms, m)
	}
	guestNames(ms)

	// Sources: their web UI, unless a service already is that address.
	byAddr := map[string]int{}
	for i, m := range ms {
		byAddr[m.host+":"+strconv.Itoa(m.port)] = i
	}
	for _, s := range in.Sources {
		u, err := url.Parse(webURL(s.URL))
		if err != nil || u.Host == "" {
			continue
		}
		key := "source:" + s.Name
		app, card := sourceApp(s.Kind)
		m := member{key: key, kind: "source", url: u.String(), host: u.Hostname(), port: portOf(u),
			insecure: s.Insecure, status: s.Status, devName: s.Name, app: app}
		if r, ok := in.Reads[key]; ok && r.IconHash != "" {
			m.iconKey, m.iconHash = key, r.IconHash
		}
		if i, dup := byAddr[m.host+":"+strconv.Itoa(m.port)]; dup {
			if ms[i].app == nil {
				ms[i].app = m.app
			}
			if ms[i].iconKey == "" {
				ms[i].iconKey, ms[i].iconHash = m.iconKey, m.iconHash
			}
			continue
		}
		if card {
			ms = append(ms, m)
		}
	}

	tiles := fold(ms)
	tiles = foldForwards(tiles)
	choices := map[string]Choice{}
	for _, c := range in.Choices {
		choices[c.Key] = c
	}
	for i := range tiles {
		if !apply(&tiles[i], choices) && in.NewHidden {
			tiles[i].Hidden = true
		}
	}
	for _, c := range in.Choices {
		if !c.Manual {
			continue
		}
		t := Tile{Key: c.Key, Kind: "link", Name: c.Name, Category: CatOther, URL: c.URL, Pinned: c.Pinned,
			Position: c.Position, Members: []string{c.Key}}
		if c.Category != "" {
			t.Category = c.Category
		}
		if c.Hidden != nil {
			t.Hidden = *c.Hidden
		}
		if u, err := url.Parse(c.URL); err == nil {
			t.Address = u.Host
		}
		// Recognised by its page (read like a service's), else its name or host
		// name: the app's icon and widgets, like a found card.
		r, read := in.Reads[c.Key]
		a := (*App)(nil)
		if c.URL == "" { // a card for widgets is no app, whatever its name (decision 0101)
			t.Kind = "card"
			tiles = append(tiles, t)
			continue
		}
		if read && r.App != "" {
			a = AppBySlug(r.App)
		}
		if a == nil {
			a = ByLink(c.Name, c.URL)
		}
		if a != nil {
			t.App, t.AppName = a.Slug, a.Name
		}
		if read && r.IconHash != "" {
			t.IconKey, t.IconHash = c.Key, r.IconHash
		}
		tiles = append(tiles, t)
	}
	disambiguate(tiles)
	sort.SliceStable(tiles, func(i, j int) bool {
		a, b := tiles[i], tiles[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if (a.Position == 0) != (b.Position == 0) {
			return a.Position != 0
		}
		if a.Position != b.Position {
			return a.Position < b.Position
		}
		if ca, cb := catIndex(a.Category), catIndex(b.Category); ca != cb {
			return ca < cb
		}
		if la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name); la != lb {
			return la < lb
		}
		return a.Key < b.Key
	})
	return tiles
}

// guestNames: a guest named like an app, with exactly one web service whose
// page didn't say which app it is, runs that app.
func guestNames(ms []member) {
	unknown := map[string][]int{}
	for i, m := range ms {
		if m.app == nil && m.guest && m.devID != "" {
			unknown[m.devID] = append(unknown[m.devID], i)
		}
	}
	for _, idx := range unknown {
		// Several names of one app (a cluster's, a container's behind a proxy) lead to the same one.
		if len(idx) != 1 && slices.ContainsFunc(idx, func(i int) bool { return ms[i].label == "" }) {
			continue
		}
		for _, i := range idx {
			if a := ByGuestName(ms[i].srcName); a != nil && !a.Hidden {
				ms[i].app = a
			}
		}
	}
}

func portOf(u *url.URL) int {
	if p, err := strconv.Atoi(u.Port()); err == nil {
		return p
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

// webURL turns a source address into its web UI's base URL.
func webURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	case "http", "https":
	default:
		return ""
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}).String()
}

// rank orders a device's addresses of one app: verified HTTPS, HTTPS, HTTP,
// then the lowest port.
func rank(m member) int {
	r := m.port
	switch {
	case strings.HasPrefix(m.url, "https://") && !m.insecure:
	case strings.HasPrefix(m.url, "https://"):
		r += 100000
	default:
		r += 200000
	}
	return r
}

// fold makes one tile per app per device; services the page didn't identify
// stay one tile each.
func fold(ms []member) []Tile {
	groups := map[string][]member{}
	var order []string
	for _, m := range ms {
		g := m.key
		if m.app != nil {
			dev := m.devID
			if dev == "" {
				dev = m.host
			}
			g = "app:" + dev + "|" + m.app.Slug
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], m)
	}
	var out []Tile
	for _, g := range order {
		list := groups[g]
		sort.SliceStable(list, func(i, j int) bool { return rank(list[i]) < rank(list[j]) })
		p := list[0]
		t := Tile{Key: p.key, Kind: p.kind, URL: p.url, Status: p.status, Uptime24h: p.uptime, LatencyMS: p.latency,
			DeviceID: p.devID, DeviceName: p.devName, ServiceID: p.svcID, Insecure: p.insecure,
			Address: net.JoinHostPort(p.host, strconv.Itoa(p.port)), Category: CatOther}
		if p.app != nil {
			t.App, t.AppName, t.Name, t.Category, t.AutoHidden = p.app.Slug, p.app.Name, p.app.Name, p.app.Category, p.app.Hidden
			if p.app.Path != "" {
				t.URL = strings.TrimSuffix(p.url, "/") + p.app.Path
			}
		}
		switch {
		case p.named || (p.app == nil && p.name != ""):
			t.Name = p.name
		case p.app != nil:
		case p.label != "":
			t.Name = p.label
		default:
			t.Name = p.devName
			if t.Name == "" {
				t.Name = p.host
			}
			t.Name += " · :" + strconv.Itoa(p.port)
		}
		for _, m := range list {
			t.Members = append(t.Members, m.key)
			if t.IconKey == "" && m.iconKey != "" {
				t.IconKey, t.IconHash = m.iconKey, m.iconHash
			}
		}
		for _, m := range list[1:] {
			t.Also = append(t.Also, Alt{URL: m.url, Label: cmp.Or(m.label, ":"+strconv.Itoa(m.port))})
		}
		if p.label != "" {
			t.Domain, t.Address = p.host, p.label // opened and checked by that name already
		}
		for _, m := range list {
			if m.domain == "" || p.label != "" {
				continue
			}
			t.Also = append([]Alt{{URL: t.URL, Label: "direct :" + strconv.Itoa(p.port)}}, t.Also...)
			t.URL = m.domain
			if u, err := url.Parse(m.domain); err == nil {
				t.Domain = u.Host
			}
			break
		}
		out = append(out, t)
	}
	return out
}

// foldForwards folds port forwards into the app they reach (decision 0020's
// rule): a device answering as two or more different apps forwards ports
// when each of those apps also answers, on the same port, on exactly one
// other device that isn't itself such a device.
func foldForwards(ts []Tile) []Tile {
	apps := map[string]map[string]bool{}
	for _, t := range ts {
		if t.App == "" || t.AutoHidden || t.Kind != "service" {
			continue
		}
		if apps[t.DeviceID] == nil {
			apps[t.DeviceID] = map[string]bool{}
		}
		apps[t.DeviceID][t.App] = true
	}
	port := func(t Tile) string { _, p, _ := net.SplitHostPort(t.Address); return p }
	drop := map[int]bool{}
	for i, t := range ts {
		if t.App == "" || t.AutoHidden || t.Kind != "service" || len(apps[t.DeviceID]) < 2 {
			continue
		}
		if port(t) == "" {
			continue // opened by its name: no port forward (decision 0169)
		}
		own := -1
		n := 0
		for j, o := range ts {
			if j != i && o.App == t.App && o.DeviceID != t.DeviceID && port(o) == port(t) && len(apps[o.DeviceID]) < 2 {
				own, n = j, n+1
			}
		}
		if n != 1 {
			continue
		}
		label := "via " + t.DeviceName
		ts[own].Also = append(ts[own].Also, Alt{URL: t.URL, Label: label})
		ts[own].Members = append(ts[own].Members, t.Members...)
		if ts[own].IconKey == "" {
			ts[own].IconKey, ts[own].IconHash = t.IconKey, t.IconHash
		}
		drop[i] = true
	}
	out := ts[:0]
	for i, t := range ts {
		if !drop[i] {
			out = append(out, t)
		}
	}
	return out
}

// apply puts the user's choices on a tile: those stored under any key folded
// into it, the tile's own key first.
func apply(t *Tile, choices map[string]Choice) bool {
	t.Hidden = t.AutoHidden
	keys := append([]string{t.Key}, t.Members...)
	for _, k := range keys {
		c, ok := choices[k]
		if !ok || c.Manual {
			continue
		}
		if c.Name != "" {
			t.Name, t.Renamed = c.Name, true
		}
		if c.Category != "" {
			t.Category, t.Recat = c.Category, true
		}
		if c.URL != "" && c.URL != t.URL {
			t.Found, t.URL = t.URL, c.URL // the wall's click-target override; equal to the found address means "keep following"
		}
		if c.Hidden != nil {
			t.Hidden = *c.Hidden
		}
		t.Pinned, t.Position = c.Pinned, c.Position
		if k != t.Key {
			t.Key = k // edits keep going to the row that holds them
		}
		return true
	}
	return false
}

// disambiguate adds the device to tiles whose names are the same
// ("Sonarr · sonarr-4k").
func disambiguate(ts []Tile) {
	n := map[string]int{}
	for _, t := range ts {
		if !t.Renamed {
			n[strings.ToLower(t.Name)]++
		}
	}
	for i := range ts {
		t := &ts[i]
		if !t.Renamed && n[strings.ToLower(t.Name)] > 1 && t.DeviceName != "" && !strings.Contains(t.Name, t.DeviceName) {
			t.Name += " · " + t.DeviceName
		}
	}
}

func catIndex(c string) int {
	for i, x := range Categories {
		if x == c {
			return i
		}
	}
	return len(Categories)
}
