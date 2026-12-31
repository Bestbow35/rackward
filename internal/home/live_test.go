package home

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

func pct(v float64) *float64 { return &v }

// liveLab: a guest with two apps, a router and a media app.
func liveLab() ([]Tile, LiveInput) {
	tiles := []Tile{
		{Key: "service:1", Name: "Radarr", App: "radarr", AppName: "Radarr", URL: "http://10.0.0.11:7878", DeviceID: "g1", Members: []string{"service:1"}, Status: "up"},
		{Key: "service:2", Name: "Wiki", URL: "http://10.0.0.11:8000", DeviceID: "g1", Members: []string{"service:2"}, Status: "up"},
		{Key: "service:3", Name: "OpenWrt", App: "openwrt", AppName: "OpenWrt", URL: "http://10.0.0.1", DeviceID: "r1", Members: []string{"service:3"}, Status: "up"},
		{Key: "link:1", Kind: "card", Name: "Clock"},
	}
	st := &diff.State{}
	st.Devices = []diff.Device{{Device: model.Device{ID: "g1", Name: "media-01", GuestKind: model.GuestLXC}, Present: true},
		{Device: model.Device{ID: "r1", Name: "gw-01"}, Present: true}}
	st.Health = []diff.HealthItem{
		{Health: model.Health{DeviceID: "g1", Kind: model.HealthFilesystem, Name: "/", Status: model.HealthWarning, UsedPct: pct(91)}},
		{Health: model.Health{DeviceID: "r1", Kind: model.HealthGateway, Name: "wan", Status: model.HealthDegraded}},
		{Health: model.Health{DeviceID: "r1", Kind: model.HealthDNS, Name: "dns", Status: model.HealthOK}},
	}
	md := &store.MediaState{Apps: []store.MediaApp{{Name: "radarr", Kind: "radarr", URL: "http://10.0.0.11:7878", Status: "up", ServiceID: 1,
		Issues: []store.MediaIssue{{Level: "warning", Message: "Not enough free space"}, {Level: "info", Message: "New update"}},
		Stats:  []store.MediaStat{{Label: "Queue", Value: "3"}}}}}
	return tiles, LiveInput{State: st, Media: md}
}

// TestProblemsWithoutAlerts: what the stored state says is wrong lands on the
// right cards with no incident at all (decision 0101).
func TestProblemsWithoutAlerts(t *testing.T) {
	tiles, in := liveLab()
	all, cards := NewLive(tiles, in).Problems()
	// Storage before network, though the gateway is the worse of the two (decision 0114).
	if len(all) != 3 || all[0].Category != ProblemStorage || all[1].Level != LevelProblem || all[1].Category != ProblemNetwork {
		t.Fatalf("problems: %+v", all)
	}
	// A full disk shows on every app of that guest; the app's own words only on its card.
	if len(cards["service:1"]) != 2 || len(cards["service:2"]) != 1 || len(cards["service:3"]) != 1 {
		t.Errorf("cards: %+v", cards)
	}
	if len(cards["link:1"]) != 0 {
		t.Errorf("a clock has a problem: %+v", cards["link:1"])
	}
}

// TestIncidentsNotTwice: an open alert for what the state already shows adds
// nothing; one about something else does.
func TestIncidentsNotTwice(t *testing.T) {
	tiles, in := liveLab()
	in.Incidents = []store.Incident{
		{ID: 1, Key: "health:g1/filesystem//", Title: "Disk", DeviceID: "g1", State: store.IncidentOpen},
		{ID: 2, Key: "rogue:x", Title: "An unknown device", DeviceID: "r1", State: store.IncidentOpen},
		{ID: 3, Key: "note", Title: "Only a notice", Notice: true, State: store.IncidentOpen},
	}
	all, cards := NewLive(tiles, in).Problems()
	if len(all) != 4 || len(cards["service:3"]) != 2 {
		t.Errorf("%d problems, router: %+v", len(all), cards["service:3"])
	}
}

