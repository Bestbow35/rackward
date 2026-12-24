package media

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

const (
	tofaMovies = "00000000-0000-4000-8000-000000000011"
	tofaShows  = "00000000-0000-4000-8000-000000000012"
	tofaFamily = "00000000-0000-4000-8000-000000000013"
)

func titlesOf(l []Entry) []string {
	var out []string
	for _, e := range l {
		out = append(out, e.Title)
	}
	return out
}

func TestTofa(t *testing.T) {
	s := parse(t, serverFixture(t, "tofa"))
	a := s.app("tofa-01")
	if a == nil || !a.Up || a.Version != "0.14.0" {
		t.Fatalf("app %+v", a)
	}
	if !slices.Equal(a.Stats, []Stat{{Label: "libraries", Value: "4"}, {Label: "playing", Value: "2"}}) {
		t.Errorf("stats %+v", a.Stats)
	}
	var said []string
	for _, i := range a.Issues {
		said = append(said, i.Level+": "+i.Message)
	}
	if !slices.Equal(said, []string{"warning: it can't watch the folders of Shows: new files show up only when it scans",
		"info: version 0.14.1 is available", "error: it can't reach the folder of Shows"}) {
		t.Errorf("issues %q", said)
	}
	if a.Scan == nil || !a.Scan.Running || a.Scan.Percent == nil || *a.Scan.Percent != 25 || a.Scan.Result != "failed" ||
		a.Scan.EndedAt.Format(time.RFC3339) != "2026-12-23T04:00:00Z" {
		t.Errorf("scan %+v", a.Scan)
	}
	// The mixed library counts as one of each; the one of other videos isn't read.
	var secs []string
	for _, x := range a.Folders.Sections {
		secs = append(secs, x.Title+" "+x.Type)
	}
	if !slices.Equal(secs, []string{"Movies movie", "Shows show", "Family movie", "Family show"}) {
		t.Errorf("sections %v", secs)
	}

	cs := Compare(s.Libraries, nil)
	if len(cs) != 2 {
		t.Fatalf("%d comparisons", len(cs))
	}
	m, sh := cs[0], cs[1]
	if m.ArrHas != 4 || m.Matched != 3 || !slices.Equal(titlesOf(m.MissingInPlex), []string{"The Long Tide"}) || len(m.OnlyInPlex) != 0 || len(m.Duplicates) != 0 {
		t.Errorf("movies %+v", m)
	}
	if sh.Matched != 2 || len(sh.Episodes) != 1 || sh.Episodes[0].Title != "Northern Line" || sh.Episodes[0].Plex != 2 || sh.Episodes[0].Arr != 3 {
		t.Errorf("shows %+v", sh)
	}
	// A single episode's TVDB ID may be the episode's: not taken for the show's.
	if !slices.Equal(titlesOf(sh.MissingInPlex), []string{"One Night Only"}) {
		t.Errorf("missing shows %v", titlesOf(sh.MissingInPlex))
	}
}

// Tofa gives a size per library. A mixed one has none for its movies alone, so then there is no total.
func TestTofaSize(t *testing.T) {
	s := parse(t, serverFixture(t, "tofa"))
	i := slices.IndexFunc(s.Libraries, func(l store.MediaLibrary) bool { return l.Kind == "tofa" })
	if i < 0 {
		t.Fatal("no library")
	}
	l := s.Libraries[i]
	if n := Sum(l, "movie", tofaMovies).Size; n != 12<<30 {
		t.Errorf("Movies: %d", n)
	}
	if n := LibrarySize(l, "movie", nil); n != 0 {
		t.Errorf("with the mixed library: %d", n)
	}
	if n := LibrarySize(l, "movie", []string{"tofa-01/" + tofaFamily}); n != 12<<30 {
		t.Errorf("without it: %d", n)
	}
}

