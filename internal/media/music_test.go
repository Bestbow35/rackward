package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Lidarr's downloads and library, and Navidrome's figures (decision 0098).
func TestMusic(t *testing.T) {
	s := parse(t, serverFixture(t, "music"))
	st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	got := map[string]store.MediaRequest{}
	for _, r := range st.Requests {
		if r.Type != "music" || r.App != "lidarr-01" || r.Manager != "lidarr-01" {
			t.Errorf("%+v", r)
		}
		got[r.Title] = r
	}
	if len(got) != 3 {
		t.Fatalf("downloads %+v", got)
	}
	if r := got["The Placeholders · First Album"]; r.Stage != StageDownloading || r.StageApp != "sabnzbd-01" || r.Year != 2019 ||
		r.ManagerPath != "/album/00000000-0000-4000-8000-000000000011" {
		t.Errorf("first %+v", r)
	}
	if r := got["The Placeholders · Second Album"]; r.Stage != StageImporting || !r.Held || !strings.Contains(r.Detail, "not close enough") {
		t.Errorf("second %+v", r)
	}
	if _, ok := got["The Placeholders · 2 albums"]; !ok {
		t.Errorf("no download of two albums in %+v", got)
	}
	if !slices.ContainsFunc(st.Edges, func(e store.MediaEdge) bool { return e.From == "lidarr-01" && e.To == "sabnzbd-01" }) {
		t.Errorf("edges %+v", st.Edges)
	}

	var lib store.MediaLibrary
	for _, l := range s.Libraries {
		if l.App == "lidarr-01" {
			lib = l
		}
	}
	if x := Sum(lib, "artist", ""); x.Titles != 3 || x.WithFile != 2 || x.Missing != 1 || x.Episodes != 34 || x.Size != 1200000000 {
		t.Errorf("library %+v", x)
	}

	n := s.app("navidrome-01")
	if !n.Up || n.Version != "0.65.0" || n.Scan == nil || n.Scan.Running || n.Scan.EndedAt == nil ||
		!slices.Equal(n.Stats, []Stat{{Label: "songs", Value: "34"}, {Label: "playing", Value: "2"}}) {
		t.Errorf("navidrome %+v", n)
	}
	if p := s.app("plex-01"); !slices.Equal(p.Folders.Music, []string{"/data/media/music"}) || len(p.Folders.Sections) != 1 {
		t.Errorf("plex %+v", p.Folders)
	}

	areas := []model.StorageArea{{Source: "nas", Name: "tank/media/music", Kind: model.AreaDataset, Used: 1}}
	for _, kind := range []string{"lidarr", "plex"} { // Lidarr's folder, or without it the media server's
		apps := slices.DeleteFunc(slices.Clone(st.Apps), func(a store.MediaApp) bool { return a.Kind != kind })
		if f := FindStorage(areas, apps, nil)[StoreMusic]; len(f.Picks) != 1 || f.Picks[0].Key != "nas|tank/media/music" {
			t.Errorf("%s: music storage %+v", kind, f)
		}
	}
}

func TestNavidromeScan(t *testing.T) {
	raw := serverFixture(t, "music")
	set := func(scan string) *AppState {
		raw["navidrome-01/"+naviScanFile] = []byte(`{"subsonic-response":{"status":"ok","type":"navidrome","scanStatus":` + scan + `}}`)
		return parse(t, raw).app("navidrome-01")
	}
	if a := set(`{"scanning":true,"count":7,"lastScan":"0001-01-01T00:00:00Z"}`); !a.Scan.Running || a.Scan.EndedAt != nil || a.Stats[0].Label == "songs" {
		t.Errorf("scanning %+v", a) // what it has seen so far isn't how many songs it has
	}
	if a := set(`{"scanning":false,"count":0,"lastScan":"2026-12-19T11:00:00Z"}`); !hasIssue(a, "warning", "found no songs") {
		t.Errorf("empty %+v", a.Issues)
	}
	if a := set(`{"scanning":false,"count":3,"lastScan":"2026-12-19T11:00:00Z","error":"no such folder"}`); a.Scan.Result != "failed" || !hasIssue(a, "warning", "no such folder") {
		t.Errorf("failed %+v", a.Issues)
	}
}

// The password never leaves, nothing but the three reads does, and a refused login isn't repeated.
func TestNavidromeFetch(t *testing.T) {
	const password = "made-up-secret"
	var refuse atomic.Bool
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if strings.Contains(r.URL.String(), password) || q.Get("f") != "json" || (q.Get("apiKey") == "") == (q.Get("u") == "") {
			t.Errorf("request %s", r.URL)
		}
		if refuse.Load() {
			_, _ = w.Write([]byte(`{"subsonic-response":{"status":"failed","type":"navidrome","error":{"code":40,"message":"Wrong username or password"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"subsonic-response":{"status":"ok","type":"navidrome","serverVersion":"0.65.0 (x)","scanStatus":{"scanning":false,"count":5},
			"nowPlaying":{"entry":[{"username":"somebody","title":"A Song"}]}}}`))
	}))
	defer srv.Close()
	read := func(f *Fetcher) (*AppState, collector.Raw) {
		raw, err := f.Fetch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return parse(t, raw).app("n"), raw
	}
	for _, key := range []string{"reader:" + password, "an-api-key"} {
		src := &Source{App: App{Name: "n", Kind: "navidrome", URL: srv.URL}, Key: key}
		f, err := NewFetcher([]*Source{src}, 5*time.Second, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		a, raw := read(f)
		if !a.Up || a.Stats[0].Value != "5" || a.Stats[1].Value != "1" {
			t.Errorf("%+v", a)
		}
		for name, b := range raw {
			if strings.Contains(string(b), "somebody") || strings.Contains(string(b), "A Song") || strings.Contains(string(b), "keyid:") {
				t.Errorf("%s keeps %s", name, b)
			}
		}
		resp, err := src.client.Get(srv.URL + "/rest/startScan") //nolint:bodyclose,noctx // refused before it leaves
		if err == nil || resp != nil {
			t.Error("startScan left")
		}
		refuse.Store(true)
		if a, _ := read(f); a.Up || !strings.Contains(a.Error, "refused the login") {
			t.Errorf("refused %+v", a)
		}
		n := calls.Load()
		if a, _ := read(f); a.Up || calls.Load() != n {
			t.Errorf("asked again: %+v", a)
		}
		refuse.Store(false)
	}
}

func TestIdentifyNavidrome(t *testing.T) {
	if v, ok := identifyNavidrome([]byte(`{"subsonic-response":{"status":"failed","type":"navidrome","serverVersion":"0.64.2 (x)","error":{"code":10}}}`)); !ok || v != "0.64.2" {
		t.Error(v, ok)
	}
	if _, ok := identifyNavidrome([]byte(`{"subsonic-response":{"status":"failed","type":"gonic"}}`)); ok {
		t.Error("another Subsonic server taken for Navidrome")
	}
}
