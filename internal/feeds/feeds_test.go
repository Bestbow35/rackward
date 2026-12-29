package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

// fakeWeb plays GitHub, MikroTik, OpenWrt, a registry (with an anonymous
// token and two pages of tags) and NVD. It records every request.
type fakeWeb struct {
	mu   sync.Mutex
	reqs []string
	srv  *httptest.Server
}

func newFakeWeb(t *testing.T) *fakeWeb {
	t.Helper()
	w := &fakeWeb{}
	w.srv = httptest.NewServer(http.HandlerFunc(w.serve))
	t.Cleanup(w.srv.Close)
	return w
}

func (w *fakeWeb) serve(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	w.reqs = append(w.reqs, r.Method+" "+r.URL.RequestURI()+" ua="+r.UserAgent())
	w.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/repos/Bestbow35/rackward/releases/latest":
		fmt.Fprint(rw, `{"tag_name":"v1.1.0","html_url":"https://example.invalid/r/v1.1.0","published_at":"2026-12-01T10:00:00Z","draft":false}`)
	case p == "/repos/Bestbow35/rackward/releases": // 1.2.0 is held back: not GitHub's latest
		fmt.Fprint(rw, `[{"tag_name":"v1.2.0"},{"tag_name":"v1.1.0"},{"tag_name":"v1.0.2"},{"tag_name":"v1.0.10","html_url":"https://example.invalid/r/v1.0.10"},
 {"tag_name":"v1.0.11","prerelease":true},{"tag_name":"v1.0.12","draft":true},{"tag_name":"nightly"},{"tag_name":"v1.0.1"},{"tag_name":"v1.0.0"}]`)
	case p == "/repos/Radarr/Radarr/releases/latest":
		fmt.Fprint(rw, `{"tag_name":"v6.0.4.10291","html_url":"https://example.invalid/radarr"}`)
	case p == "/repos/influxdata/influxdb/releases":
		fmt.Fprint(rw, `[{"tag_name":"v3.12.1"},{"tag_name":"v2.11.0-rc1","prerelease":true},{"tag_name":"v2.9.0"},{"tag_name":"v2.10.0","html_url":"https://example.invalid/i"},{"tag_name":"v1.12.3"}]`)
	case p == "/api/v1/repos/forgejo/forgejo/releases/latest":
		fmt.Fprint(rw, `{"tag_name":"v17.0.5","html_url":"https://example.invalid/f"}`)
	case p == "/repos/none/none/releases/latest":
		rw.WriteHeader(http.StatusNotFound)
	case p == "/routeros/NEWESTa7.stable":
		fmt.Fprint(rw, "7.20.6 1764000000")
	case p == "/api/downloads/5.json":
		fmt.Fprint(rw, `{"computer":{"Linux":{"version":"1.43.6.11212-fa660d0cd","release_date":1795453056},"Windows":{"version":"1.43.6.11212-fa660d0cd"}}}`)
	case p == "/.versions.json":
		fmt.Fprint(rw, `{"stable_version":"24.10.4","oldstable_version":"23.05.6"}`)
	case p == "/token":
		if r.URL.Query().Get("scope") != "repository:library/nginx:pull" || r.URL.Query().Get("service") != "reg" {
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(rw, `{"token":"t0k"}`)
	case strings.HasPrefix(p, "/v2/"):
		if r.Header.Get("Authorization") != "Bearer t0k" {
			rw.Header().Set("WWW-Authenticate", `Bearer realm="`+w.srv.URL+`/token",service="reg",scope="repository:library/nginx:pull"`)
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case p == "/v2/library/nginx/tags/list" && r.URL.Query().Get("last") == "":
			rw.Header().Set("Link", `</v2/library/nginx/tags/list?last=1.27.4&n=1000>; rel="next"`)
			fmt.Fprint(rw, `{"name":"library/nginx","tags":["1.26","1.27","1.27.3","1.27.4"]}`)
		case p == "/v2/library/nginx/tags/list":
			fmt.Fprint(rw, `{"name":"library/nginx","tags":["1.28","1.29","1.29.1","latest","mainline"]}`)
		case p == "/v2/library/nginx/manifests/1.27" && r.Method == http.MethodHead:
			rw.Header().Set("Docker-Content-Digest", "sha256:new")
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	case p == "/rest/json/cves/2.0":
		if r.URL.Query().Get("virtualMatchString") != "cpe:2.3:o:mikrotik:routeros" {
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(rw, nvdSample)
	default:
		rw.WriteHeader(http.StatusNotFound)
	}
}

func (w *fakeWeb) fetcher() *Fetcher {
	u := w.srv.URL
	return &Fetcher{GitHub: u, Codeberg: u, MikroTik: u, OpenWrt: u, Plex: u, NVD: u, Registry: func(string) string { return u }}
}

func (w *fakeWeb) requests() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.reqs...)
}

