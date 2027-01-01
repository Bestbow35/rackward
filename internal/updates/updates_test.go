package updates

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"7.10", "7.9", 1}, {"7.9", "7.10", -1}, {"v1.2.3", "1.2.3", 0}, {"1.2", "1.2.0.1", -1},
		{"1.2-rc1", "1.2", -1}, {"1.2", "1.2beta", 1}, {"1.2.1", "1.2", 1}, {"25.10.3", "25.10.8", -1},
		{"9.2.32", "9.3.1", -1}, {"6.0.17.36539", "6.0.16.36521", 1}, {"2024.1", "2024.01", 0},
		{"5.26.2.10099", "5.26.2.10099", 0}, {"7.20.4", "7.20.4 (stable)", -1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if !IsVersion("1.27") || !IsVersion("v2.0-alpine") || IsVersion("latest") || IsVersion("stable") {
		t.Error("IsVersion")
	}
}

func TestParseImage(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":                      "docker.io/library/nginx:latest",
		"nginx:1.27":                 "docker.io/library/nginx:1.27",
		"linuxserver/radarr:5.2":     "docker.io/linuxserver/radarr:5.2",
		"lscr.io/linuxserver/radarr": "lscr.io/linuxserver/radarr:latest",
		"ghcr.io/home-assistant/home-assistant:2025.1.2": "ghcr.io/home-assistant/home-assistant:2025.1.2",
		"localhost:5000/app:1":                           "localhost:5000/app:1",
		"nginx:1.27@sha256:abc":                          "docker.io/library/nginx:1.27",
	} {
		im, ok := ParseImage(in)
		if !ok || im.Ref() != want {
			t.Errorf("ParseImage(%q) = %q %v, want %q", in, im.Ref(), ok, want)
		}
	}
	if _, ok := ParseImage("nginx@sha256:abc"); ok {
		t.Error("digest-only reference has no tag")
	}
	if im, _ := ParseImage("nginx:1.27"); im.Name() != "nginx:1.27" {
		t.Errorf("Name = %q", im.Name())
	}
}

func TestNewerTag(t *testing.T) {
	tags := []string{"latest", "1.27", "1.27.3", "1.27.4", "1.28", "1.29", "1.29.1", "1.30-rc1", "1.27.4-alpine",
		"1.28.0-alpine", "mainline", "v1.31"}
	for cur, want := range map[string]string{
		"1.27": "1.29", "1.27.3": "1.29.1", "1.27.4-alpine": "1.28.0-alpine", "latest": "", "1.29": "", "v1.30": "v1.31",
	} {
		if got := NewerTag(cur, tags); got != want {
			t.Errorf("NewerTag(%q) = %q, want %q", cur, got, want)
		}
	}
}

// Komodo's registry has "1", "2" and a build number.
func TestTagsOfAnotherNumbering(t *testing.T) {
	tags := []string{"1", "2", "254622078"}
	if got := NewerTag("2", tags); got != "" {
		t.Errorf("NewerTag = %q", got)
	}
	if got := NewerTag("1", tags); got != "2" {
		t.Errorf("NewerTag = %q", got)
	}
	if got := Follow("1", tags); len(got) != 1 || got[0] != "2" {
		t.Errorf("Follow = %v", got)
	}
	if NewerTag("9", []string{"2026"}) != "2026" || NewerTag("20260101", []string{"20261201"}) != "20261201" {
		t.Error("a year or a later date is newer")
	}
}