func TestFacts(t *testing.T) {
	tiles, in := liveLab()
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	in.Backups = []backup.Item{{DeviceID: "g1", Status: backup.StatusOK, LastSuccess: &at}}
	in.Updates = []updates.Item{{Key: "media:radarr", Kind: "media", DeviceID: "g1", Version: "5.0", Latest: "5.1", Status: updates.Outdated}}
	l := NewLive(tiles, in)
	keys := func(fs []Fact) (out string) {
		for _, f := range fs {
			out += f.Key + " "
		}
		return out
	}
	if got := keys(l.Facts("service:1", false)); got != "media0 disk backup update " {
		t.Errorf("radarr: %s", got)
	}
	// Its own widget shows its figures already.
	if got := keys(l.Facts("service:1", true)); got != "disk backup update " {
		t.Errorf("radarr with a widget: %s", got)
	}
	if got := keys(l.Facts("link:1", false)); got != "" {
		t.Errorf("a clock: %s", got)
	}
}

// TestMetaRefresh: a page that only sends the browser on (OpenWrt's) is followed.
func TestMetaRefresh(t *testing.T) {
	for body, want := range map[string]string{
		`<html><head><meta http-equiv="refresh" content="0; URL=cgi-bin/luci/" /></head>`: "cgi-bin/luci/",
		`<meta http-equiv=Refresh content="0;url='/login'">`:                              "/login",
		`<meta http-equiv="refresh" content="300; url=/again">`:                           "",
		`<meta http-equiv="refresh" content="5">`:                                         "",
		`<noscript><meta http-equiv="refresh" content="0; url=/nojs"></noscript>`:         "",
		`<title>An app</title>`: "",
	} {
		if got := metaRefresh([]byte(body)); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
}

// TestDiskAboveStalled: a disk past the warning level is listed above any
// number of stalled requests, and above an app's error (decision 0114).
func TestDiskAboveStalled(t *testing.T) {
	tiles, in := liveLab()
	in.State.Health = []diff.HealthItem{
		{Health: model.Health{DeviceID: "g1", Kind: model.HealthFilesystem, Name: "/", Status: model.HealthWarning, UsedPct: pct(89)}}}
	in.Media.Apps[0].Issues = []store.MediaIssue{{Level: "error", Message: "Root folder missing"}}
	for i := range 10 {
		in.Media.Requests = append(in.Media.Requests, store.MediaRequest{Title: fmt.Sprintf("Film %d", i), Stuck: true, StageApp: "radarr"})
		key := fmt.Sprintf("request:seerr/%d", i)
		in.Incidents = append(in.Incidents, store.Incident{ID: int64(i + 1), Key: key, Roots: []string{key}, Title: "Stuck", State: store.IncidentOpen})
	}
	all, cards := NewLive(tiles, in).Problems()
	if len(all) != 13 { // the disk, the app's words, Media's one line and ten alerts
		t.Fatalf("%d problems: %+v", len(all), all)
	}
	if all[0].Category != ProblemStorage || all[1].Category != ProblemAppMessage {
		t.Errorf("first: %+v, %+v", all[0], all[1])
	}
	for _, p := range all[2:] {
		if p.Category != ProblemStalled {
			t.Errorf("not stalled: %+v", p)
		}
	}
	if c := cards["service:1"]; len(c) == 0 || c[0].Category != ProblemStorage {
		t.Errorf("Radarr's card: %+v", c)
	}
}

// TestProblemOrder: by tier, then level, then category.
func TestProblemOrder(t *testing.T) {
	ps := []Problem{
		{Key: "stalled", Level: LevelProblem, Category: ProblemStalled},
		{Key: "app", Level: LevelProblem, Category: ProblemAppMessage},
		{Key: "other", Level: LevelProblem, Category: ProblemOther},
		{Key: "source", Level: LevelWarning, Category: ProblemSource},
		{Key: "backup", Level: LevelProblem, Category: ProblemBackup},
		{Key: "network", Level: LevelWarning, Category: ProblemNetwork},
		{Key: "disk", Level: LevelWarning, Category: ProblemStorage},
		{Key: "ups", Level: LevelProblem, Category: ProblemHardware},
		{Key: "down", Level: LevelProblem, Category: ProblemDown},
	}
	slices.SortStableFunc(ps, moreImportant)
	var got []string
	for _, p := range ps {
		got = append(got, p.Key)
	}
	if want := []string{"down", "ups", "disk", "backup", "network", "source", "other", "app", "stalled"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func TestHealthCategories(t *testing.T) {
	for k, want := range map[model.HealthKind]Category{
		model.HealthDisk: ProblemStorage, model.HealthPool: ProblemStorage, model.HealthStorage: ProblemStorage, model.HealthFilesystem: ProblemStorage,
		model.HealthUPS: ProblemHardware, model.HealthBattery: ProblemHardware, model.HealthSensor: ProblemHardware, model.HealthPSU: ProblemHardware,
		model.HealthGateway: ProblemNetwork, model.HealthVPN: ProblemNetwork, model.HealthDNS: ProblemNetwork, model.HealthCert: ProblemNetwork,
		model.HealthBackup: ProblemBackup, model.HealthContainer: ProblemDown, "new": ProblemOther,
	} {
		if got := healthCategory(k); got != want {
			t.Errorf("%s: %s, want %s", k, got, want)
		}
	}
}

// TestIncidentCategories: a grouped alert carries its device's key, so its
// root causes say what it is about.
func TestIncidentCategories(t *testing.T) {
	for _, c := range []struct {
		key   string
		roots []string
		want  Category
	}{
		{"service:1", []string{"service:1"}, ProblemDown},
		{"device:g1", []string{"device:g1"}, ProblemDown},
		{"device:g1", nil, ProblemDown},
		{"link:l1", []string{"link:l1"}, ProblemNetwork},
		{"request:seerr/1", []string{"request:seerr/1"}, ProblemStalled},
		{"device:g1", []string{"request:seerr/1", "request:seerr/2"}, ProblemStalled},
		{"device:g1", []string{"request:seerr/1", "service:1"}, ProblemDown},
		{"device:g1", []string{"health:g1/backup/nightly", "health:g1/pool/tank"}, ProblemStorage},
		{"rogue:x", nil, ProblemOther},
	} {
		if got := incidentCategory(&store.Incident{Key: c.key, Roots: c.roots}); got != c.want {
			t.Errorf("%s %v: %s, want %s", c.key, c.roots, got, c.want)
		}
	}
}

// A USB printer of a machine that is off on purpose is quiet with it; one with a cable of its own isn't (nor one whose
// machine is on).
func TestUSBPrinterOfAMachineThatIsOff(t *testing.T) {
	for _, c := range []struct {
		name  string
		host  model.Status
		cable bool
		want  int
	}{
		{"off", model.StatusDown, false, 0},
		{"on", model.StatusUp, false, 1},
		{"off, printer with its own cable", model.StatusDown, true, 1},
	} {
		st := &diff.State{FineOff: map[string]bool{"pc": true}, Devices: []diff.Device{
			{Device: model.Device{ID: "pc", Status: c.host}, Present: true},
			{Device: model.Device{ID: "prn", Status: model.StatusDown, AttachedID: "pc"}, Present: true},
		}, Health: []diff.HealthItem{{Health: model.Health{DeviceID: "prn", Kind: model.HealthPrinter, Name: "prn",
			Status: model.HealthWarning, Reasons: []string{"offline"}}}}}
		if c.cable {
			st.Links = []diff.Link{{Link: model.Link{A: model.Endpoint{DeviceID: "sw"}, B: model.Endpoint{DeviceID: "prn"}}}}
		}
		if all, _ := NewLive(nil, LiveInput{State: st}).Problems(); len(all) != c.want {
			t.Errorf("%s: %d problems, want %d: %+v", c.name, len(all), c.want, all)
		}
	}
}

// A printer that may be off itself: offline is no problem, low toner while it is on is.
func TestUSBPrinterThatMayBeOff(t *testing.T) {
	for status, want := range map[model.Status]int{model.StatusDown: 0, model.StatusUnknown: 1} {
		st := &diff.State{FineOff: map[string]bool{"prn": true}, Devices: []diff.Device{
			{Device: model.Device{ID: "pc", Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "prn", Status: status, AttachedID: "pc"}, Present: true},
		}, Health: []diff.HealthItem{{Health: model.Health{DeviceID: "prn", Kind: model.HealthPrinter, Name: "printer",
			Status: model.HealthWarning, Reasons: []string{"offline"}}}}}
		if all, _ := NewLive(nil, LiveInput{State: st}).Problems(); len(all) != want {
			t.Errorf("%s: %d problems, want %d: %+v", status, len(all), want, all)
		}
	}
}