// One CVE with a range for RouterOS and one for another product (ignored),
// one rejected.
const nvdSample = `{"totalResults":2,"vulnerabilities":[
 {"cve":{"id":"CVE-2025-1111","vulnStatus":"Analyzed","descriptions":[{"lang":"en","value":"A bug in the web interface."}],
  "metrics":{"cvssMetricV31":[{"type":"Secondary","cvssData":{"baseScore":5.0,"baseSeverity":"MEDIUM"}},
   {"type":"Primary","cvssData":{"baseScore":7.5,"baseSeverity":"HIGH"}}]},
  "configurations":[{"nodes":[{"cpeMatch":[
   {"vulnerable":true,"criteria":"cpe:2.3:o:mikrotik:routeros:*:*:*:*:*:*:*:*","versionStartIncluding":"7.0","versionEndExcluding":"7.20.5"},
   {"vulnerable":true,"criteria":"cpe:2.3:o:other:thing:1.0:*:*:*:*:*:*:*"},
   {"vulnerable":false,"criteria":"cpe:2.3:h:mikrotik:crs317:-:*:*:*:*:*:*:*"}]}]}]}},
 {"cve":{"id":"CVE-2025-2222","vulnStatus":"Rejected","configurations":[{"nodes":[{"cpeMatch":[
   {"vulnerable":true,"criteria":"cpe:2.3:o:mikrotik:routeros:7.20.4:*:*:*:*:*:*:*"}]}]}]}}]}`

func TestFetchers(t *testing.T) {
	w := newFakeWeb(t)
	f := w.fetcher()
	ctx := context.Background()

	rel, err := f.Rackward(ctx, "v1.0.1")
	if err != nil || rel.Version != "1.1.0" || rel.URL == "" || rel.Published.IsZero() {
		t.Errorf("rackward = %+v, %v", rel, err)
	}
	// The ones between, newest first: no drafts, pre-releases or held back ones, nor what runs.
	if b := rel.Between; len(b) != 2 || b[0].Version != "1.0.10" || b[0].URL == "" || b[1].Version != "1.0.2" {
		t.Errorf("between = %+v", b)
	}
	n := len(w.requests())
	for _, running := range []string{"v1.1.0", "v1.2.0", "dev"} { // nothing between: the list isn't read
		if rel, err = f.Rackward(ctx, running); err != nil || rel.Version != "1.1.0" || rel.Between != nil {
			t.Errorf("rackward from %s = %+v, %v", running, rel, err)
		}
	}
	if got := len(w.requests()) - n; got != 3 {
		t.Errorf("%d requests, want 3", got)
	}
	if rel, err = f.Release(ctx, "github:Radarr/Radarr"); err != nil || rel.Version != "6.0.4.10291" {
		t.Errorf("radarr = %+v, %v", rel, err)
	}
	if _, err = f.Release(ctx, "github:none/none"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("missing repo: %v", err)
	}
	if rel, err = f.Release(ctx, "mikrotik:routeros"); err != nil || rel.Version != "7.20.6" || rel.Published.Year() != 2025 {
		t.Errorf("routeros = %+v, %v", rel, err)
	}
	if rel, err = f.Release(ctx, "openwrt"); err != nil || rel.Version != "24.10.4" || !strings.Contains(rel.URL, "24.10") {
		t.Errorf("openwrt = %+v, %v", rel, err)
	}

	if rel, err = f.Release(ctx, "plex:server"); err != nil || rel.Version != "1.43.6.11212-fa660d0cd" || rel.Published.Year() != 2026 {
		t.Errorf("plex = %+v, %v", rel, err)
	}

	im, _ := updates.ParseImage("nginx:1.27")
	info, err := f.Image(ctx, im)
	if err != nil || info.Newer != "1.29" || info.Digest != "sha256:new" {
		t.Errorf("image = %+v, %v", info, err)
	}

	cves, err := f.CVEs(ctx, "o:mikrotik:routeros", nil)
	if err != nil || len(cves) != 1 || cves[0].Score != 7.5 || cves[0].Severity != "HIGH" || len(cves[0].Ranges) != 1 ||
		cves[0].Ranges[0].EndExcluding != "7.20.5" {
		t.Errorf("cves = %+v, %v", cves, err)
	}
	if v := updates.Affecting(cves, "7.20.4"); len(v) != 1 || v[0].Fixed != "7.20.5" {
		t.Errorf("affecting = %+v", v)
	}

	// Nothing sent but the request: a generic user agent, no version.
	for _, r := range w.requests() {
		if !strings.HasSuffix(r, " ua=rackward") || strings.Contains(r, "7.20.4") {
			t.Errorf("request %q", r)
		}
	}
}

