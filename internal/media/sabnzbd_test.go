package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/store"
)

// SABnzbd's downloads are followed as torrents are (decision 0092).
func TestSABnzbd(t *testing.T) {
	s := parse(t, serverFixture(t, "sabnzbd"))
	a := s.app("sabnzbd-01")
	if a == nil || !a.Up || a.Version != "5.2.0" {
		t.Fatalf("app %+v", a)
	}
	for _, want := range []Stat{{Label: "down", Value: "20.0 MiB/s"}, {Label: "queue", Value: "2"}, {Label: "downloading", Value: "1"},
		{Label: "unpacking", Value: "1"}, {Label: "failed today", Value: "1"}} {
		if !slices.Contains(a.Stats, want) {
			t.Errorf("no %+v in %+v", want, a.Stats)
		}
	}
	if len(a.Issues) != 1 || a.Issues[0].Level != "warning" || !strings.Contains(a.Issues[0].Message, "Login failed") {
		t.Errorf("issues %+v", a.Issues)
	}
	if !slices.Equal(a.Folders.SavePaths, []string{"/data/usenet/complete"}) {
		t.Errorf("folders %+v", a.Folders)
	}

	st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	by := map[int]store.MediaRequest{}
	for _, r := range st.Requests {
		by[r.ID] = r
	}
	for id, want := range map[int]struct {
		at, detail string
		held       bool
	}{
		1: {"downloading@sabnzbd-01", "20.0 MiB/s", false},
		2: {"downloading@sabnzbd-01", "waiting its turn in SABnzbd", false},
		3: {"downloading@sabnzbd-01", "unpacking it", false},
		4: {"importing@radarr-01", "waiting to be imported", false},
		5: {"downloading@sabnzbd-01", "SABnzbd couldn't finish it: Aborted, cannot be completed", true},
		6: {"downloading@sabnzbd-01", "", false},
		7: {"downloading@qbittorrent-01", "", false},
	} {
		r := by[id]
		if r.Stage+"@"+r.StageApp != want.at || r.Detail != want.detail || r.Held != want.held || r.Stuck {
			t.Errorf("%d: %s@%s %q held %v stuck %v, want %+v", id, r.Stage, r.StageApp, r.Detail, r.Held, r.Stuck, want)
		}
	}
	if by[1].Progress != 0.75 || by[4].DownloadPath != "/data/usenet/complete/movies/Night.Orchard.2020.1080p" {
		t.Errorf("progress %v, path %q", by[1].Progress, by[4].DownloadPath)
	}
	joined := false
	for _, e := range st.Edges {
		joined = joined || e.From == "radarr-01" && e.To == "sabnzbd-01" && e.Role == "download"
	}
	if !joined {
		t.Errorf("Radarr isn't joined to it: %+v", st.Edges)
	}
	// Its IDs mean nothing to qBittorrent.
	for _, e := range phase2Needs(s)["qbittorrent-01"] {
		if strings.Contains(e.path, "nzo") {
			t.Errorf("asks qBittorrent for %s", e.path)
		}
	}
	if len(phase2Needs(s)["sabnzbd-01"]) != 0 {
		t.Error("asks SABnzbd for torrents")
	}
}

func TestSABnzbdPaused(t *testing.T) {
	raw := serverFixture(t, "sabnzbd")
	raw["sabnzbd-01/queue.json"] = []byte(strings.Replace(string(raw["sabnzbd-01/queue.json"]), `"paused": false`, `"paused": true`, 1))
	st, _ := Build(parse(t, raw), nil, Inventory{}, Options{Stuck: stuck})
	for _, r := range st.Requests {
		if r.ID == 1 && (!r.Held || r.Detail != "paused in SABnzbd") {
			t.Errorf("%+v", r)
		}
	}
}

