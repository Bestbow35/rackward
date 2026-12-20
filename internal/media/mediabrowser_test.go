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

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/store"
)

func serverFixture(t *testing.T, kind string) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw("../../testdata/media/synthetic-" + kind)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func stages(st *store.MediaState) map[int]string {
	out := map[int]string{}
	for _, r := range st.Requests {
		out[r.ID] = r.Stage + "@" + r.StageApp
	}
	return out
}

// Emby and Jellyfin are the last step of the route as Plex is (decision 0089).
func TestEmbyAndJellyfin(t *testing.T) {
	for _, kind := range []string{"emby", "jellyfin"} {
		t.Run(kind, func(t *testing.T) {
			name := kind + "-01"
			s := parse(t, serverFixture(t, kind))
			a := s.app(name)
			if a == nil || !a.Up || a.Version == "" {
				t.Fatalf("app %+v", a)
			}
			if !slices.Contains(a.Stats, Stat{Label: "playing", Value: "1"}) || !slices.Contains(a.Stats, Stat{Label: "libraries", Value: "3"}) {
				t.Errorf("stats %+v", a.Stats)
			}
			st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
			got := stages(st)
			if got[1] != "available@"+name || got[2] != "adding@"+name || got[3] != "available@"+name {
				t.Errorf("stages %v", got)
			}
			edge := false
			for _, e := range st.Edges {
				edge = edge || e.From == "seerr-01" && e.To == name && e.Role == "library"
			}
			if !edge {
				t.Errorf("Seerr isn't joined to it: %+v", st.Edges)
			}
			for _, c := range Compare(s.Libraries, nil) {
				switch c.Type {
				case "movie": // one by its ID, one only by its file, one not there
					if c.ArrHas != 3 || c.Matched != 2 || len(c.MissingInPlex) != 1 || c.MissingInPlex[0].Title != "The Long Tide" {
						t.Errorf("movies %+v", c)
					}
				case "show": // the fourth episode is one it only knows of, the third isn't there
					if c.Matched != 1 || len(c.Episodes) != 1 || c.Episodes[0].Plex != 2 || c.Episodes[0].Arr != 3 {
						t.Errorf("shows %+v", c)
					}
				}
			}
			if n := len(Compare(s.Libraries, nil)); n != 2 {
				t.Errorf("%d comparisons", n)
			}
		})
	}
}

// With no media server set up, Seerr's word is taken. Requests used to wait for a Plex that wasn't there and count as
// stuck after an hour; that they leave that place isn't announced.
func TestNoMediaServer(t *testing.T) {
	raw := serverFixture(t, "jellyfin")
	var m meta
	if err := json.Unmarshal(raw["apps.json"], &m); err != nil {
		t.Fatal(err)
	}
	m.Apps = slices.DeleteFunc(m.Apps, func(a App) bool { return a.Kind == "jellyfin" })
	raw["apps.json"], _ = json.Marshal(m)
	s := parse(t, raw)
	st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	if got := stages(st); got[1] != "available@seerr-01" || got[2] != "adding@seerr-01" || got[3] != "available@seerr-01" {
		t.Errorf("stages %v", got)
	}

	for i := range st.Requests {
		st.Requests[i].Stage, st.Requests[i].Stuck, st.Requests[i].AvailableAt = StageAdding, true, time.Time{}
		if st.Requests[i].ID == 1 {
			st.Requests[i].StageApp = "" // as before
		}
	}
	_, evs := Build(s, st, Inventory{}, Options{Stuck: stuck})
	var said []string
	for _, e := range evs {
		if e.Kind == "media_request_available" {
			said = append(said, e.Subject)
		}
	}
	if !slices.Equal(said, []string{"request:seerr-01/3"}) {
		t.Errorf("announced %v", said)
	}
}

func TestMediaBrowserRequests(t *testing.T) {
	for kind, want := range map[string]struct{ path, header, value string }{
		"emby":     {"/emby/System/Info", "X-Emby-Token", "k"},
		"jellyfin": {"/System/Info", "Authorization", jellyfinAuth("k")},
	} {
		for _, suffix := range []string{"", "/emby"} {
			if kind == "jellyfin" && suffix != "" {
				continue
			}
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if r.Method != http.MethodGet || r.Header.Get(want.header) != want.value {
					t.Errorf("%s %s: %s = %q", r.Method, r.URL, want.header, r.Header.Get(want.header))
				}
				_, _ = w.Write([]byte(`{"Id":"1","Version":"4.10"}`))
			}))
			src := &Source{App: App{Name: "x", Kind: kind, URL: srv.URL + suffix}, Key: "k"}
			f, err := NewFetcher([]*Source{src}, 2*time.Second, 1, nil)
			if err != nil {
				t.Fatal(err)
			}
			f.phase1(context.Background(), src, &raw{r: collector.Raw{}})
			srv.Close()
			if len(paths) == 0 || paths[0] != want.path {
				t.Errorf("%s%s asked %v", kind, suffix, paths)
			}
		}
	}
}

