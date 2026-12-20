package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

func hasIssue(a *AppState, level, text string) bool {
	return slices.ContainsFunc(a.Issues, func(i Issue) bool { return i.Level == level && strings.Contains(i.Message, text) })
}

// Bazarr: what misses subtitles, and what keeps it from finding them (decision 0095).
func TestBazarr(t *testing.T) {
	s := parse(t, serverFixture(t, "bazarr"))
	a := s.app("bazarr-01")
	if a == nil || !a.Up || a.Version != "1.5.3" {
		t.Fatalf("app %+v", a)
	}
	want := []Stat{{Label: "movies missing subtitles", Value: "3"}, {Label: "episodes missing subtitles", Value: "17"},
		{Label: "providers", Value: "3"}, {Label: "providers waiting", Value: "2"}}
	if !slices.Equal(a.Stats, want) {
		t.Errorf("stats %+v", a.Stats)
	}
	for _, x := range []struct{ level, text string }{
		{"info", "opensubtitlescom waits: its download limit is reached. It tries again in 3 hours."},
		{"warning", "titlovi waits: it refuses the login"},
		{"warning", "/data/media/tv: This Sonarr root directory"},
		{"info", "Host name checking disabled"},
		{"info", "no live connection to Radarr"},
	} {
		if !hasIssue(a, x.level, x.text) {
			t.Errorf("no %s %q in %+v", x.level, x.text, a.Issues)
		}
	}
	if len(a.Issues) != 5 {
		t.Errorf("issues %+v", a.Issues)
	}
	st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	if st.Apps[0].Health != "ok" { // missing subtitles and a waiting provider are daily life
		t.Errorf("health %s", st.Apps[0].Health)
	}
}

func TestBazarrProblems(t *testing.T) {
	for name, x := range map[string]struct{ file, body, level, text string }{
		"no providers":   {bazProviderFile, `{"data":[]}`, "warning", "No subtitle provider is turned on"},
		"none works":     {bazProviderFile, `{"data":[{"name":"a","status":"TooManyRequests","retry":"-"}]}`, "warning", "None of its subtitle providers works"},
		"an unknown one": {bazProviderFile, `{"data":[{"name":"a","status":"Good"},{"name":"b","status":"OddError","retry":"now"}]}`, "warning", "b waits: OddError"},
		"not connected":  {bazStatusFile, `{"data":{"bazarr_version":"1.6.3","sonarr_version":"","radarr_version":""}}`, "warning", "isn't connected to Sonarr or Radarr"},
		"no Sonarr":      {bazStatusFile, `{"data":{"bazarr_version":"1.5.3","sonarr_version":"unknown"}}`, "warning", "can't reach Sonarr"},
	} {
		raw := serverFixture(t, "bazarr")
		raw["bazarr-01/"+x.file] = []byte(x.body)
		if a := parse(t, raw).app("bazarr-01"); !hasIssue(a, x.level, x.text) {
			t.Errorf("%s: %+v", name, a.Issues)
		}
	}
	// Connected to neither, it knows nothing: no counts rather than 0.
	none := serverFixture(t, "bazarr")
	none["bazarr-01/"+bazStatusFile] = []byte(`{"data":{"bazarr_version":"1.6.3","sonarr_version":"","radarr_version":""}}`)
	if a := parse(t, none).app("bazarr-01"); len(a.Stats) != 2 || a.Stats[0].Label != "providers" {
		t.Errorf("stats %+v", a.Stats)
	}
	// Radarr isn't used in Bazarr: its "DOWN" means nothing.
	raw := serverFixture(t, "bazarr")
	raw["bazarr-01/"+bazStatusFile] = []byte(`{"data":{"bazarr_version":"v1.5.3","sonarr_version":"4.0","radarr_version":""}}`)
	if a := parse(t, raw).app("bazarr-01"); hasIssue(a, "info", "Radarr") || a.Version != "1.5.3" {
		t.Errorf("%+v", a)
	}
}

// Its status waits for Sonarr and Radarr: without it Bazarr is still up, at the version it last reported.
func TestBazarrFetch(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef" // made up
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("X-Api-Key") != key || strings.Contains(r.URL.RawQuery, key) {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/badges":
			_, _ = w.Write([]byte(`{"episodes":9,"sonarr_signalr":"LIVE","radarr_signalr":"LIVE"}`))
		case "/api/episodes/wanted", "/api/movies/wanted":
			_, _ = w.Write([]byte(`{"total":2,"data":[{"title":"SECRET"}]}`))
		case "/api/providers":
			_, _ = w.Write([]byte(`{"data":[{"name":"a","status":"Good","retry":"-"}]}`))
		case "/api/system/health":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			http.Error(w, "waiting for Sonarr", http.StatusGatewayTimeout)
		}
	}))
	defer srv.Close()
	read := func(k string) *Snapshot {
		f, err := NewFetcher([]*Source{{App: App{Name: "bazarr", Kind: "bazarr", URL: srv.URL}, Key: k}}, 5*time.Second, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := f.Fetch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for name, b := range raw {
			if strings.Contains(string(b), "SECRET") {
				t.Errorf("%s keeps titles", name)
			}
		}
		return parse(t, raw)
	}
	s := read(key)
	if a := s.app("bazarr"); !a.Up || len(a.Issues) != 0 {
		t.Fatalf("app %+v", a)
	}
	prev := &store.MediaState{Apps: []store.MediaApp{{Name: "bazarr", Kind: "bazarr", Status: "up", Version: "1.5.3"}}}
	if st, _ := Build(s, prev, Inventory{}, Options{Stuck: stuck}); st.Apps[0].Version != "1.5.3" {
		t.Errorf("version %q", st.Apps[0].Version)
	}
	if a := read("wrong").app("bazarr"); a.Up || !strings.Contains(a.Error, "401") {
		t.Errorf("with a wrong key: %+v", a)
	}
}

func TestIdentifyBazarr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("<html><head><title>Bazarr</title></head></html>"))
	}))
	defer srv.Close()
	if kind, _ := identify(context.Background(), srv.Client(), srv.URL); kind != "bazarr" {
		t.Errorf("got %q", kind)
	}
}
