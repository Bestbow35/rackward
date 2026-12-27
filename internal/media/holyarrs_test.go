package media

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestHolyArrs(t *testing.T) {
	s := parse(t, serverFixture(t, "holyarrs"))
	a := s.app("holyarrs-01")
	if a == nil || !a.Up || a.Version != "1.4.15" || !a.TakesRequests {
		t.Fatalf("app %+v", a)
	}
	var stats, said, secs []string
	for _, x := range a.Stats {
		stats = append(stats, x.Label+" "+x.Value)
	}
	if !slices.Equal(stats, []string{"requests 14", "waiting for approval 1", "movies in queue 1", "shows in queue 2", "music in queue 3",
		"shows needing a decision 1", "music needing a decision 2"}) {
		t.Errorf("stats %q", stats)
	}
	// An error that hasn't lasted isn't one, and an update is only good to know.
	for _, i := range a.Issues {
		said = append(said, i.Level+" "+i.Source+": "+i.Message)
	}
	if !slices.Equal(said, []string{"warning /data/tv: less than 100 GB is free", "info HolyArrs: version 1.4.16 is available",
		"warning Jellyfin: it couldn't reach this media server the last time it tried"}) {
		t.Errorf("issues %q", said)
	}
	for _, x := range a.Folders.Sections {
		secs = append(secs, x.Type+" "+strings.Join(x.Roots, ","))
	}
	if !slices.Equal(secs, []string{"movie /data/movies", "show /data/tv"}) || !slices.Equal(a.Folders.Music, []string{"/data/music"}) {
		t.Errorf("folders %q, music %q", secs, a.Folders.Music)
	}
	if len(a.Folders.Disks) != 1 || a.Folders.Disks[0].Free != 400 { // the other one's size isn't known
		t.Errorf("disks %+v", a.Folders.Disks)
	}
	st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	var edges []string
	for _, e := range st.Edges {
		edges = append(edges, e.From+" "+e.Role+" "+e.To)
	}
	if !slices.Equal(edges, []string{"holyarrs-01 indexer prowlarr-01", "holyarrs-01 download sabnzbd-01"}) {
		t.Errorf("edges %q", edges)
	}
}

// Every state an ask can be in, and the downloads nobody asked for.
func TestHolyArrsStages(t *testing.T) {
	st, _ := Build(parse(t, serverFixture(t, "holyarrs")), nil, Inventory{}, Options{Stuck: stuck})
	byID := map[int]store.MediaRequest{}
	for _, r := range st.Requests {
		byID[r.ID] = r
	}
	want := []struct {
		id           int
		stage, says  string // stage@app; a piece of the detail or reason
		page         string
		stuck, waits bool
	}{
		{1, "pending@holyarrs-01", "", "/title/movie/9001", false, false},
		{2, "declined@holyarrs-01", "", "/title/movie/9002", false, false},
		{3, "available@holyarrs-01", "", "/title/show/9003", false, false},
		{4, "searching@holyarrs-01", "nothing good enough found yet", "/title/movie/9004", false, false},
		{5, "downloading@sabnzbd-01", "", "/title/movie/9005", false, false},
		{6, "importing@holyarrs-01", "could be matched to episode 3", "/title/show/9006", true, false},
		{7, "unreleased@holyarrs-01", "out on 2027-02-01", "/title/movie/9007", false, false},
		{8, "sending@holyarrs-01", "isn't kept up to date", "/title/movie/9008", false, true},
		{9, "sending@holyarrs-01", "deleted from the Library", "/title/movie/9009", true, false},
		{10, "sending@holyarrs-01", "being added", "/title/movie/9010", false, false},
		{11, "downloading@sabnzbd-01", "", "", false, false}, // two albums of one artist, and a third nobody asked for
		{12, "importing@holyarrs-01", "more than one track has this name", "", true, false},
		{-33, "downloading@sabnzbd-01", "", "", false, false},
		{-34, "importing@holyarrs-01", "no file in the download matched", "", true, false},
	}
	if len(byID) != len(want) { // the downloads of asks 5, 6, 11, and 12 aren't listed twice
		t.Errorf("%d requests, want %d", len(byID), len(want))
	}
	for _, x := range want {
		r := byID[x.id]
		if got := r.Stage + "@" + r.StageApp; got != x.stage || r.Stuck != x.stuck || r.Waits != x.waits ||
			!strings.Contains(r.Detail+" "+r.Reason, x.says) || r.Manager != "holyarrs-01" || r.ManagerPath != x.page {
			t.Errorf("%d: want %+v, got %s %+v", x.id, x, got, r)
		}
	}
	if r := byID[5]; r.Progress != 0.4 || r.DownloadPath != "/data/downloads/Salt.Road.2025" || r.Year != 2025 {
		t.Errorf("a download: %+v", r)
	}
	if r := byID[11]; r.Title != "Paper Lanterns · Second Light" || r.Type != "music" || r.Progress != 0.6 || r.DownloadPath != "/data/downloads/Second.Light" {
		t.Errorf("an album somebody asked for: %+v", r)
	}
	if r := byID[-33]; r.Title != "Northern Line · S02E04" || r.Type != "tv" || r.Progress != 0.25 {
		t.Errorf("one nobody asked for: %+v", r)
	}
	if r := byID[-34]; r.Title != "Paper Lanterns · First Light" || r.Type != "music" {
		t.Errorf("an album: %+v", r)
	}
}