func TestNextLinkStaysOnTheRegistry(t *testing.T) {
	if got := nextLink("https://reg.example", `<https://evil.example/v2/x?last=a>; rel="next"`); got != "" {
		t.Errorf("followed a link to another host: %q", got)
	}
	if got := nextLink("https://reg.example", `</v2/x/tags/list?last=a>; rel="next"`); got != "https://reg.example/v2/x/tags/list?last=a" {
		t.Errorf("relative link = %q", got)
	}
}

// memStore is the loop's store, in memory.
type memStore struct {
	mu       sync.Mutex
	versions []diff.VersionState
	media    *store.MediaState
	cache    map[string]store.Cached
	settings map[string]string
	ignored  map[string]updates.Ignore
	apps     []store.AppVersion
}

func (m *memStore) AppVersions(context.Context) ([]store.AppVersion, error) { return m.apps, nil }

func (m *memStore) Versions(context.Context) ([]diff.VersionState, error) { return m.versions, nil }
func (m *memStore) LoadMedia(context.Context) (*store.MediaState, error)  { return m.media, nil }
func (m *memStore) ReleaseCache(context.Context) (map[string]store.Cached, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]store.Cached{}
	for k, v := range m.cache {
		out[k] = v
	}
	return out, nil
}
func (m *memStore) PutReleaseCache(_ context.Context, cs []store.Cached, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range cs {
		m.cache[c.Key] = c
	}
	return nil
}
func (m *memStore) Setting(_ context.Context, k string) (string, bool, error) {
	v, ok := m.settings[k]
	return v, ok, nil
}
func (m *memStore) IgnoredUpdates(context.Context) (map[string]updates.Ignore, error) {
	return m.ignored, nil
}
func (m *memStore) SetSetting(_ context.Context, k, v string) error { m.settings[k] = v; return nil }

// A product with several lines gets the newest of its own, and Forgejo's
// releases are on Codeberg (decision 0147).
func TestAppFeeds(t *testing.T) {
	f := newFakeWeb(t).fetcher()
	for _, c := range []struct{ app, runs, want string }{
		{"influxdb", "2.9.0", "2.10.0"}, {"influxdb", "1.8.10", "1.12.3"}, {"influxdb", "3.12.1", "3.12.1"}, {"influxdb", "4.0.0", ""}, {"forgejo", "16.0.0", "17.0.5"},
	} {
		r, err := f.Release(context.Background(), updates.ProductFor(updates.KindWeb, c.app).FeedFor(c.runs))
		if r.Version != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s %s: %+v, %v", c.app, c.runs, r, err)
		}
	}
	if s := updates.ProductFor(updates.KindWeb, "seerr").FeedFor("2.7.3"); s != "" {
		t.Errorf("an old Overseerr is looked up as %s", s)
	}
}