// Every SABnzbd call is a GET, also those that delete: only its reads leave.
func TestSABnzbdReadsOnly(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "k&1" {
			t.Errorf("key %q", r.URL.Query().Get("apikey"))
		}
		asked = append(asked, r.URL.Query().Get("mode"))
		_, _ = w.Write([]byte(`{"queue":{"version":"5.2.0"},"history":{},"status":{}}`))
	}))
	defer srv.Close()
	src := &Source{App: App{Name: "x", Kind: "sabnzbd", URL: srv.URL + "/sabnzbd"}, Key: "k&1"}
	f, err := NewFetcher([]*Source{src}, 2*time.Second, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &raw{r: collector.Raw{}}
	f.phase1(context.Background(), src, w)
	if !slices.Equal(asked, []string{"queue", "history", "fullstatus"}) || w.r["x/error.txt"] != nil || w.r["x/warnings.txt"] != nil {
		t.Errorf("asked %v: %s %s", asked, w.r["x/error.txt"], w.r["x/warnings.txt"])
	}
	n := len(asked)
	for _, q := range []string{"mode=pause", "mode=shutdown", "mode=queue&name=delete&value=all", "mode=history&name=delete&value=all",
		"mode=queue&mode=pause", "mode=queue;mode=pause", "mode=config", "", "mode=get_config"} {
		for _, c := range []*http.Client{src.client, src.slow} {
			if resp, err := c.Get(srv.URL + "/api?" + q); err == nil {
				_ = resp.Body.Close()
				t.Errorf("%q was sent", q)
			}
		}
	}
	if len(asked) != n {
		t.Errorf("reached the server: %v", asked[n:])
	}
}

func TestSABnzbdRefusal(t *testing.T) {
	for _, x := range []struct {
		code int
		body string
		want string
		once bool
	}{
		{403, "API Key Incorrect", "refused the key", true},
		{403, "", "refused the key", true},
		{200, `{"status":false,"error":"API Key Incorrect"}`, "refused the key", true},
		{403, "Access denied - Hostname verification failed", "host_whitelist", false},
		{403, "External internet access denied", "refuses Rackward's network", false},
	} {
		n := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n++
			w.WriteHeader(x.code)
			_, _ = w.Write([]byte(x.body))
		}))
		src := &Source{App: App{Name: "x", Kind: "sabnzbd", URL: srv.URL}, Key: "SECRET"}
		f, err := NewFetcher([]*Source{src}, 2*time.Second, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			w := &raw{r: collector.Raw{}}
			f.phase1(context.Background(), src, w)
			if got := string(w.r["x/error.txt"]); !strings.Contains(got, x.want) || strings.Contains(got, "SECRET") {
				t.Errorf("%d %q: %q", x.code, x.body, got)
			}
		}
		srv.Close()
		if (n == 1) != x.once {
			t.Errorf("%d %q: asked %d times", x.code, x.body, n)
		}
	}
}

// Its answers hold release names, archive passwords and its log: none is kept.
func TestSABnzbdPrune(t *testing.T) {
	for file, body := range map[string]string{
		sabQueueFile:   `{"queue":{"version":"5","slots":[{"nzo_id":"a","filename":"SECRET","password":"SECRET","labels":["SECRET"]}]}}`,
		sabHistoryFile: `{"history":{"slots":[{"nzo_id":"a","name":"SECRET","password":"SECRET","url":"SECRET","script_line":"SECRET"}]}}`,
		sabStatusFile:  `{"status":{"warnings":[{"text":"SECRET"}],"configfn":"SECRET","servers":[{"servername":"SECRET","serveractive":true}]}}`,
	} {
		b, err := prune("sabnzbd", file, []byte(body))
		if err != nil || strings.Contains(string(b), "SECRET") {
			t.Errorf("%s: %s, %v", file, b, err)
		}
	}
}

func TestIdentifySABnzbd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api" && r.URL.Query().Get("mode") == "auth":
			_, _ = w.Write([]byte(`{"auth": "apikey"}`))
		case r.URL.Path == "/api" && r.URL.Query().Get("mode") == "version":
			_, _ = w.Write([]byte(`{"version": "5.2.0"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if kind, version := identify(context.Background(), srv.Client(), srv.URL); kind != "sabnzbd" || version != "5.2.0" {
		t.Errorf("got %s %s", kind, version)
	}
}

// A fresh install saves on its own machine: not a hint about the NAS.
func TestSABnzbdOwnFolder(t *testing.T) {
	for dir, want := range map[string]int{"/root/Downloads/complete": 0, "/home/sab/Downloads/complete": 0, "/mnt/media/Downloads/complete": 1, "/data/usenet": 1} {
		raw := serverFixture(t, "sabnzbd")
		raw["sabnzbd-01/status.json"] = []byte(`{"status":{"completedir":"` + dir + `"}}`)
		if got := parse(t, raw).app("sabnzbd-01").Folders.SavePaths; len(got) != want {
			t.Errorf("%s: %v", dir, got)
		}
	}
}