// The server's answer holds who is connected and what they watch, and Seerr's holds the server's key: none is kept.
func TestMediaBrowserPrune(t *testing.T) {
	for _, x := range []struct{ kind, file, body string }{
		{"jellyfin", "sessions.json", `[{"UserName":"SECRET","NowPlayingItem":{"Type":"Movie","Name":"SECRET"}}]`},
		{"emby", "info.json", `{"Id":"1","Version":"4","WanAddress":"SECRET","ServerName":"SECRET"}`},
		{"seerr", seerrServerFile, `{"ip":"10.0.0.1","port":8096,"serverId":"1","apiKey":"SECRET"}`},
	} {
		b, err := prune(x.kind, x.file, []byte(x.body))
		if err != nil || strings.Contains(string(b), "SECRET") {
			t.Errorf("%s %s: %s, %v", x.kind, x.file, b, err)
		}
	}
}

// Emby sends the year only when asked; a lab server showed every title without one.
func TestMediaBrowserFields(t *testing.T) {
	for _, typ := range []string{"Movie", "Series"} {
		if f := mbFields("emby", typ); !strings.Contains(f, "ProductionYear") {
			t.Errorf("emby %s asks for %s", typ, f)
		}
	}
}

func TestIdentifyMediaBrowser(t *testing.T) {
	for want, product := range map[string]string{"jellyfin": `,"ProductName":"Jellyfin Server"`, "emby": ""} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/System/Info/Public" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"Id":"1","ServerName":"box","Version":"1.2.3"` + product + `}`))
		}))
		kind, version := identify(context.Background(), srv.Client(), srv.URL)
		srv.Close()
		if kind != want || version != "1.2.3" {
			t.Errorf("want %s, got %s %s", want, kind, version)
		}
	}
}

// The library scan (decision 0090): the task's word first, then a library scanned on its own.
func TestMediaServerScan(t *testing.T) {
	tasks := func(body string) mbTasks {
		b, err := prune("jellyfin", mbTasksFile, []byte(body))
		if err != nil || strings.Contains(string(b), "SECRET") {
			t.Fatalf("%s, %v", b, err)
		}
		var v mbTasks
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	const other = `{"Key":"SECRET","State":"Running","CurrentProgressPercentage":5},`
	run := mbScan(tasks(`[`+other+`{"Key":"RefreshLibrary","State":"Running","CurrentProgressPercentage":34.7,
		"LastExecutionResult":{"EndTimeUtc":"2026-12-18T02:00:00.1234567Z","Status":"Completed","LongErrorMessage":"SECRET"}}]`), nil)
	if run == nil || !run.Running || *run.Percent != 34 || run.EndedAt == nil || run.Result != "ok" {
		t.Errorf("running: %+v", run)
	}
	idle := tasks(`[` + other + `{"Key":"RefreshLibrary","State":"Idle","LastExecutionResult":{"EndTimeUtc":"2026-12-18T02:00:00Z","Status":"Aborted"}}]`)
	if x := mbScan(idle, nil); x == nil || x.Running || x.Percent != nil || x.Result != "failed" {
		t.Errorf("idle: %+v", x)
	}
	one := mbFolders{{RefreshStatus: "Active", RefreshProgress: 80}, {RefreshStatus: "Active", RefreshProgress: 20}, {RefreshStatus: "Idle"}}
	if x := mbScan(idle, one); !x.Running || *x.Percent != 20 {
		t.Errorf("one library: %+v", x)
	}
	if x := mbScan(nil, nil); x != nil {
		t.Errorf("says nothing: %+v", x)
	}

	var plex AppState
	plexScan(&plex, false, 0)
	if plex.Scan != nil {
		t.Errorf("Plex says nothing: %+v", plex.Scan)
	}
	plexScan(&plex, false, 1766100000)
	plexScan(&plex, true, 1766000000)
	if !plex.Scan.Running || plex.Scan.Percent != nil || plex.Scan.EndedAt.Unix() != 1766100000 {
		t.Errorf("Plex: %+v", plex.Scan)
	}
}
