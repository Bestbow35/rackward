package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/feeds"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

const testChangelog = `# Changelog

## Unreleased
- next

## v1.1.0 — 2026-12-01
- updates page

## v1.0.1 — 2026-11-28
- a fix

## v1.0.0 — 2026-11-26
- first
`

// The Updates page from the recorded lab: what systems report about
// themselves needs no online lookup; images and feeds only with it on.
func TestUpdatesPage(t *testing.T) {
	st, _ := labStore(t)
	set := &feeds.Settings{Store: st}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Updates: UpdatesSetup{Store: st, Settings: set}})

	_, body := do(t, nil, http.MethodGet, srv.URL+"/api/updates", "")
	rep := decode[UpdatesReport](t, body)
	by := map[string]UpdateItemDTO{}
	for _, it := range rep.Items {
		by[it.Name] = it
	}
	if pve := by["Proxmox VE"]; pve.Status != updates.Outdated || pve.Latest != "9.3.1" || pve.From != updates.FromDevice ||
		pve.Packages != 4 || pve.DeviceName == "" {
		t.Errorf("proxmox = %+v", pve)
	}
	// How it is installed goes with it, for the steps (decision 0183).
	state, err := st.LoadState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ix := newIndex(state)
	for _, it := range rep.Items {
		if d := ix.devices[it.DeviceID]; d != nil && (it.GuestKind != d.GuestKind || it.GuestID != d.GuestID || it.Image != d.Image) {
			t.Errorf("%s: %+v, its device %+v", it.Name, it, d)
		}
	}
	if rep.Online || rep.Summary.Outdated < 2 || rep.CanCheck {
		t.Errorf("report: online %v, summary %+v", rep.Online, rep.Summary)
	}
	var unifiOutdated int
	for _, it := range rep.Items {
		if it.Name == "UniFi firmware" && it.Status == updates.Outdated {
			unifiOutdated++
		}
	}
	if unifiOutdated != 1 {
		t.Errorf("%d UniFi devices outdated, want 1", unifiOutdated)
	}

	// The switches: stored, read back.
	if resp, b := do(t, nil, http.MethodPut, srv.URL+"/api/updates/settings", `{"online":true}`, "Origin", srv.URL); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("put settings: %d %s", resp.StatusCode, b)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/updates", "")
	if rep = decode[UpdatesReport](t, body); !rep.Online || rep.RackwardReleases {
		t.Errorf("after the switch: online %v rackward %v", rep.Online, rep.RackwardReleases)
	}
	if resp, _ := do(t, nil, http.MethodPost, srv.URL+"/api/updates/check", "", "Origin", srv.URL); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("check without a loop: %d", resp.StatusCode)
	}

	// A device's versions and history.
	id := by["Proxmox VE"].DeviceID
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/devices/"+id+"/versions", "")
	vr := decode[VersionsReport](t, body)
	if len(vr.Items) != 1 || vr.Items[0].Latest != "9.3.1" {
		t.Errorf("device versions = %+v", vr)
	}
}

func TestAbout(t *testing.T) {
	st, _ := labStore(t)
	set := &feeds.Settings{Store: st}
	up := UpdatesSetup{Store: st, Settings: set, Changelog: testChangelog, Schema: st.SchemaVersion()}
	about := func(version string) AboutReport {
		srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Updates: up,
			Build: BuildInfo{Version: version, Commit: "abc", Date: "2026-12-01"}})
		_, body := do(t, nil, http.MethodGet, srv.URL+"/api/about", "")
		return decode[AboutReport](t, body)
	}
	// First run of a release: nothing new to show, recorded as seen.
	a := about("v1.0.0")
	if a.WhatsNew != nil || !a.Release || a.Schema < 27 || len(a.Changelog) != 4 || a.Latest != nil {
		t.Fatalf("first run = %+v", a)
	}
	// Upgraded to 1.1.0: the two releases since.
	a = about("v1.1.0")
	if a.WhatsNew == nil || a.WhatsNew.From != "v1.0.0" || len(a.WhatsNew.Sections) != 2 || a.WhatsNew.Sections[0].Version != "1.1.0" {
		t.Fatalf("after the upgrade = %+v", a.WhatsNew)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Updates: up, Build: BuildInfo{Version: "v1.1.0"}})
	if resp, _ := do(t, nil, http.MethodPost, srv.URL+"/api/about/seen", "", "Origin", srv.URL); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("seen: %d", resp.StatusCode)
	}
	if a = about("v1.1.0"); a.WhatsNew != nil {
		t.Errorf("shown again after it was read: %+v", a.WhatsNew)
	}
	// A dev build never shows it.
	if a = about("v1.1.0-3-gabc123"); a.WhatsNew != nil || a.Release {
		t.Errorf("dev build = %+v", a)
	}

	// Rackward's own release check: off by default, on its switch.
	rel, _ := json.Marshal(updates.Release{Version: "1.2.0", URL: "https://example.invalid/v1.2.0", Published: time.Now()})
	if err := st.PutReleaseCache(context.Background(), []store.Cached{{Key: feeds.RackwardKey, Data: string(rel), FetchedAt: time.Now()}}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if a = about("v1.1.0"); a.Latest != nil {
		t.Error("shown a release with the check off")
	}
	_ = set.Set(context.Background(), feeds.SettingRackward, true)
	if a = about("v1.1.0"); a.Latest == nil || !a.Latest.Newer || a.Latest.Version != "1.2.0" {
		t.Errorf("latest = %+v", a.Latest)
	}
	if a = about("v1.2.0"); a.Latest == nil || a.Latest.Newer {
		t.Errorf("running the newest = %+v", a.Latest)
	}
	if !strings.HasPrefix(a.Changelog[1].Body, "- updates page") {
		t.Errorf("changelog = %+v", a.Changelog)
	}
}

