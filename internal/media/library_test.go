package media

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/store"
)

func libraryFixture(t *testing.T) *Snapshot {
	t.Helper()
	raw, err := collector.ReadRaw("../../testdata/media/synthetic-library")
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, raw)
}

func lib(t *testing.T, s *Snapshot, app string) store.MediaLibrary {
	t.Helper()
	for _, l := range s.Libraries {
		if l.App == app {
			return l
		}
	}
	t.Fatalf("no library for %s in %+v", app, s.Libraries)
	return store.MediaLibrary{}
}

func TestParseLibraries(t *testing.T) {
	s := libraryFixture(t)
	if len(s.Libraries) != 3 {
		t.Fatalf("libraries %+v", s.Libraries)
	}
	for _, l := range s.Libraries {
		if l.Error != "" || !l.ReadAt.Equal(s.At) {
			t.Errorf("%s: error %q, read %v", l.App, l.Error, l.ReadAt)
		}
	}
	m := Sum(lib(t, s, "radarr-01"), "movie", "")
	if m.Titles != 7 || m.WithFile != 4 || m.Missing != 2 || m.Size != 13<<30 {
		t.Errorf("radarr %+v", m)
	}
	tv := Sum(lib(t, s, "sonarr-01"), "show", "")
	if tv.Titles != 4 || tv.Episodes != 7 || tv.Wanted != 8 || tv.Missing != 1 || tv.Size != 7<<30 {
		t.Errorf("sonarr %+v", tv)
	}
	p := lib(t, s, "plex-01")
	if len(p.Sections) != 3 { // music isn't read
		t.Errorf("sections %+v", p.Sections)
	}
	// Both pages of the first library; the two versions of movie 1 add up.
	if got := Sum(p, "movie", "1"); got.Titles != 5 || got.Size != (1+1+2+4+8+1)<<30 {
		t.Errorf("plex movies %+v", got)
	}
	// Show 1's two episodes are one file: counted as two, sized once.
	got := Sum(p, "show", "2")
	if got.Titles != 3 || got.Episodes != 5 || got.Size != 4<<30 {
		t.Errorf("plex shows %+v", got)
	}
	// "guid" beside "Guid" doesn't disturb the IDs.
	if ids := p.Items[0].IDs; !slices.Equal(ids, []string{"tmdb:900000001", "imdb:tt900000001"}) {
		t.Errorf("ids %v", ids)
	}
}

func titles(es []Entry) string {
	var out []string
	for _, e := range es {
		out = append(out, e.Title)
	}
	return strings.Join(out, ",")
}

func TestCompare(t *testing.T) {
	s := libraryFixture(t)
	got := Compare(s.Libraries, []string{"plex-01/3"})
	if len(got) != 2 {
		t.Fatalf("comparisons %+v", got)
	}
	m := got[0]
	if m.Type != "movie" || m.ArrHas != 4 || m.Matched != 2 || m.PlexHas != 5 || !slices.Equal(m.Sections, []string{"Movies"}) {
		t.Errorf("movies %+v", m)
	}
	for name, c := range map[string][2]string{
		"missing in Plex": {titles(m.MissingInPlex), "Movie 3,Movie 7"},
		"no file in arr":  {titles(m.NoFileInArr), "Movie 4"},
		"only in Plex":    {titles(m.OnlyInPlex), "Movie 8"},
		"duplicates":      {titles(m.Duplicates), "Movie 1"},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %q, want %q", name, c[0], c[1])
		}
	}
	if m.MissingInPlex[1].Where != "/mnt/downloads/movies" {
		t.Errorf("root folder: %+v", m.MissingInPlex[1])
	}
	tv := got[1]
	if tv.ArrHas != 4 || tv.Matched != 3 || titles(tv.MissingInPlex) != "Show 3" || titles(tv.Episodes) != "Show 2" ||
		len(tv.OnlyInPlex) != 0 {
		t.Errorf("shows %+v", tv)
	}
	if e := tv.Episodes[0]; e.Arr != 3 || e.Plex != 2 {
		t.Errorf("episodes %+v", e)
	}
	// Included again, the home videos are only in Plex.
	if all := Compare(s.Libraries, nil); titles(all[0].OnlyInPlex) != "Holiday,Movie 8" {
		t.Errorf("all libraries: %q", titles(all[0].OnlyInPlex))
	}
	// Nothing to compare with a side unread, or every library left out.
	if c := Compare(s.Libraries, []string{"plex-01/1", "plex-01/2", "plex-01/3"}); len(c) != 0 {
		t.Errorf("all skipped: %+v", c)
	}
}