// The steps newer or older versions may give, or leave out.
func TestHolyAskPlace(t *testing.T) {
	for _, x := range []struct{ name, more, stage, says string }{
		{"searching", `"step":{"kind":"searching"}`, StageSearching, ""},
		{"nothing found", `"step":{"kind":"waiting"}`, StageSearching, "nothing found yet"},
		{"its download failed", `"step":{"kind":"waiting","failed":true}`, StageSearching, "the download failed"},
		{"only a download", `"download":{"phase":"stalled","progress":0.5}`, StageDownloading, "the download is stalled"},
		{"waits for its turn", `"step":{"kind":"downloading"},"download":{"phase":"waiting","progress":0}`, StageDownloading, "waiting in the download client"},
		{"downloading, no figure", `"step":{"kind":"downloading"}`, StageDownloading, ""},
		{"importing, no figure", `"step":{"kind":"importing"}`, StageImporting, ""},
		{"to be imported", `"step":{"kind":"importing"},"download":{"phase":"waiting_to_import"}`, StageImporting, "waiting to be imported"},
		{"admin, nothing downloaded", `"step":{"kind":"waiting_on_admin"}`, StageSearching, holyDecide},
		{"refused", `"step":{"kind":"waiting_on_admin"},"download":{"phase":"import_refused"}`, StageImporting, holyDecide},
		{"an older one refused, another on its way", `"step":{"kind":"downloading"},"download":{"phase":"import_refused"}`, StageDownloading, ""},
		{"nothing left to get", `"download":{"phase":"import_refused"}`, StageSending, ""},
		{"never added", `"title_id":null`, StageSending, "never added"},
		{"a new step", `"step":{"kind":"transcoding","text":"being converted"}`, StageSending, "being converted"},
	} {
		raw := serverFixture(t, "holyarrs")
		raw["holyarrs-01/"+holyDownloadsFile] = []byte(`{"downloads":[]}`)
		raw["holyarrs-01/"+holyAsksFile] = []byte(`{"asks":[{"id":1,"kind":"movie","name":"A","state":"approved","title_id":1,"asked_at":"2026-12-23T11:00:00Z",` + x.more + `}]}`)
		st, _ := Build(parse(t, raw), nil, Inventory{}, Options{Stuck: stuck})
		if r := only(t, st); r.Stage != x.stage || !strings.Contains(r.Detail+" "+r.Reason, x.says) {
			t.Errorf("%s: %+v", x.name, r)
		}
	}
}