// tofaServer answers as Tofa does; status is what it says to a key asking for a running scan.
func tofaServer(t *testing.T, status int, seen *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.URL.Path)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s %s with %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		body := map[string]string{
			"/api/v1/system/info": `{"version":"0.14.0","server_id":null,"requests_available":true}`,
			"/api/v1/libraries": `[{"id":"` + tofaMovies + `","name":"Movies","media_type":"movie","path":null,"paths":null,"stats":null},
				{"id":"` + tofaShows + `","name":"Shows","media_type":"tv","library_kind":"tv"}]`,
			"/api/v1/libraries/" + tofaMovies + "/scan/status": `{"phase":"idle","last_scan":null}`,
			"/api/v1/libraries/" + tofaShows + "/scan/status":  `{"phase":"discovering"}`,
			"/api/v1/libraries/" + tofaMovies + "/scan/runs": `[{"result":"completed","ended_at":"2026-12-23T03:00:00.5Z"},
				{"result":"failed","ended_at":"2026-12-22T03:00:00Z"}]`,
			"/api/v1/libraries/" + tofaShows + "/scan/runs": `[]`,
			"/api/v1/requests": `{"requests":[]}`,
		}[r.URL.Path]
		switch {
		case strings.HasSuffix(r.URL.Path, "/scan/status") && status != http.StatusOK:
			w.WriteHeader(status)
		case body == "": // now playing and updates: not for this key
			w.WriteHeader(http.StatusForbidden)
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// What a read-only key may not see is done without, with no warning, and a refused scan isn't asked for every round.
func TestTofaReadOnlyKey(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusForbidden} {
		var seen []string
		srv := tofaServer(t, status, &seen)
		src := &Source{App: App{Name: "tofa", Kind: "tofa", URL: srv.URL}, Key: "k"}
		f, err := NewFetcher([]*Source{src}, 2*time.Second, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		var a *AppState
		for range 2 {
			raw, err := f.Fetch(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			a = parse(t, raw).app("tofa")
		}
		if !a.Up || len(a.Issues) != 0 || len(a.Stats) != 2 { // libraries and requests
			t.Errorf("%d: %+v", status, a)
		}
		asked := 0
		for _, p := range seen {
			if strings.HasSuffix(p, "/scan/status") {
				asked++
			}
		}
		if status == http.StatusOK {
			if a.Scan == nil || !a.Scan.Running || a.Scan.Percent != nil || asked != 4 {
				t.Errorf("status answered: %+v, asked %d times", a.Scan, asked)
			}
		} else if a.Scan == nil || a.Scan.Running || a.Scan.Result != "ok" || asked != 1 {
			t.Errorf("status refused: %+v, asked %d times", a.Scan, asked)
		}
	}
}

func TestTofaRefusedKey(t *testing.T) {
	for code, want := range map[int]string{401: "refused the key", 404: "doesn't answer as Tofa"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		src := &Source{App: App{Name: "tofa", Kind: "tofa", URL: srv.URL}, Key: "k"}
		f, err := NewFetcher([]*Source{src}, 2*time.Second, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := f.Fetch(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if a := parse(t, raw).app("tofa"); a.Up || !strings.Contains(a.Error, want) {
			t.Errorf("%d: %+v", code, a)
		}
	}
}

// The whole library, page after page, and a list that never ends is an error.
func TestTofaLibraryPages(t *testing.T) {
	for _, loops := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/system/info":
				_, _ = w.Write([]byte(`{"version":"0.14.0"}`))
			case "/api/v1/libraries":
				_, _ = w.Write([]byte(`[{"id":"` + tofaFamily + `","name":"Family","media_type":"movie","library_kind":"mixed"}]`))
			case "/api/v1/media/files":
				switch after := r.URL.Query().Get("after"); {
				case r.URL.Query().Get("library_id") != tofaFamily:
					t.Errorf("asked for %s", r.URL.RawQuery)
				case after == "" || loops:
					_, _ = w.Write([]byte(`{"items":[{"media_file_id":"f1","media_id":"m1","media_type":"movie","title":"A","available":true,"tvdb_id":null}],"next_after":"f1"}`))
				default:
					_, _ = w.Write([]byte(`{"items":[{"media_file_id":"f2","media_id":"m2","media_type":"tv","title":"B","available":true,"season_number":0,"episode_number":1}],"next_after":null}`))
				}
			default:
				w.WriteHeader(http.StatusForbidden)
			}
		}))
		src := &Source{App: App{Name: "tofa", Kind: "tofa", URL: srv.URL}, Key: "k"}
		f, err := NewFetcher([]*Source{src}, 2*time.Second, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		f.Library = map[string]bool{"tofa": true}
		raw, err := f.Fetch(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		libs := parse(t, raw).Libraries
		if len(libs) != 1 {
			t.Fatalf("libraries %+v", libs)
		}
		if loops {
			if !strings.Contains(libs[0].Error, "doesn't end") {
				t.Errorf("a list without an end: %+v", libs[0])
			}
			continue
		}
		if l := libs[0]; l.Error != "" || len(l.Items) != 2 || l.Items[0].Type != "movie" || l.Items[1].Type != "show" || l.Items[1].Files != 1 {
			t.Errorf("library %+v", l)
		}
	}
}

func TestTofaScanOf(t *testing.T) {
	at := func(n int) tofaScan { return tofaScan{Phase: "scanning", Processed: n, Total: 100} }
	if x := tofaScanOf([]tofaScan{at(80), at(20)}, nil); !x.Running || *x.Percent != 20 {
		t.Errorf("two at once: %+v", x)
	}
	if x := tofaScanOf([]tofaScan{at(80), {Phase: "fetching_metadata"}}, nil); !x.Running || x.Percent != nil {
		t.Errorf("one doesn't say how far: %+v", x)
	}
	if x := tofaScanOf([]tofaScan{{Phase: "idle"}}, nil); x != nil {
		t.Errorf("never scanned: %+v", x)
	}
}

// Who watches what, from where and with which login is dropped before anything is kept.
func TestTofaPrune(t *testing.T) {
	for file, body := range map[string]string{
		tofaPlayingFile:          `{"sessions":[{"username":"SECRET","media_title":"SECRET","device_name":"SECRET"}],"downloads":[{"client_ip":"SECRET"}]}`,
		tofaInfoFile:             `{"version":"1","relay_endpoint":"SECRET","ephemeral_storage":{"data_dir":"SECRET"}}`,
		tofaUpdateFile:           `{"state":"idle","helper_log":{"lines":["SECRET"]},"signature":"SECRET"}`,
		tofaStatusDir + "x.json": `{"phase":"scanning","current_directory":"SECRET","ratings_current_title":"SECRET"}`,
	} {
		b, err := prune("tofa", file, []byte(body))
		if err != nil || strings.Contains(string(b), "SECRET") {
			t.Errorf("%s: %s, %v", file, b, err)
		}
	}
	b, _ := prune("tofa", tofaPlayingFile, []byte(`{"sessions":[{"a":1},{"a":2}]}`))
	var v tofaPlaying
	if json.Unmarshal(b, &v) != nil || len(v.Sessions) != 2 {
		t.Errorf("playing: %s", b)
	}
}

type reached struct{ n int }

func (r *reached) RoundTrip(*http.Request) (*http.Response, error) {
	r.n++
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestTofaReads(t *testing.T) {
	for _, x := range []struct {
		method, path string
		ok           bool
	}{
		{"GET", "/api/v1/system/info", true},
		{"GET", "/tofa/api/v1/media/files?library_id=x", true},
		{"GET", "/api/v1/libraries/" + tofaMovies + "/scan/runs", true},
		{"POST", "/api/v1/libraries", false},
		{"GET", "/api/v1/libraries/" + tofaMovies + "/scan", false},
		{"GET", "/api/v1/requests", true},
		{"POST", "/api/v1/requests", false},
		{"PATCH", "/api/v1/requests/x", false},
		{"GET", "/api/v1/requests/rights", false},
		{"GET", "/api/v1/users", false},
		{"GET", "/api/v1/system/watch-history", false},
		{"GET", "/api/v1/auth/api-keys", false},
		{"GET", "/api/v1/libraries/..%2Fusers/scan/status", false},
	} {
		n := &reached{}
		resp, err := tofaReads{n}.RoundTrip(httptest.NewRequest(x.method, x.path, nil))
		if err == nil {
			_ = resp.Body.Close()
		}
		if (err == nil) != x.ok || (n.n == 1) != x.ok {
			t.Errorf("%s %s: %v", x.method, x.path, err)
		}
	}
}

func TestIdentifyTofa(t *testing.T) {
	for want, status := range map[string]string{
		"tofa": `{"claimed":true,"claim_pending":false,"connect_url":"https://example.org/x"}`,
		"":     `{"claimed":true}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/auth/status":
				_, _ = w.Write([]byte(status))
			case "/api/v1/health":
				_, _ = w.Write([]byte(`{"status":"ok","database":"ok","version":"0.14.0"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		kind, version := identify(context.Background(), srv.Client(), srv.URL)
		srv.Close()
		if kind != want || want != "" && version != "0.14.0" {
			t.Errorf("want %q, got %q %q", want, kind, version)
		}
	}
}

// A Seerr can't check Tofa: with only a Tofa here, its own word that a title is there is taken.
func TestTofaIsNotSeerrs(t *testing.T) {
	raw := serverFixture(t, "jellyfin")
	var m meta
	if err := json.Unmarshal(raw["apps.json"], &m); err != nil {
		t.Fatal(err)
	}
	m.Apps = slices.DeleteFunc(m.Apps, func(a App) bool { return a.Kind == "jellyfin" })
	m.Apps = append(m.Apps, App{Name: "tofa-01", Kind: "tofa", URL: "http://10.0.1.9:33333"})
	raw["apps.json"], _ = json.Marshal(m)
	for name, b := range serverFixture(t, "tofa") {
		if strings.HasPrefix(name, "tofa-01/") {
			raw[name] = b
		}
	}
	delete(raw, "seerr-01/"+seerrServerFile) // it doesn't say which server it uses
	delete(raw, "seerr-01/settings/plex.json")
	st, _ := Build(parse(t, raw), nil, Inventory{}, Options{Stuck: stuck})
	if got := stages(st); got[1] != "available@seerr-01" || got[2] != "adding@seerr-01" || got[3] != "available@seerr-01" {
		t.Errorf("stages %v", got)
	}
}