func TestCountTorrents(t *testing.T) {
	s := libraryFixture(t)
	a := s.app("qbit-01")
	if got := a.Folders.SavePaths; !slices.Equal(got, []string{"/mnt/downloads/movies", "/mnt/downloads/tv"}) {
		t.Errorf("save paths %v", got)
	}
	want := store.MediaTorrents{Total: 12, Downloading: 2, Stalled: 1, Metadata: 1, Seeding: 2, Queued: 1, Stopped: 2,
		Checking: 1, Errored: 1, Other: 1, Completed: 4, Size: 120 << 30}
	got := *a.Torrents
	want.Done, want.CompletedSize = got.Done, 40<<30
	if got.Done <= got.CompletedSize || !jsonEqual(got, want) {
		t.Errorf("torrents %+v\nwant %+v", got, want)
	}
	var stats []string
	for _, x := range a.Stats {
		if x.Label != "down" && x.Label != "up" {
			stats = append(stats, x.Label+"="+x.Value+map[bool]string{true: "!"}[x.Bad])
		}
	}
	if strings.Join(stats, " ") != "downloading=2 stalled=1! completed=4 getting details=1 errored=1!" {
		t.Errorf("stats %v", stats)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Free space isn't shown as a figure; a nearly full disk is an issue.
func TestLowDisk(t *testing.T) {
	raw, err := collector.ReadRaw("../../testdata/media/synthetic-library")
	if err != nil {
		t.Fatal(err)
	}
	check := func(s *Snapshot, want int) {
		t.Helper()
		a := s.app("radarr-01")
		for _, x := range a.Stats {
			if strings.HasPrefix(x.Label, "free") {
				t.Errorf("figure %+v", x)
			}
		}
		if len(a.Issues) != want {
			t.Errorf("issues %+v, want %d", a.Issues, want)
		}
	}
	check(parse(t, raw), 0)
	raw["radarr-01/diskspace.json"] = []byte(`[{"path":"/mnt/movies","freeSpace":1,"totalSpace":100}]`)
	s := parse(t, raw)
	check(s, 1) // only the root folder on that disk
}

// The fetcher pages through Plex, reads libraries only when asked, sends
// nothing but GETs, and records a library it couldn't read completely.
func TestFetchLibraries(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	var fail bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/identity":
			_, _ = w.Write([]byte(`{"MediaContainer":{"version":"1"}}`))
		case "/library/sections":
			_, _ = w.Write([]byte(`{"MediaContainer":{"Directory":[{"key":"7","type":"movie","title":"M","Location":[{"path":"/m"}]}]}}`))
		case "/status/sessions":
			_, _ = w.Write([]byte(`{"MediaContainer":{"size":0}}`))
		case "/library/sections/7/all":
			start, _ := strconv.Atoi(r.URL.Query().Get("X-Plex-Container-Start"))
			if fail && start > 0 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			var items []string
			for i := start; i < min(start+plexPage, plexPage+3); i++ {
				items = append(items, `{"ratingKey":"`+strconv.Itoa(i)+`","title":"t","guid":"plex://x","summary":"private"}`)
			}
			_, _ = w.Write([]byte(`{"MediaContainer":{"totalSize":` + strconv.Itoa(plexPage+3) + `,"Metadata":[` +
				strings.Join(items, ",") + `]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	read := func(library bool) (collector.Raw, *Snapshot) {
		f, err := NewFetcher([]*Source{{App: App{Name: "p", Kind: "plex", URL: srv.URL}, Key: "k"}}, time.Second, 5, nil)
		if err != nil {
			t.Fatal(err)
		}
		if library {
			f.Library = map[string]bool{"p": true}
		}
		raw, err := f.Fetch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return raw, parse(t, raw)
	}
	if _, s := read(false); len(s.Libraries) != 0 || slices.Contains(asked, "/library/sections/7/all") {
		t.Fatalf("read a library unasked: %v", asked)
	}
	raw, s := read(true)
	if l := lib(t, s, "p"); l.Error != "" || len(l.Items) != plexPage+3 {
		t.Fatalf("library: %q, %d items", l.Error, len(l.Items))
	}
	if b := raw["p/library/section-7-1-000.json"]; strings.Contains(string(b), "private") {
		t.Error("unread fields were kept")
	}
	fail = true
	_, s = read(true)
	if l := lib(t, s, "p"); l.Error == "" || len(l.Items) != 0 || !l.ReadAt.IsZero() {
		t.Fatalf("a half-read library: %q, %d items", l.Error, len(l.Items))
	}
	if !s.app("p").Up {
		t.Error("a failed library read took the app down")
	}
}

// Libraries are read when due: at once, after a Trigger, not when switched
// off, and soon again after a failure.
func TestLibrarySchedule(t *testing.T) {
	st := &settingsStore{set: store.MediaSettings{LibraryMinutes: 60}}
	l := &Loop{Store: st}
	l.init()
	ctx, now := context.Background(), time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	srcs := []*Source{{App: App{Name: "r", Kind: "radarr"}}, {App: App{Name: "q", Kind: "qbittorrent"}}}
	due := func(at time.Time) bool {
		d := l.dueLibraries(ctx, srcs, at)
		if d["q"] {
			t.Fatal("qBittorrent has no library")
		}
		return d["r"]
	}
	ok := &Snapshot{Libraries: []store.MediaLibrary{{App: "r"}}}
	if !due(now) {
		t.Fatal("not due at start")
	}
	l.readLibraries(ctx, &Snapshot{}, now) // the app was down: still due
	if !due(now.Add(time.Minute)) {
		t.Fatal("not due after a round that didn't try it")
	}
	l.readLibraries(ctx, ok, now)
	if due(now.Add(59*time.Minute)) || !due(now.Add(time.Hour)) {
		t.Fatal("interval not kept")
	}
	l.Trigger()
	if !due(now.Add(time.Minute)) || due(now.Add(time.Minute)) {
		t.Fatal("a trigger reads once")
	}
	l.readLibraries(ctx, &Snapshot{Libraries: []store.MediaLibrary{{App: "r", Error: "no"}}}, now)
	if due(now.Add(time.Minute)) || !due(now.Add(libraryRetry)) {
		t.Fatal("a failure isn't retried soon")
	}
	st.set.LibraryOff = true
	l.Trigger()
	if due(now.Add(2 * time.Hour)) {
		t.Fatal("read while switched off")
	}
}

type settingsStore struct {
	Store
	set store.MediaSettings
}

func (s *settingsStore) MediaSettings(context.Context) (store.MediaSettings, error) {
	return s.set, nil
}