// The question is asked until answered (decision 0047), and the banner stays
// until closed for that release.
// Several releases behind (decision 0177): all of them are named, only when there is more than one, and never one that runs already.
func TestSeveralReleasesBehind(t *testing.T) {
	b, _ := json.Marshal(updates.Release{Version: "1.3.0", Between: []updates.Release{{Version: "1.2.1", URL: "https://example.invalid/n"}, {Version: "1.2.0"}}})
	for running, want := range map[string]string{"v1.1.0": "1.3.0 1.2.1 1.2.0", "v1.2.0": "1.3.0 1.2.1", "v1.2.1": "", "v1.3.0": "", "dev": ""} {
		d := latestDTO(store.Cached{Data: string(b)}, running)
		var got []string
		for _, r := range d.Releases {
			got = append(got, r.Version)
		}
		if strings.Join(got, " ") != want || d.Version != "1.3.0" {
			t.Errorf("from %s: %v, want %q", running, got, want)
		}
	}
}

func TestReleaseQuestionAndBanner(t *testing.T) {
	st, _ := labStore(t)
	// A lookup loop that isn't running: switching a check on only asks it.
	up := UpdatesSetup{Store: st, Settings: &feeds.Settings{Store: st}, Loop: &feeds.Loop{}, Schema: st.SchemaVersion()}
	server := func(u UpdatesSetup, version string) string {
		return apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Updates: u, Build: BuildInfo{Version: version}}).URL
	}
	get := func(url string) AboutReport {
		_, body := do(t, nil, http.MethodGet, url+"/api/about", "")
		return decode[AboutReport](t, body)
	}
	send := func(url, method, path, body string, code int) {
		t.Helper()
		if resp, b := do(t, nil, method, url+path, body, "Origin", url, "Content-Type", "application/json"); resp.StatusCode != code {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
		}
	}
	// Not asked where an answer would do nothing: a dev build, the demo.
	if get(server(up, "v1.1.0-3-gabc")).AskReleases {
		t.Error("a dev build asks")
	}
	demo := up
	demo.Loop = nil
	if get(server(demo, "v1.1.0")).AskReleases {
		t.Error("asked without a way to look")
	}
	url := server(up, "v1.1.0")
	if a := get(url); !a.AskReleases || a.RackwardReleases || !a.ReleaseAlerts {
		t.Fatalf("a new install: %+v", a)
	}
	send(url, http.MethodPut, "/api/updates/settings", `{"rackward_releases":true,"release_alerts":false}`, 204)
	if a := get(url); a.AskReleases || !a.RackwardReleases || a.ReleaseAlerts {
		t.Fatalf("after yes: %+v", a)
	}
	cache := func(v string) {
		rel, _ := json.Marshal(updates.Release{Version: v})
		if err := st.PutReleaseCache(context.Background(), []store.Cached{{Key: feeds.RackwardKey, Data: string(rel), FetchedAt: time.Now()}}, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	cache("1.2.0")
	if a := get(url); a.Latest == nil || !a.Latest.Newer || a.Latest.Dismissed {
		t.Fatalf("banner: %+v", a.Latest)
	}
	send(url, http.MethodPost, "/api/about/dismiss", `{"version":"1.2.0"}`, 204)
	if a := get(url); !a.Latest.Dismissed || !a.Latest.Newer {
		t.Errorf("closed: %+v", a.Latest)
	}
	cache("1.3.0") // the next release shows again
	if a := get(url); a.Latest.Dismissed {
		t.Errorf("the next release stays closed: %+v", a.Latest)
	}
	send(url, http.MethodPost, "/api/about/dismiss", `{"version":"x"}`, 400)
}