func TestLoopRound(t *testing.T) {
	w := newFakeWeb(t)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	st := &memStore{cache: map[string]store.Cached{}, settings: map[string]string{},
		versions: []diff.VersionState{
			{Key: "os:crs", DeviceID: "crs", Kind: "os", Name: "RouterOS", Version: "7.20.4"},
			{Key: "os:sw", DeviceID: "sw", Kind: "os", Name: "SwOS", Version: "2.18"}, // nothing to look up
			{Key: "container:web", DeviceID: "web", Kind: "container", Name: "nginx", Version: "nginx:1.27", Digest: "sha256:old"},
		},
		media: &store.MediaState{Apps: []store.MediaApp{{Name: "radarr", Kind: "radarr", Version: "5.26.2.10099"}}}}
	l := &Loop{Store: st, Fetch: w.fetcher(), Settings: &Settings{Store: st}, CVEs: true, Now: func() time.Time { return now }}

	// Both switches off (the default): nothing is fetched.
	l.Round(context.Background(), false)
	if n := len(w.requests()); n != 0 {
		t.Fatalf("%d requests with online checks off", n)
	}

	if err := l.Settings.Set(context.Background(), SettingOnline, true); err != nil {
		t.Fatal(err)
	}
	l.Round(context.Background(), false)
	want := []string{updates.FeedKey("mikrotik:routeros"), updates.CVEKey("o:mikrotik:routeros"),
		"image:docker.io/library/nginx:1.27", updates.FeedKey("github:Radarr/Radarr")}
	for _, k := range want {
		if c, ok := st.cache[k]; !ok || c.Error != "" {
			t.Errorf("%s = %+v", k, c)
		}
	}
	if _, ok := st.cache[RackwardKey]; ok || len(st.cache) != len(want) {
		t.Errorf("cache = %v", st.cache)
	}
	k := KnownFrom(st.cache)
	items := updates.Assess(must(RunningNow(context.Background(), st)), nil, k)
	got := map[string]string{}
	for _, it := range items {
		got[it.Key] = it.Status + " " + it.Latest
	}
	if got["os:crs"] != "outdated 7.20.6" || got["container:web"] != "outdated 1.29" || got["media:radarr"] != "outdated 6.0.4.10291" ||
		got["os:sw"] != "unknown " {
		t.Errorf("assessed = %v", got)
	}

	// A round an hour later fetches nothing; a day later everything again.
	n := len(w.requests())
	now = now.Add(time.Hour)
	l.Round(context.Background(), false)
	if len(w.requests()) != n {
		t.Error("fetched again within a day")
	}
	// Rackward's own check, on its own switch.
	_ = l.Settings.Set(context.Background(), SettingOnline, false)
	_ = l.Settings.Set(context.Background(), SettingRackward, true)
	l.Round(context.Background(), false)
	var rel updates.Release
	if err := json.Unmarshal([]byte(st.cache[RackwardKey].Data), &rel); err != nil || rel.Version != "1.1.0" {
		t.Errorf("rackward release = %+v %v", st.cache[RackwardKey], err)
	}
	for _, r := range w.requests()[n:] {
		if !strings.Contains(r, "/repos/Bestbow35/rackward/") {
			t.Errorf("with only Rackward's check on, fetched %q", r)
		}
	}
}

// A newer Rackward goes to the alert targets once: not before there is a
// target, again until one is reached, never with the switch off.
func TestAnnounceRelease(t *testing.T) {
	w := newFakeWeb(t) // GitHub says 1.1.0
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	st := &memStore{cache: map[string]store.Cached{}, settings: map[string]string{}, media: &store.MediaState{}}
	targets, sent, calls := 0, 0, 0
	loop := func(version string) *Loop {
		return &Loop{Store: st, Fetch: w.fetcher(), Settings: &Settings{Store: st}, Version: version, Now: func() time.Time { return now },
			Announce: func(_ context.Context, r updates.Release) (int, int) {
				calls++
				if r.Version != "1.1.0" {
					t.Errorf("announced %q", r.Version)
				}
				return targets, sent
			}}
	}
	l, ctx := loop("v1.0.0"), context.Background()
	round := func() { now = now.Add(time.Hour); l.Round(ctx, false) }
	round()
	if calls != 0 || l.Settings.Answered(ctx) {
		t.Fatalf("before an answer: %d calls, answered %v", calls, l.Settings.Answered(ctx))
	}
	_ = l.Settings.Set(ctx, SettingRackward, true)
	if !l.Settings.Answered(ctx) || !l.Settings.ReleaseAlerts(ctx) {
		t.Fatal("yes isn't an answer, or messages aren't on by default")
	}
	round() // no target yet
	targets = 2
	round() // none reached
	sent = 1
	round() // reached
	round() // already told
	if calls != 3 {
		t.Errorf("calls %d, want 3", calls)
	}
	// After a restart it isn't told again.
	l = loop("v1.0.0")
	round()
	if calls != 3 {
		t.Errorf("told again after a restart: %d", calls)
	}
	delete(st.settings, settingAnnounced)
	_ = l.Settings.Set(ctx, SettingReleaseAlerts, false)
	round()
	_ = l.Settings.Set(ctx, SettingReleaseAlerts, true)
	for _, version := range []string{"v1.1.0", "v1.2.0", "v1.0.0-3-gabc"} { // newest, newer, a dev build
		l = loop(version)
		round()
	}
	if calls != 3 {
		t.Errorf("announced when it shouldn't: %d", calls)
	}
	// "No" and the config's yes both settle the question.
	no := &Settings{Store: &memStore{settings: map[string]string{SettingRackward: "off"}}}
	if !no.Answered(ctx) || no.Rackward(ctx) {
		t.Error("no isn't an answer")
	}
	if !(&Settings{Store: &memStore{settings: map[string]string{}}, RackwardDefault: true}).Answered(ctx) {
		t.Error("asked although the config switches it on")
	}
}

