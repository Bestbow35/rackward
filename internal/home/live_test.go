package home

import (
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
	if len(all) != 3 || all[0].Level != LevelProblem {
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
