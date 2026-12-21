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

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

const absDir = "audiobookshelf-01/"

// Chaptarr's downloads and library, and Audiobookshelf's figures (decision 0100).
func TestBooks(t *testing.T) {
	s := parse(t, serverFixture(t, "books"))
	st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	got := map[string]store.MediaRequest{}
	for _, r := range st.Requests {
		if r.Type != "book" || r.App != "chaptarr-01" || r.Manager != "chaptarr-01" {
			t.Errorf("%+v", r)
		}
		got[r.Title] = r
	}
	if len(got) != 3 {
		t.Fatalf("downloads %+v", got)
	}
	if r := got["A. Placeholder · First Book"]; r.Stage != StageDownloading || r.StageApp != "sabnzbd-01" || r.Year != 2019 || r.ManagerPath != "/book/11" {
		t.Errorf("first %+v", r)
	}
	if r := got["A. Placeholder · Second Book"]; r.Stage != StageImporting || !r.Held || !strings.Contains(r.Detail, "not close enough") {
		t.Errorf("second %+v", r)
	}
	if _, ok := got["A. Placeholder · 2 books"]; !ok {
		t.Errorf("no download of two books in %+v", got)
	}

	var lib store.MediaLibrary
	for _, l := range s.Libraries {
		if l.App == "chaptarr-01" {
			lib = l
		}
	}
	if x := Sum(lib, "author", ""); x.Titles != 3 || x.WithFile != 2 || x.Missing != 1 || x.Episodes != 7 || x.Size != 1000000000 {
		t.Errorf("library %+v", x)
	}

	a := s.app("audiobookshelf-01")
	want := []Stat{{Label: "books", Value: "7"}, {Label: "podcasts", Value: "2"}, {Label: "hours", Value: "80"}, {Label: "playing", Value: "1"},
		{Label: "missing files", Value: "1", Bad: true}}
	if !a.Up || a.Version != "3.0.0" || !slices.Equal(a.Stats, want) || len(a.Issues) != 1 {
		t.Errorf("audiobookshelf %+v", a)
	}
	if a.Scan == nil || a.Scan.Running || a.Scan.EndedAt == nil || a.Scan.EndedAt.Hour() != 4 {
		t.Errorf("scan %+v", a.Scan)
	}

	areas := []model.StorageArea{{Source: "nas", Name: "tank/media/books", Kind: model.AreaDataset, Used: 1}, {Source: "nas", Name: "tank/audiobooks", Kind: model.AreaDataset, Used: 1}}
	for kind, key := range map[string]string{"chaptarr": "nas|tank/audiobooks", "audiobookshelf": "nas|tank/audiobooks"} {
		apps := slices.DeleteFunc(slices.Clone(st.Apps), func(a store.MediaApp) bool { return a.Kind != kind })
		if f := FindStorage(areas, apps, nil)[StoreBooks]; len(f.Picks) != 1 || f.Picks[0].Key != key {
			t.Errorf("%s: books storage %+v", kind, f)
		}
	}
}

func TestAudiobookshelfStates(t *testing.T) {
	read := func(libraries, tasks string) *AppState {
		raw := serverFixture(t, "books")
		raw[absDir+absLibrariesFile] = []byte(libraries)
		raw[absDir+absTasksFile] = []byte(tasks)
		for name := range raw {
			if strings.HasPrefix(name, absDir+absIssuesDir) || name == absDir+absSessionsFile { // not an administrator: no sessions
				delete(raw, name)
			}
		}
		return parse(t, raw).app("audiobookshelf-01")
	}
	const empty = `{"libraries":[{"id":"x","name":"Books","mediaType":"book","folders":[{"fullPath":"/books"}],"lastScan":1700000000000,"stats":{"totalItems":0}}]}`
	if a := read(empty, `{"tasks":[]}`); len(a.Issues) != 1 || !strings.Contains(a.Issues[0].Message, "found no books") || !slices.Equal(a.Stats, []Stat{{Label: "books", Value: "0"}}) {
		t.Errorf("empty %+v", a)
	}
	if a := read(empty, `{"tasks":[{"action":"library-scan","isFinished":false}]}`); len(a.Issues) != 0 || a.Scan == nil || !a.Scan.Running {
		t.Errorf("scanning %+v", a)
	}
	if a := read(`{"libraries":[]}`, `{"tasks":[]}`); !a.Up || len(a.Issues) != 1 || a.Scan != nil {
		t.Errorf("no library %+v", a)
	}
}

// The key goes as a bearer token, only the known reads leave, and nothing of who listens is kept.
func TestAudiobookshelfReads(t *testing.T) {
	now := time.Now().UnixMilli()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/status" {
			_, _ = w.Write([]byte(`{"app":"audiobookshelf","serverVersion":"2.26.0"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/libraries":
			_, _ = w.Write([]byte(`{"libraries":[{"id":"lib1","name":"Books","mediaType":"book","folders":[{"fullPath":"/books"}],"stats":{"totalItems":3}}]}`))
		case "/api/tasks":
			_, _ = w.Write([]byte(`{"tasks":[]}`))
		case "/api/sessions/open":
			_ = json.NewEncoder(w).Encode(map[string]any{"sessions": []any{map[string]any{"updatedAt": now, "displayTitle": "Secret Title", "user": map[string]any{"username": "listener"}}}})
		case "/api/libraries/lib1/items":
			_, _ = w.Write([]byte(`{"total":0,"results":[{"path":"/books/Secret Title"}]}`))
		default:
			t.Errorf("asked for %s", r.URL)
		}
	}))
	defer srv.Close()
	fetch := func(key string) (map[string][]byte, *AppState) {
		src := &Source{App: App{Name: "abs", Kind: "audiobookshelf", URL: srv.URL}, Key: key}
		f, err := NewFetcher([]*Source{src}, 5*time.Second, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := f.Fetch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"/api/backups/x/apply", "/api/libraries/lib1/matchall", "/api/libraries/lib1", "/api/me"} {
			if resp, err := src.client.Get(srv.URL + p); err == nil {
				_ = resp.Body.Close()
				t.Errorf("%s left", p)
			}
		}
		return raw, parse(t, raw).app("abs")
	}
	raw, a := fetch("good")
	if !a.Up || a.Version != "2.26.0" || len(a.Issues) != 0 || !slices.Equal(a.Stats, []Stat{{Label: "books", Value: "3"}, {Label: "playing", Value: "1"}}) {
		t.Errorf("%+v", a)
	}
	for name, b := range raw {
		if strings.Contains(string(b), "Secret") || strings.Contains(string(b), "listener") || strings.Contains(string(b), "good") {
			t.Errorf("%s keeps what it shouldn't: %s", name, b)
		}
	}
	if _, a := fetch("bad"); a.Up || !strings.Contains(a.Error, "401") {
		t.Errorf("bad key %+v", a)
	}
	if kind, v := identify(context.Background(), http.DefaultClient, srv.URL); kind != "audiobookshelf" || v != "2.26.0" {
		t.Errorf("identified as %q %q", kind, v)
	}
}