// Rackward's own releases are looked at every hour, before the slow lookups,
// and at once for the Update button; never with the switch off (decision 0177).
func TestOwnReleasesHourly(t *testing.T) {
	w := newFakeWeb(t)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	st := &memStore{cache: map[string]store.Cached{}, settings: map[string]string{}, media: &store.MediaState{}}
	changed, ctx := 0, context.Background()
	l := &Loop{Store: st, Fetch: w.fetcher(), Settings: &Settings{Store: st}, Version: "v1.1.0", Now: func() time.Time { return now },
		Changed: func() { changed++ }}
	if err := l.CheckOwn(ctx); err != nil || len(w.requests()) != 0 {
		t.Fatalf("switched off: %v, %q", err, w.requests())
	}
	_ = l.Settings.Set(ctx, SettingRackward, true)
	step := func(what string, after time.Duration, look func(), want int) {
		t.Helper()
		n, c := len(w.requests()), changed
		now = now.Add(after)
		look()
		if got := len(w.requests()) - n; got != want || changed-c != want {
			t.Errorf("%s: %d requests, told %d times, want %d", what, got, changed-c, want)
		}
	}
	round := func() { l.Round(ctx, false) }
	press := func() {
		if err := l.CheckOwn(ctx); err != nil {
			t.Error(err)
		}
	}
	step("first round", 0, round, 1)
	step("half an hour later", 30*time.Minute, round, 0)
	step("the button", 0, press, 1)
	step("the button again", 30*time.Second, press, 0)
	step("an hour later", time.Hour, round, 1)

	// GitHub away: the last answer is kept, and it is tried again within the hour.
	w.srv.Close()
	now = now.Add(time.Hour)
	if err := l.CheckOwn(ctx); err == nil {
		t.Error("no error from a GitHub that is away")
	}
	var rel updates.Release
	if c := st.cache[RackwardKey]; c.Error == "" || json.Unmarshal([]byte(c.Data), &rel) != nil || rel.Version != "1.1.0" {
		t.Errorf("after a failed look: %+v", c)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// An image with a long-term and a short-term line: "latest" says which one its
// maker puts people on (decision 0135).
func TestImageFollowsLatest(t *testing.T) {
	digests := map[string]string{"2.45.5": "a", "2.45.6": "lts", "3.2.0": "b", "3.2.1": "sts", "latest": "lts",
		"2.45.5-alpine": "c", "2.45.6-alpine": "ltsa", "3.2.1-alpine": "stsa", "alpine": "ltsa", "2.45.6-odd": "d", "3.2.1-odd": "e"}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tags/list") {
			var tags []string
			for k := range digests {
				tags = append(tags, k)
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"tags": tags})
			return
		}
		d := digests[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]
		if d == "" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		rw.Header().Set("Docker-Content-Digest", "sha256:"+d)
	}))
	defer srv.Close()
	f := &Fetcher{Registry: func(string) string { return srv.URL }}
	for tag, want := range map[string]string{
		"2.45.6":        "", // it is latest
		"2.45.5":        "2.45.6",
		"3.2.0":         "3.2.1", // on the short-term line already: latest is older
		"2.45.5-alpine": "2.45.6-alpine",
		"2.45.6-alpine": "",
		"2.45.6-odd":    "3.2.1-odd", // nothing moves with these: the highest number
	} {
		info, err := f.Image(context.Background(), updates.Image{Registry: "docker.io", Repo: "x/y", Tag: tag})
		if err != nil || info.Newer != want {
			t.Errorf("%s: newer %q, %v, want %q", tag, info.Newer, err, want)
		}
	}
}