func TestRangeAffects(t *testing.T) {
	r := Range{StartIncluding: "7.0", EndExcluding: "7.19.4"}
	if !r.Affects("7.18.2") || r.Affects("7.19.4") || r.Affects("6.49") || r.Fixed() != "7.19.4" {
		t.Error("start/end")
	}
	if !(Range{Version: "8.4"}).Affects("8.4.1") || (Range{Version: "8.4"}).Affects("8.40") ||
		(Range{Version: "7"}).Affects("7.1") || !(Range{Version: "7"}).Affects("7") {
		t.Error("exact / release line")
	}
	if (Range{}).Affects("1.0") {
		t.Error("an empty range is too vague")
	}
	cves := []CVE{
		{ID: "CVE-2025-1", Score: 5.4, Ranges: []Range{{EndExcluding: "9.2.0"}}},
		{ID: "CVE-2025-2", Score: 9.8, Severity: "CRITICAL", Ranges: []Range{{Version: "9.2"}}},
		{ID: "CVE-2025-3", Score: 7.5, Ranges: []Range{{StartIncluding: "9.0", EndIncluding: "9.2.40"}}},
	}
	got := Affecting(cves, "9.2.32")
	if len(got) != 2 || got[0].ID != "CVE-2025-2" || got[1].ID != "CVE-2025-3" {
		t.Errorf("Affecting = %+v", got)
	}
}

func TestAssess(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	running := []Running{
		{Key: "os:pve", DeviceID: "pve", Kind: "os", Name: "Proxmox VE", Version: "9.2.32"},
		{Key: "os:nas", DeviceID: "nas", Kind: "os", Name: "TrueNAS", Version: "25.10.3"},
		{Key: "os:sw", DeviceID: "sw", Kind: "os", Name: "firmware", Version: "7.6.11.17272"},
		{Key: "os:crs", DeviceID: "crs", Kind: "os", Name: "RouterOS", Version: "7.20.4"},
		{Key: "os:owrt", DeviceID: "owrt", Kind: "os", Name: "OpenWrt", Version: "24.10.4"},
		{Key: "os:swos", DeviceID: "swos", Kind: "os", Name: "SwOS", Version: "2.18"},
		{Key: "container:web", DeviceID: "web", Kind: "container", Name: "nginx", Version: "nginx:1.27", Digest: "sha256:aa"},
		{Key: "container:db", DeviceID: "db", Kind: "container", Name: "postgres", Version: "postgres:latest", Digest: "sha256:bb"},
		{Key: "media:radarr", Kind: "media", Name: "radarr", Version: "5.26.2.10099"},
		{Key: "web:a/influxdb", DeviceID: "a", Kind: KindWeb, Name: "influxdb", Version: "2.9.0"},
		{Key: "web:b/gitea", DeviceID: "b", Kind: KindWeb, Name: "gitea", Version: "28.5.0"},
	}
	reports := []model.UpdateInfo{
		{DeviceID: "pve", Source: "pve", Product: "Proxmox VE", Current: "9.2.32", Latest: "9.3.1", Packages: 38},
		{DeviceID: "nas", Source: "nas", Product: "TrueNAS", Current: "25.10.3", Latest: "25.10.8", Notes: "kernel fixes"},
		{DeviceID: "sw", Source: "unifi", Product: "UniFi firmware", Current: "7.6.11.17272"},
		{DeviceID: "crs", Source: "crs", Product: "RouterBOOT", Current: "7.19.4", Latest: "7.20.4"},
	}
	k := Known{
		Releases: map[string]Release{FeedKey("mikrotik:routeros"): {Version: "7.20.6"}, FeedKey("openwrt"): {Version: "24.10.4"},
			FeedKey("github:influxdata/influxdb"): {Version: "3.12.1"}, FeedKey("github:influxdata/influxdb@2"): {Version: "2.10.0"},
			FeedKey("github:go-gitea/gitea"): {Version: "28.5.0"},
			FeedKey("github:Radarr/Radarr"):  {Version: "6.0.4.10291", URL: "https://example.invalid/r"}},
		Images: map[string]ImageInfo{"image:docker.io/library/nginx:1.27": {Newer: "1.29"},
			"image:docker.io/library/postgres:latest": {Digest: "sha256:cc"}},
		CVEs:    map[string][]CVE{CVEKey("a:proxmox:virtual_environment"): {{ID: "CVE-2025-9", Score: 6.1, Ranges: []Range{{Version: "9.2"}}}}},
		Checked: map[string]time.Time{FeedKey("openwrt"): now},
	}
	items := Assess(running, reports, k)
	by := map[string]Item{}
	for _, it := range items {
		by[it.Key] = it
	}
	check := func(key, status, latest, from string) {
		t.Helper()
		it, ok := by[key]
		if !ok || it.Status != status || it.Latest != latest || it.From != from {
			t.Errorf("%s = %+v, want %s %q from %s", key, it, status, latest, from)
		}
	}
	check("os:pve", Outdated, "9.3.1", FromDevice)
	check("os:nas", Outdated, "25.10.8", FromDevice)
	check("os:sw", Current, "", FromDevice)
	check("os:crs", Outdated, "7.20.6", FromRelease) // the feed: RouterOS's own check wasn't reported
	check("os:owrt", Current, "", FromRelease)
	check("os:swos", Unknown, "", "")
	check("container:web", Outdated, "1.29", FromRegistry)
	check("container:db", Outdated, "latest (newer image)", FromRegistry)
	check("media:radarr", Outdated, "6.0.4.10291", FromRelease)
	check("web:a/influxdb", Outdated, "2.10.0", FromRelease) // its own line, not version 3
	check("web:b/gitea", Current, "", FromRelease)
	if x := by["web:b/gitea"]; x.Name != "Gitea" || x.Kind != "app" {
		t.Errorf("a web app: %+v", x)
	}
	check("update:crs|crs|RouterBOOT", Outdated, "7.20.4", FromDevice)
	if by["os:pve"].Packages != 38 || len(by["os:pve"].CVEs) != 1 || by["os:nas"].Notes != "kernel fixes" ||
		by["os:sw"].Name != "UniFi firmware" || by["os:sw"].Kind != "firmware" || by["container:web"].Name != "nginx" ||
		by["media:radarr"].Name != "Radarr" || !by["os:owrt"].Checked.Equal(now) {
		t.Errorf("details: %+v", items)
	}
	if items[0].Status != Outdated || items[len(items)-1].Status != Unknown {
		t.Errorf("order: %+v", items)
	}
	if s := Summarize(items); s.Outdated != 8 || s.Current != 3 || s.Unknown != 1 || s.Vulnerable != 1 {
		t.Errorf("summary = %+v", s)
	}
	if ProductFor("app", "pihole").ID != "pihole" || ProductFor("media", "plex").ID != "plex" || ProductFor("os", "Windows") != nil {
		t.Error("ProductFor")
	}
}