// A download whose files were refused keeps saying so after another copy arrived: it isn't on its way.
func TestHolyArrsRefusedIsHistory(t *testing.T) {
	v := holyDownloads{Downloads: []holyDownload{{ID: 40, Phase: "import_refused", TitleID: 7, Kind: "movie"}, {ID: 41, Phase: "importing", TitleID: 7, Kind: "movie"}}}
	if v.tidy(); len(v.Downloads) != 1 || v.Downloads[0].ID != 41 {
		t.Errorf("%+v", v.Downloads)
	}
}

// Its reasons name the person who decided; Rackward keeps none.
func TestHolyNameless(t *testing.T) {
	for _, x := range [][2]string{
		{"it was turned down: turned down by A. (Ana) Lee on Needs a decision", "it was turned down: turned down on Needs a decision"},
		{"stopped looking (Ana (home))", "stopped looking"},
		{"Marked failed by A. Lee.", "Marked failed"},
		{"removed by Ana", "removed"},
		{"no Release passed the Pick rules (0 found, 0 refused)", "no Release passed the Pick rules (0 found, 0 refused)"},
		{"the import was stopped by a full disk", "the import was stopped by a full disk"},
	} {
		in, want := x[0], x[1]
		if got := holyNameless(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// What has arrived is announced as what it is: HolyArrs doesn't play it.
func TestHolyArrsArrives(t *testing.T) {
	raw := serverFixture(t, "holyarrs")
	before, _ := Build(parse(t, raw), nil, Inventory{}, Options{Stuck: stuck})
	asks := bytes.Replace(raw["holyarrs-01/"+holyAsksFile], []byte(`"name": "Salt Road",
      "year": 2025,
      "state": "approved"`), []byte(`"name": "Salt Road", "year": 2025, "state": "available"`), 1)
	if bytes.Equal(asks, raw["holyarrs-01/"+holyAsksFile]) {
		t.Fatal("the fixture has no Salt Road")
	}
	raw["holyarrs-01/"+holyAsksFile] = asks
	raw["holyarrs-01/"+holyDownloadsFile] = []byte(`{"downloads":[]}`)
	_, evs := Build(parse(t, raw), before, Inventory{}, Options{Stuck: stuck})
	var said []string
	for _, e := range evs {
		if e.Kind == model.EventMediaRequestAvailable {
			said = append(said, e.Summary)
		}
	}
	if len(said) != 1 || !strings.Contains(said[0], "Salt Road") || !strings.Contains(said[0], "is ready to watch") {
		t.Errorf("announced %q", said)
	}
}

func TestHolyArrsLibrary(t *testing.T) {
	s := parse(t, serverFixture(t, "holyarrs"))
	i := slices.IndexFunc(s.Libraries, func(l store.MediaLibrary) bool { return l.Kind == "holyarrs" })
	if i < 0 {
		t.Fatal("no library")
	}
	l := s.Libraries[i]
	by := map[string]store.MediaItem{}
	for _, it := range l.Items {
		by[it.Title] = it
	}
	if len(by) != 7 {
		t.Fatalf("items %+v", l.Items)
	}
	if x := by["Two Copies"]; x.Files != 2 || x.Size != 20000 || x.Root != "/data/movies" || x.Paths[1] != "Two Copies (2020)/4K.mkv" {
		t.Errorf("two files: %+v", x)
	}
	if x := by["Gone Missing"]; x.Files != 0 || !x.Released {
		t.Errorf("its file is gone: %+v", x)
	}
	if x := by["Next Winter"]; x.Files != 0 || x.Released {
		t.Errorf("not out: %+v", x)
	}
	if x := by["Northern Line"]; x.Files != 10 || x.Episodes != 12 || !slices.Equal(x.Paths, []string{"Northern Line"}) || !slices.Equal(x.IDs, []string{"tmdb:9201", "tvdb:9301"}) {
		t.Errorf("a show: %+v", x)
	}
	if x := by["Glass Orchard"]; !slices.Equal(x.IDs, []string{"tvdb:9302"}) {
		t.Errorf("a TVDB ID in the wrong field: %+v", x)
	}
	if x := by["Paper Lanterns"]; x.Type != "artist" || x.Files != 12 || x.Episodes != 20 || !slices.Equal(x.Paths, []string{"Paper Lanterns"}) {
		t.Errorf("an artist: %+v", x)
	}

	// It is compared with a media server as a Radarr and a Sonarr are.
	player := store.MediaLibrary{App: "jellyfin", Kind: "jellyfin", ReadAt: l.ReadAt,
		Sections: []store.MediaSection{{Key: "m", Title: "Movies", Type: "movie"}, {Key: "s", Title: "Shows", Type: "show"}},
		Items: []store.MediaItem{
			{Section: "m", Type: "movie", Title: "The Lamplighter", IDs: []string{"imdb:tt9000101"}, Files: 1},
			{Section: "s", Type: "show", Title: "Northern Line", IDs: []string{"tvdb:9301"}, Files: 9},
			{Section: "s", Type: "show", Title: "Glass Orchard", IDs: []string{"tvdb:9302"}, Files: 6}}}
	cs := Compare([]store.MediaLibrary{l, player}, nil)
	if len(cs) != 2 {
		t.Fatalf("%d comparisons", len(cs))
	}
	if m := cs[0]; m.ArrHas != 2 || m.Matched != 1 || !slices.Equal(titlesOf(m.MissingInPlex), []string{"Two Copies"}) {
		t.Errorf("movies %+v", m)
	}
	if sh := cs[1]; sh.Matched != 2 || !slices.Equal(titlesOf(sh.Episodes), []string{"Northern Line"}) {
		t.Errorf("shows %+v", sh)
	}
}

// holyServer answers with the fixture, to the key "k" only.
func holyServer(t *testing.T, raw collector.Raw, seen *[]string) *httptest.Server {
	t.Helper()
	body := map[string][]byte{"/api/v1/titles": raw["holyarrs-01/"+holyTitlesFile]}
	for _, e := range holyBase(40) {
		path, _, _ := strings.Cut(e.path, "?")
		body[path] = raw["holyarrs-01/"+e.file]
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.URL.RequestURI())
		if r.Method != http.MethodGet || r.Header.Get("X-Api-Key") != "k" {
			t.Errorf("%s %s with %q", r.Method, r.URL.Path, r.Header.Get("X-Api-Key"))
		}
		if len(body[r.URL.Path]) == 0 {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body[r.URL.Path])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func holySource(t *testing.T, url string) *Fetcher {
	t.Helper()
	f, err := NewFetcher([]*Source{{App: App{Name: "holyarrs", Kind: "holyarrs", URL: url}, Key: "k"}}, 2*time.Second, 40, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestHolyArrsFetch(t *testing.T) {
	var seen []string
	f := holySource(t, holyServer(t, serverFixture(t, "holyarrs"), &seen).URL)
	f.Library = map[string]bool{"holyarrs": true}
	raw, err := f.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s := parse(t, raw)
	if a := s.app("holyarrs"); !a.Up || a.Version != "1.4.15" || len(s.Requests) != 14 || len(s.Libraries) != 1 || len(s.Libraries[0].Items) != 7 {
		t.Errorf("app %+v, %d requests, libraries %+v", a, len(s.Requests), s.Libraries)
	}
	if !slices.Contains(seen, "/api/v1/asks?limit=40") {
		t.Errorf("asked for %q", seen)
	}
}

// The key of an account that may not change settings isn't told the media servers: nothing to warn about. Any other read is.
func TestHolyArrsLimitedKey(t *testing.T) {
	for path, warns := range map[string]bool{"/api/v1/media-servers": false, "/api/v1/sources": true} {
		var seen []string
		up := holyServer(t, serverFixture(t, "holyarrs"), &seen)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == path {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			up.Config.Handler.ServeHTTP(w, r)
		}))
		raw, err := holySource(t, srv.URL).Fetch(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := len(raw["holyarrs/warnings.txt"]) > 0; got != warns || !parse(t, raw).app("holyarrs").Up {
			t.Errorf("%s: %s", path, raw["holyarrs/warnings.txt"])
		}
	}
}

func TestHolyArrsRefused(t *testing.T) {
	for code, want := range map[int]string{200: "doesn't answer as HolyArrs", 401: "refused the key", 403: "manages the library", 404: "doesn't answer as HolyArrs"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{}`))
		}))
		raw, err := holySource(t, srv.URL).Fetch(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if a := parse(t, raw).app("holyarrs"); a.Up || !strings.Contains(a.Error, want) {
			t.Errorf("%d: %+v", code, a)
		}
	}
}

// Who asked and decided, and keys in the addresses of other apps, are dropped before anything is kept.
func TestHolyArrsPrune(t *testing.T) {
	for file, body := range map[string]string{
		holyAsksFile:      `{"asks":[{"id":1,"kind":"movie","name":"A","state":"turned_down","asked_by":"SECRET","asker":{"name":"SECRET"},"note":"SECRET","decided_by":"SECRET"}]}`,
		holySourcesFile:   `{"sources":[{"name":"A","url":"http://u:SECRET@10.0.0.9:9696/1/api?apikey=SECRET","last_error":"SECRET"}]}`,
		holyClientsFile:   `{"downloaders":[{"name":"A","url":"10.0.0.8:8080/SECRET","username":"SECRET"}]}`,
		holyServersFile:   `{"media_servers":[{"name":"A","url":"https://10.0.0.7/?X-Token=SECRET","token":"SECRET"}]}`,
		holyDownloadsFile: `{"downloads":[{"id":0,"phase":"downloading","title":"SECRET"},{"id":4,"phase":"imported","title":"SECRET"},{"id":5,"phase":"paused","release":"SECRET"}]}`,
	} {
		b, err := prune("holyarrs", file, []byte(body))
		if err != nil || strings.Contains(string(b), "SECRET") {
			t.Errorf("%s: %s, %v", file, b, err)
		}
		if file == holySourcesFile && !strings.Contains(string(b), `"http://10.0.0.9:9696"`) {
			t.Errorf("the address is gone too: %s", b)
		}
	}
}

func TestHolyArrsReads(t *testing.T) {
	for _, x := range []struct {
		method, path string
		ok           bool
	}{
		{"GET", "/api/v1/health", true},
		{"GET", "/holy/api/v1/downloads/view?limit=200", true},
		{"GET", "/api/v1/titles", true},
		{"POST", "/api/v1/asks", false},
		{"DELETE", "/api/v1/titles", false},
		{"GET", "/api/v1/titles/4", false},
		{"GET", "/api/v1/auth/keys", false},
		{"GET", "/api/v1/people", false},
		{"GET", "/api/v1/settings/downloaders", false},
		{"GET", "/api/v1/auth/keys%2Fapi/v1/health%3F", false},
	} {
		n := &reached{}
		resp, err := holyReads{n}.RoundTrip(httptest.NewRequest(x.method, x.path, nil))
		if err == nil {
			_ = resp.Body.Close()
		}
		if (err == nil) != x.ok || (n.n == 1) != x.ok {
			t.Errorf("%s %s: %v", x.method, x.path, err)
		}
	}
}

func TestIdentifyHolyArrs(t *testing.T) {
	for title, want := range map[string]string{"HolyArrs": "holyarrs", "Another app": ""} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/auth/state":
				_, _ = w.Write([]byte(`{"needs_setup":false,"min_password_length":8,"ways":["password"]}`))
			case "/login":
				_, _ = w.Write([]byte(`<!doctype html><html><head><title>` + title + `</title></head></html>`))
			default:
				http.NotFound(w, r)
			}
		}))
		kind, _ := identify(context.Background(), srv.Client(), srv.URL)
		srv.Close()
		if kind != want {
			t.Errorf("%s: got %q", title, kind)
		}
	}
}
