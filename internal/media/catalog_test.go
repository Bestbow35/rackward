package media

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newCatalog(t *testing.T, cfgApps ...config.MediaApp) (*Catalog, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "p.db"), quietLog())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	box, err := secret.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	return &Catalog{Config: cfgApps, Store: st, Box: box, Timeout: 5 * time.Second, Log: quietLog()}, st, dir
}

func ptr[T any](v T) *T { return &v }

func TestCatalogStoresKeysEncrypted(t *testing.T) {
	ctx := context.Background()
	c, st, _ := newCatalog(t, config.MediaApp{Name: "plex", Kind: "plex", URL: "https://10.0.1.126:32400", APIKey: "tok"})
	changed := 0
	c.Changed = func() { changed++ }
	const key = "0123456789abcdef0123456789abcdef"
	if err := c.Add(ctx, AppInput{Name: "sonarr", Kind: "sonarr", URL: "http://10.0.3.14:8989/", APIKey: ptr(key)}); err != nil {
		t.Fatal(err)
	}
	// What the database holds is not the key.
	var stored string
	if err := st.DB().QueryRowContext(ctx, `SELECT api_key FROM media_source WHERE name = 'sonarr'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, key) || !strings.HasPrefix(stored, "v1:") {
		t.Fatalf("stored key = %q", stored)
	}
	list, err := c.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %v %v", list, err)
	}
	if list[0].From != FromConfig || list[1].From != FromUI || !list[1].KeySet || list[1].URL != "http://10.0.3.14:8989" {
		t.Fatalf("list = %+v", list)
	}
	srcs, err := c.Sources(ctx)
	if err != nil || len(srcs) != 2 || srcs[1].Key != key || srcs[1].client == nil {
		t.Fatalf("sources %v %v", srcs, err)
	}
	// Same settings → same client; an edit makes a new one.
	again, _ := c.Sources(ctx)
	if again[1] != srcs[1] {
		t.Fatal("client not reused")
	}
	// Edit without a key keeps it, but not for another server (decision
	// 0131); with one replaces it.
	if err := c.Update(ctx, "sonarr", AppInput{URL: "http://10.0.3.149:8989"}); err == nil {
		t.Fatal("stored key kept for a new address")
	}
	for _, name := range []string{"sonarr", "plex"} { // plex: the config's key
		if r := c.Test(ctx, AppInput{Name: name, Kind: name, URL: "http://10.0.3.149:8989"}); r.OK || !strings.Contains(r.Error, "enter it again") {
			t.Fatalf("%s: stored key tested against a new address: %+v", name, r)
		}
	}
	if err := c.Update(ctx, "sonarr", AppInput{URL: "http://10.0.3.14:8989/sonarr"}); err != nil {
		t.Fatal(err)
	}
	srcs, _ = c.Sources(ctx)
	if srcs[1].Key != key || srcs[1].URL != "http://10.0.3.14:8989/sonarr" {
		t.Fatalf("after edit: %+v", srcs[1])
	}
	if err := c.Update(ctx, "sonarr", AppInput{URL: "http://10.0.3.149:8989", APIKey: ptr("newkey")}); err != nil {
		t.Fatal(err)
	}
	if srcs, _ = c.Sources(ctx); srcs[1].Key != "newkey" {
		t.Fatal("key not replaced")
	}
	// Disabled apps aren't read.
	if err := c.Update(ctx, "sonarr", AppInput{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if srcs, _ = c.Sources(ctx); len(srcs) != 1 {
		t.Fatalf("disabled app still read: %d", len(srcs))
	}
	// Config apps can't be changed here; duplicates and bad input are refused.
	if err := c.Update(ctx, "plex", AppInput{URL: "http://x"}); !errors.Is(err, ErrFromConfig) {
		t.Fatalf("edit config app: %v", err)
	}
	if err := c.Add(ctx, AppInput{Name: "PLEX", Kind: "plex", URL: "http://x", APIKey: ptr("k")}); !errors.Is(err, ErrFromConfig) {
		t.Fatalf("shadow config app: %v", err)
	}
	if err := c.Add(ctx, AppInput{Name: "sonarr", Kind: "sonarr", URL: "http://x", APIKey: ptr("k")}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate: %v", err)
	}
	var inv *ErrInvalid
	if err := c.Add(ctx, AppInput{Name: "radarr", Kind: "radarr", URL: "ftp://x"}); !errors.As(err, &inv) || len(inv.Problems) != 2 {
		t.Fatalf("invalid: %v", err)
	}
	if err := c.Remove(ctx, "sonarr"); err != nil {
		t.Fatal(err)
	}
	if changed != 5 {
		t.Errorf("Changed called %d times, want 5", changed)
	}
}

// A new secret key can't read the stored keys: the app is reported and skipped, not read without its key.
func TestCatalogUnreadableKey(t *testing.T) {
	ctx := context.Background()
	c, _, _ := newCatalog(t)
	if err := c.Add(ctx, AppInput{Name: "radarr", Kind: "radarr", URL: "http://10.0.3.18:7878", APIKey: ptr("abc")}); err != nil {
		t.Fatal(err)
	}
	other, _ := secret.Load(filepath.Join(t.TempDir(), "k"), "")
	c.Box = other
	list, _ := c.List(ctx)
	if list[0].KeyError == "" {
		t.Fatal("unreadable key not reported")
	}
	if srcs, _ := c.Sources(ctx); len(srcs) != 0 {
		t.Fatal("app read without its key")
	}
}

func TestCatalogTest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v3/system/status":
			_, _ = io.WriteString(w, `{"appName":"Radarr","version":"6.3.0"}`)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	}))
	defer srv.Close()
	c, _, _ := newCatalog(t)
	ctx := context.Background()
	if r := c.Test(ctx, AppInput{Kind: "radarr", URL: srv.URL, APIKey: ptr("good")}); !r.OK || r.Version != "6.3.0" {
		t.Fatalf("good key: %+v", r)
	}
	if r := c.Test(ctx, AppInput{Kind: "radarr", URL: srv.URL, APIKey: ptr("bad")}); r.OK || !strings.Contains(r.Error, "401") {
		t.Fatalf("bad key: %+v", r)
	}
	if r := c.Test(ctx, AppInput{Kind: "sonarr", URL: srv.URL, APIKey: ptr("good")}); r.OK || !strings.Contains(r.Error, "Radarr") {
		t.Fatalf("wrong kind: %+v", r)
	}
	if r := c.Test(ctx, AppInput{Kind: "radarr", URL: srv.URL}); r.OK || !strings.Contains(r.Error, "api_key") {
		t.Fatalf("no key: %+v", r)
	}
}

// fakeApp answers like a media app's public endpoints.
func fakeApp(kind string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "" || r.Header.Get("X-Plex-Token") != "" {
			panic("detection sent a key")
		}
		p := r.URL.Path
		switch {
		case kind == "seerr" && p == "/api/v1/status":
			_, _ = io.WriteString(w, `{"version":"3.3.0","commitTag":"local"}`)
		case kind == "plex" && p == "/identity":
			_, _ = io.WriteString(w, `<MediaContainer machineIdentifier="abc" version="1.43.5"/>`)
		case kind == "fileflows" && p == "/api/status":
			_, _ = io.WriteString(w, `{"queue":0,"processing":0,"processed":5}`)
		case kind == "flaresolverr" && p == "/":
			_, _ = io.WriteString(w, `{"msg":"FlareSolverr is ready!","version":"3.3.21"}`)
		case kind == "byparr" && p == "/":
			http.Redirect(w, r, "/docs", http.StatusTemporaryRedirect)
		case kind == "byparr" && p == "/health":
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case kind == "qbittorrent" && p == "/":
			_, _ = io.WriteString(w, `<html><title>qBittorrent Web UI</title></html>`)
		case kind == "qbittorrent" && p == "/api/v2/app/version":
			_, _ = io.WriteString(w, `v4.5.2`)
		case (kind == "sonarr" || kind == "radarr") && p == "/ping":
			_, _ = io.WriteString(w, `{"status": "OK"}`)
		case (kind == "sonarr" || kind == "radarr") && p == "/":
			http.Redirect(w, r, "/login", http.StatusFound)
		case kind == "sonarr" && p == "/login":
			_, _ = io.WriteString(w, `<title>Login - Sonarr</title>`)
		case kind == "radarr" && p == "/login":
			_, _ = io.WriteString(w, `<title>Login - Radarr</title>`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestSuggest(t *testing.T) {
	ctx := context.Background()
	kinds := []string{"seerr", "plex", "fileflows", "flaresolverr", "byparr", "qbittorrent", "sonarr", "radarr", "other"}
	want := map[string]string{"byparr": "flaresolverr"}
	urls := map[string]string{}
	for _, k := range kinds {
		srv := fakeApp(k)
		defer srv.Close()
		urls[srv.URL] = k
	}
	c, st, _ := newCatalog(t)
	now := time.Now()
	devs := &diff.State{}
	var found []store.Discovered
	i := 0
	for u := range urls {
		id := "dev_" + string(rune('a'+i))
		devs.Devices = append(devs.Devices, diff.Device{Device: model.Device{ID: id, Kind: model.KindOther, Name: id, Source: "proxmox"},
			Present: true, FirstSeen: now, LastSeen: now})
		_, port := hostPort(u, 0)
		found = append(found, store.Discovered{DeviceID: id, Name: "HTTP", Port: port, Protocol: "http", Kind: "http", Target: u + "/"})
		i++
	}
	if _, err := st.SaveCycle(ctx, devs, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveDiscovered(ctx, found, now, 60, 5); err != nil {
		t.Fatal(err)
	}
	// One of them is configured already: not suggested again.
	var radarrURL string
	for u, k := range urls {
		if k == "radarr" {
			radarrURL = u
		}
	}
	if err := c.Add(ctx, AppInput{Name: "radarr", Kind: "radarr", URL: radarrURL, APIKey: ptr("k")}); err != nil {
		t.Fatal(err)
	}
	sug, err := c.Suggest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range sug {
		got[urls[s.URL]] = s.Kind
		if s.Name == "" || s.Name == "radarr" {
			t.Errorf("suggested name %q", s.Name)
		}
	}
	for _, k := range kinds {
		exp := k
		if w, ok := want[k]; ok {
			exp = w
		}
		switch k {
		case "radarr", "other":
			if _, ok := got[k]; ok {
				t.Errorf("%s suggested: %v", k, got[k])
			}
		default:
			if got[k] != exp {
				t.Errorf("%s detected as %q, want %q", k, got[k], exp)
			}
		}
	}
}

// A router VM forwarding ports to the apps behind it: each app answers at its
// own address and at the router's. One row per app, the forward listed with it.
func TestMergeForwards(t *testing.T) {
	s := func(kind, url, dev, ver string) Suggestion {
		return Suggestion{Kind: kind, URL: url, Device: dev, Version: ver}
	}
	found := []Suggestion{
		s("prowlarr", "http://10.1.0.186:9696", "prowlarr", ""),
		s("prowlarr", "http://10.0.0.140:9696", "router-vm", ""),
		s("qbittorrent", "http://10.1.0.115:8090", "qbittorrent", "4.5.2"),
		s("qbittorrent", "http://10.0.0.140:8090", "router-vm", "4.5.2"),
		s("radarr", "http://10.0.0.140:7878", "router-vm", ""), // radarr itself is set up already
		s("sonarr", "http://10.1.0.148:8989", "sonarr", ""),
		s("sonarr", "http://10.0.0.140:8989", "router-vm", ""),
	}
	configured := []AppInfo{{Name: "radarr", Kind: "radarr", URL: "http://10.1.0.221:7878"}}
	got := mergeForwards(found, configured)
	if len(got) != 3 {
		t.Fatalf("got %d suggestions, want 3: %+v", len(got), got)
	}
	for _, g := range got {
		if g.Device == "router-vm" || len(g.AlsoAt) != 1 || g.AlsoAt[0].Device != "router-vm" {
			t.Errorf("%s: %+v", g.Kind, g)
		}
	}

	// Not enough to be sure: everything stays listed.
	for name, in := range map[string][]Suggestion{
		"a host with one app is not a forwarder": {s("sonarr", "http://10.1.0.148:8989", "sonarr", ""), s("sonarr", "http://10.0.0.140:8989", "nas", "")},
		"two own instances: which one?": {
			s("sonarr", "http://10.1.0.148:8989", "sonarr", ""), s("sonarr", "http://10.1.0.149:8989", "sonarr-4k", ""),
			s("sonarr", "http://10.0.0.140:8989", "router-vm", ""), s("radarr", "http://10.0.0.140:7878", "router-vm", ""),
		},
		"different versions": {
			s("qbittorrent", "http://10.1.0.115:8090", "qb", "4.5.2"), s("qbittorrent", "http://10.0.0.140:8090", "router-vm", "4.6.0"),
			s("sonarr", "http://10.0.0.140:8989", "router-vm", ""),
		},
	} {
		if got := mergeForwards(in, nil); len(got) != len(in) {
			t.Errorf("%s: %d of %d kept: %+v", name, len(got), len(in), got)
		}
	}
}

// A FileFlows whose API needs a subscription: only its web page answers. It
// is still found, tested, and shown up with its version and a note.
func TestFileFlowsWebOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r) // /api/... is not there without a subscription
			return
		}
		_, _ = io.WriteString(w, `<!DOCTYPE html><html><head><meta name="app-version" content="26.11.1.8831" /><title>FileFlows</title></head></html>`)
	}))
	defer srv.Close()
	ctx := context.Background()
	client := &http.Client{Timeout: 5 * time.Second}
	if kind, version := identify(ctx, client, srv.URL); kind != "fileflows" || version != "26.11.1.8831" {
		t.Fatalf("identify = %q %q", kind, version)
	}
	c, _, _ := newCatalog(t)
	r := c.Test(ctx, AppInput{Kind: "fileflows", URL: srv.URL})
	if !r.OK || r.Version != "26.11.1.8831" || len(r.Issues) != 1 || !strings.Contains(r.Issues[0].Message, "subscription") {
		t.Fatalf("test = %+v", r)
	}
	// Not FileFlows at all: still down.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer other.Close()
	if r := c.Test(ctx, AppInput{Kind: "fileflows", URL: other.URL}); r.OK {
		t.Fatalf("a 404 server passed as FileFlows: %+v", r)
	}
}

// Newer FileFlows gives its counts at its Fenrus dashboard endpoint, to who has
// its token (decision 0088). A refused token isn't sent again for a while.
func TestFileFlowsFenrus(t *testing.T) {
	on, calls := true, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			_, _ = io.WriteString(w, `<html><head><meta name="app-version" content="26.11.1.8831" /><title>FileFlows</title></head></html>`)
		case r.URL.Path == "/webhook/fenrus" && on:
			calls++
			if r.Header.Get("X-Webhook-Token") != "good" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"Processing":1,"Failed":2,"Disabled":0,"OutOfSchedule":0,"Processed":1234,"Unprocessed":56,
				"UpdateAvailable":false,"Libraries":[{"Library":"Movies","TotalFiles":100,"OriginalSize":500000000000,"FinalSize":300000000000}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	c, _, _ := newCatalog(t)
	test := func(key string) TestResult {
		return c.Test(ctx, AppInput{Kind: "fileflows", URL: srv.URL, APIKey: &key})
	}
	r := test("good")
	got := map[string]string{}
	for _, s := range r.Stats {
		got[s.Label] = s.Value
	}
	if !r.OK || r.Version != "26.11.1.8831" || got["queue"] != "56" || got["processing"] != "1" || got["processed"] != "1234" ||
		got["failed"] != "2" || got["saved"] != Size(200000000000) {
		t.Fatalf("good token = %+v", r)
	}
	if r := test("wrong"); r.OK || !strings.Contains(r.Error, "refused the token") {
		t.Fatalf("wrong token = %+v", r)
	}
	if r := test(""); !r.OK || len(r.Issues) != 1 || r.Issues[0].Level != "info" {
		t.Fatalf("no token = %+v", r)
	}

	// The loop keeps its Source: the second round doesn't send the token again.
	src := &Source{App: App{Name: "ff", Kind: "fileflows", URL: srv.URL}, Key: "wrong"}
	f, err := NewFetcher([]*Source{src}, 5*time.Second, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	calls = 0
	for range 2 {
		f.phase1(ctx, src, &raw{r: map[string][]byte{}})
	}
	if calls != 1 {
		t.Fatalf("a refused token was sent %d times", calls)
	}
	on = false
	if r := test("good"); r.OK || !strings.Contains(r.Error, "is off") {
		t.Fatalf("endpoint off = %+v", r)
	}
}

// The page's own figures go before the Fenrus endpoint, which can count a file
// as processing long after its run ended (decision 0121).
func TestFileFlowsPageCounts(t *testing.T) {
	pill := func(icon, label string) string {
		return `<button><i class="frame-icon fas ` + icon + `"></i><span class="frame-label">` + label + `</span></button>`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			_, _ = io.WriteString(w, `<html><head><meta name="app-version" content="26.12.2.9002" /><title>FileFlows</title></head><body>`+
				pill("fa-running", "0 Runners")+pill("fa-clock", "4 Upcoming")+pill("fa-check-circle", "10,406 Finished")+pill("fa-times-circle", "3 Failed")+`</body></html>`)
		case r.URL.Path == "/webhook/fenrus" && r.Header.Get("X-Webhook-Token") == "good":
			_, _ = io.WriteString(w, `{"Processing":1,"Failed":3,"Processed":10406,"Unprocessed":0,"Libraries":[{"OriginalSize":500000000000,"FinalSize":300000000000}]}`)
		case r.URL.Path == "/webhook/fenrus":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, _, _ := newCatalog(t)
	for _, key := range []string{"good", "", "wrong"} {
		r := c.Test(context.Background(), AppInput{Kind: "fileflows", URL: srv.URL, APIKey: &key})
		var got []string
		for _, s := range r.Stats {
			got = append(got, s.Label+" "+s.Value)
		}
		want := "queue 4, processing 0, processed 10406, failed 3"
		if key == "good" {
			want += ", saved " + Size(200000000000)
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("token %q: %q", key, got)
		}
		if r.OK != (key != "wrong") || key == "wrong" && !strings.Contains(r.Error, "refused the token") {
			t.Errorf("token %q: %+v", key, r)
		}
	}
}

// An app set up under its name on a reverse proxy isn't offered again at its own address (issue 40): the proxy says where
// the name leads, and a media server says who it is. What can't be known can be hidden.
func TestSuggestKnowsAppsByTheirDomain(t *testing.T) {
	ctx := context.Background()
	c, st, _ := newCatalog(t)
	now := time.Now()
	state := &diff.State{Routes: []model.Route{
		{Proxy: "caddy", Host: "sonarr.example.com", TLS: true, Enabled: true, Source: "caddy"},
		{Proxy: "caddy", Host: "radarr.example.com", TLS: true, Enabled: false, Source: "caddy"},
	}}
	var found []store.Discovered
	urls := map[string]string{}
	for _, k := range []string{"sonarr", "radarr", "plex", "qbittorrent"} {
		srv := fakeApp(k)
		defer srv.Close()
		urls[k] = srv.URL
		_, port := hostPort(srv.URL, 0)
		state.Devices = append(state.Devices, diff.Device{Device: model.Device{ID: "dev_" + k, Kind: model.KindOther, Name: k, Source: "docker"}, Present: true, FirstSeen: now, LastSeen: now})
		found = append(found, store.Discovered{DeviceID: "dev_" + k, Name: "HTTP", Port: port, Protocol: "http", Kind: "http", Target: srv.URL + "/"})
	}
	for i := range state.Routes {
		kind, _, _ := strings.Cut(state.Routes[i].Host, ".")
		state.Routes[i].Backend = urls[kind]
	}
	// By a container's name, as a proxy in the same network has it.
	_, port := hostPort(urls["sonarr"], 0)
	state.Routes[0].Backend = "http://sonarr:" + strconv.Itoa(port)
	if _, err := st.SaveCycle(ctx, state, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveDiscovered(ctx, found, now, 60, 5); err != nil {
		t.Fatal(err)
	}
	other := fakeApp("plex") // the same server, at another address
	defer other.Close()
	for _, a := range []AppInput{
		{Name: "sonarr", Kind: "sonarr", URL: "https://sonarr.example.com", APIKey: ptr("k")},
		{Name: "radarr", Kind: "radarr", URL: "https://radarr.example.com", APIKey: ptr("k")},
		{Name: "plex", Kind: "plex", URL: other.URL, APIKey: ptr("k")},
	} {
		if err := c.Add(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	list := func() string {
		t.Helper()
		sug, err := c.Suggest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range sug {
			k := s.Kind
			if s.Hidden {
				k += " (hidden)"
			}
			out = append(out, k)
		}
		return strings.Join(out, ", ")
	}
	// Radarr's name is switched off at the proxy: it leads nowhere now.
	if got := list(); got != "qbittorrent, radarr" {
		t.Fatalf("found %s", got)
	}
	if err := c.HideSuggestion(ctx, urls["radarr"], true); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "qbittorrent, radarr (hidden)" {
		t.Errorf("after hiding: %s", got)
	}
	c.sugAt = time.Time{} // looked for again
	if got := list(); got != "qbittorrent, radarr (hidden)" {
		t.Errorf("after another look: %s", got)
	}
	if err := c.HideSuggestion(ctx, urls["radarr"], false); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "qbittorrent, radarr" {
		t.Errorf("after showing it again: %s", got)
	}
	if err := c.HideSuggestion(ctx, "http://10.0.0.9:1", true); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("hiding what wasn't found: %v", err)
	}
}