// A host's packaged app takes what its host says and nothing else: its version
// is the host's numbering, which release feeds and CVE ranges don't use.
func TestAssessPackages(t *testing.T) {
	running := []Running{
		{Key: "package:j", DeviceID: "j", Kind: "package", Name: "Jellyfin", Version: "1.1.4"},
		{Key: "package:n", DeviceID: "n", Kind: "package", Name: "notes", Version: "1.0.0"},
		{Key: "package:p", DeviceID: "p", Kind: "package", Name: "Pi-hole", Version: "1.0.9"},
	}
	reports := []model.UpdateInfo{
		{DeviceID: "j", Source: "nas", Product: "Jellyfin", Current: "1.1.4", Latest: "1.1.6"},
		{DeviceID: "n", Source: "nas", Product: "notes", Current: "1.0.0", Latest: "1.0.0 (newer image)"},
	}
	by := map[string]Item{}
	for _, it := range Assess(running, reports, Known{}) {
		by[it.Key] = it
	}
	for key, want := range map[string]string{"package:j": Outdated, "package:n": Outdated, "package:p": Unknown} {
		if it := by[key]; it.Status != want || it.Kind != "app" || it.Product != "" {
			t.Errorf("%s = %+v, want %s", key, it, want)
		}
	}
	if len(by) != 3 {
		t.Errorf("each report belongs to its app: %+v", by)
	}
}

// NVD gives the day Plex fixed a service of its own as a version.
func TestDateIsNoVersion(t *testing.T) {
	day := Range{EndExcluding: "2020-06-15"}
	if day.Affects("1.43.6.11212-fa660d0cd") || !day.Affects("2020-06-01") {
		t.Error("a date was taken for a version")
	}
	if !(Range{EndExcluding: "2024.12.1"}).Affects("2024.6.0") || !(Range{EndExcluding: "1.43.3.10861"}).Affects("1.43.2") {
		t.Error("a version was taken for a date")
	}
}

func TestIgnored(t *testing.T) {
	it := Item{Key: "k", Status: Outdated, Latest: "2.0", CVEs: []Vuln{{ID: "CVE-1"}}}
	once := map[string]Ignore{"k": it.IgnoreNow()}
	for what, tc := range map[string]struct {
		change func(*Item)
		want   string
	}{
		"the same":           {func(*Item) {}, IgnoredVersion},
		"a newer version":    {func(x *Item) { x.Latest = "2.1" }, ""},
		"another hole":       {func(x *Item) { x.CVEs = append(x.CVEs, Vuln{ID: "CVE-2"}) }, ""},
		"a rebuilt image":    {func(x *Item) { x.digest = "sha256:new" }, ""},
		"updated, hole left": {func(x *Item) { x.Status, x.Latest = Current, "" }, IgnoredVersion},
		"nothing left":       {func(x *Item) { x.Status, x.Latest, x.CVEs = Current, "", nil }, ""},
	} {
		x := it
		x.CVEs = append([]Vuln(nil), it.CVEs...)
		tc.change(&x)
		if got := MarkIgnored([]Item{x}, once)[0].Ignored; got != tc.want {
			t.Errorf("%s: %q, want %q", what, got, tc.want)
		}
		if got := MarkIgnored([]Item{x}, map[string]Ignore{"k": {Always: true}})[0].Ignored; got != IgnoredAlways {
			t.Errorf("%s, always: %q", what, got)
		}
	}
	it.Ignored = IgnoredAlways
	if s := Summarize([]Item{it}); s != (Summary{Ignored: 1}) {
		t.Errorf("summary %+v", s)
	}
}

// Applications on a console (decision 0210): rows of their own, also when the
// console doesn't say what runs, and never mistaken for its firmware.
func TestAssessConsoleApps(t *testing.T) {
	running := []Running{{Key: "os:gw", DeviceID: "gw", Kind: "os", Name: "firmware", Version: "6.2.7"}}
	app := func(name, current, latest string, notSaid bool) model.UpdateInfo {
		return model.UpdateInfo{DeviceID: "gw", Source: "u", Product: name, App: true, Current: current, Latest: latest, NotSaid: notSaid}
	}
	by := map[string]Item{}
	for _, it := range Assess(running, []model.UpdateInfo{
		app("UniFi Talk", "6.2.7", "", false), // the firmware's version by chance
		app("UniFi Protect", "", "7.4.120", false),
		app("UniFi Access", "4.4.18", "", true),
		app("UniFi Connect", "", "", false),
		{DeviceID: "gw", Source: "u", Product: "UniFi firmware", Current: "6.2.7"},
	}, Known{}) {
		by[it.Name] = it
	}
	for name, want := range map[string][3]string{
		"UniFi firmware": {"firmware", Current, ""},
		"UniFi Talk":     {"app", Current, ""},
		"UniFi Protect":  {"app", Outdated, "7.4.120"},
		"UniFi Access":   {"app", Unknown, ""},
	} {
		if it := by[name]; [3]string{it.Kind, it.Status, it.Latest} != want {
			t.Errorf("%s = %+v", name, it)
		}
	}
	if len(by) != 4 {
		t.Errorf("rows: %+v", by)
	}
}
