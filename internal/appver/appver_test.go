package appver

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

// answers is what each app sends, shaped as on 2026-12-27.
var answers = map[string]struct{ path, body, want string }{
	"actual":         {"/info", `{"build":{"name":"@actual-app/sync-server","version":"26.12.0"}}`, "26.12.0"},
	"alertmanager":   {"/api/v2/status", `{"cluster":{"status":"ready"},"versionInfo":{"branch":"HEAD","version":"0.35.1"}}`, "0.35.1"},
	"audiobookshelf": {"/status", `{"app":"audiobookshelf","serverVersion":"2.30.0","isInit":true}`, "2.30.0"},
	"emby":           {"/System/Info/Public", `{"ServerName":"demo","Version":"4.9.1","Id":"x"}`, "4.9.1"},
	"evcc":           {"/api/state", `{"version":"0.321.1","siteTitle":"Home"}`, "0.321.1"},
	"flaresolverr":   {"/", `{"msg":"FlareSolverr is ready!","version":"3.4.6","userAgent":"x"}`, "3.4.6"},
	"forgejo":        {"/api/v1/version", `{"version":"17.0.5+gitea-1.22.0"}`, "17.0.5"},
	"frigate":        {"/api/version", `0.18.4-e078001`, "0.18.4"},
	"gitea":          {"/api/v1/version", `{"version":"28.5.0"}`, "28.5.0"},
	"gotify":         {"/version", `{"version":"3.2.0","commit":"abc","buildDate":"2026-10-01"}`, "3.2.0"},
	"grafana":        {"/api/health", `{"commit":"abc","database":"ok","version":"13.4.1"}`, "13.4.1"},
	"immich":         {"/api/server/version", `{"major":4,"minor":0,"patch":1,"prerelease":null}`, "4.0.1"},
	"influxdb":       {"/health", `{"name":"influxdb","status":"pass","version":"v2.10.0","commit":"abc"}`, "2.10.0"},
	"jellyfin":       {"/System/Info/Public", `{"ServerName":"demo","Version":"12.4.0","ProductName":"Jellyfin Server"}`, "12.4.0"},
	"linkding":       {"/health", `{"version":"1.45.0","status":"healthy"}`, "1.45.0"},
	"mealie":         {"/api/app/about", `{"production":true,"version":"v3.33.0","demoStatus":false}`, "3.33.0"},
	"nextcloud":      {"/status.php", `{"installed":true,"maintenance":false,"versionstring":"35.0.4","productname":"Nextcloud"}`, "35.0.4"},
	"ollama":         {"/api/version", `{"version":"0.40.26"}`, "0.40.26"},
	"open-webui":     {"/api/version", `{"version":"0.14.3","deployment_id":""}`, "0.14.3"},
	"plex":           {"/identity", `<?xml version="1.0" encoding="UTF-8"?><MediaContainer size="0" claimed="1" machineIdentifier="x" version="1.43.0-abcdef012"></MediaContainer>`, "1.43.0-abcdef012"},
	"portainer":      {"/api/system/status", `{"Version":"2.45.6","InstanceID":"x"}`, "2.45.6"},
	"prometheus":     {"/api/v1/status/buildinfo", `{"status":"success","data":{"version":"3.17.0","revision":"abc"}}`, "3.17.0"},
	"romm":           {"/api/heartbeat", `{"SYSTEM":{"VERSION":"5.5.2","SHOW_SETUP_WIZARD":false}}`, "5.5.2"},
	"sabnzbd":        {"/api?output=json&mode=version", `{"version":"5.0.1"}`, "5.0.1"},
	"seerr":          {"/api/v1/status", `{"version":"3.5.2","commitTag":"abc","updateAvailable":false}`, "3.5.2"},
	"stirling-pdf":   {"/api/v1/info/status", `{"version":"3.6.3","status":"UP"}`, "3.6.3"},
	"vaultwarden":    {"/api/version", `"1.38.0"`, "1.38.0"},
	"vikunja":        {"/api/v1/info", `{"version":"v2.9.1-21-gbf67b88e","frontend_url":""}`, "2.9.1"},
}

type fakeNet struct {
	answers map[string]string // URL → body
	fail    map[string]error
	asked   []string
}

func (f *fakeNet) Fetch(_ context.Context, target string, _ bool) (int, []byte, error) {
	f.asked = append(f.asked, target)
	if err := f.fail[target]; err != nil {
		return 0, nil, err
	}
	if b, ok := f.answers[target]; ok {
		return 200, []byte(b), nil
	}
	return 404, []byte("not found"), nil
}

type memStore struct {
	svcs     []store.Service
	idents   map[string]store.WebIdent
	versions []diff.VersionState
	media    *store.MediaState
	rows     map[int64]store.AppVersion
	saves    int
}

func (m *memStore) Services(context.Context) ([]store.Service, error) { return m.svcs, nil }
func (m *memStore) WebIdents(context.Context) (map[string]store.WebIdent, error) {
	return m.idents, nil
}
func (m *memStore) Versions(context.Context) ([]diff.VersionState, error) { return m.versions, nil }
func (m *memStore) LoadMedia(context.Context) (*store.MediaState, error)  { return m.media, nil }
func (m *memStore) AppVersions(context.Context) ([]store.AppVersion, error) {
	var out []store.AppVersion
	for _, s := range m.svcs {
		if r, ok := m.rows[s.ID]; ok {
			r.DeviceID, r.Port = s.DeviceID, s.Port
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memStore) SaveAppVersions(_ context.Context, rows []store.AppVersion, drop []int64, evs []model.Event) ([]model.Event, error) {
	m.saves++
	for _, id := range drop {
		delete(m.rows, id)
	}
	for _, r := range rows {
		m.rows[r.ServiceID] = r
	}
	return evs, nil
}

func (m *memStore) add(id int64, device, app, url string, port int) {
	m.svcs = append(m.svcs, store.Service{ID: id, DeviceID: device, DeviceName: device, Port: port, DevicePresent: true, Check: store.Check{Target: url}})
	m.idents[home.ServiceKey(id)] = store.WebIdent{Key: home.ServiceKey(id), OK: true, App: app, FinalURL: url}
}

func newStore() *memStore {
	return &memStore{idents: map[string]store.WebIdent{}, rows: map[int64]store.AppVersion{}}
}

func TestSources(t *testing.T) {
	for app := range sources {
		a, ok := answers[app]
		if !ok {
			t.Errorf("%s: no answer to test with", app)
			continue
		}
		if home.AppBySlug(app) == nil {
			t.Errorf("%s: not an app of the start page", app)
		}
		if updates.ProductFor(updates.KindWeb, app) == nil {
			t.Errorf("%s: no product, so its newest release is never known", app)
		}
		st := newStore()
		st.add(1, "ct", app, "http://10.0.0.5:8000/", 8000)
		l := &Loop{Store: st, Get: &fakeNet{answers: map[string]string{"http://10.0.0.5:8000" + a.path: a.body}}}
		if err := l.Round(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if got := st.rows[1]; got.Version != a.want || got.Error != "" {
			t.Errorf("%s: %q (%s), want %q", app, got.Version, got.Error, a.want)
		}
	}
}

func TestClean(t *testing.T) {
	for _, c := range [][3]string{{"mealie", "nightly", ""}, {"mealie", "", ""}, {"frigate", "0.18.4", "0.18.4"}, {"immich", "4.1.0-rc.2", "4.1.0-rc.2"},
		{"x", "v1.2.3+build5", "1.2.3"}, {"forgejo", "17.0.0-179-abcdef01+gitea-1.22.0", "17.0.0"}, {"x", "<html>1.2</html>" + strings.Repeat("x", 80), ""}} {
		if got := Clean(c[0], c[1]); got != c[2] {
			t.Errorf("Clean(%s, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestRounds(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	const web, tls = "http://10.0.0.5:3000", "https://10.0.0.5:3443"
	st := newStore()
	st.add(1, "git", "gitea", web+"/", 3000)
	st.add(2, "git", "gitea", tls+"/", 3443)
	st.add(3, "docker-app", "grafana", "http://10.0.0.6:3000/", 3000) // its image says it
	st.versions = []diff.VersionState{{Key: "container:docker-app", DeviceID: "docker-app", Kind: diff.VersionContainer, Name: "grafana/grafana", Version: "grafana/grafana:13"}}
	path := "/api/v1/version"
	n := &fakeNet{answers: map[string]string{web + path: `{"version":"28.4.0"}`, tls + path: `{"version":"28.4.0"}`}, fail: map[string]error{}}
	var told []model.Event
	l := &Loop{Store: st, Get: n, Now: func() time.Time { return now }, Publish: func(e []model.Event) { told = append(told, e...) }}
	round := func() {
		t.Helper()
		if err := l.Round(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	round()
	if len(told) != 0 || len(n.asked) != 2 {
		t.Fatalf("first sight: %d events, asked %v", len(told), n.asked)
	}
	round() // not due
	if len(n.asked) != 2 {
		t.Fatalf("asked again at once: %v", n.asked)
	}

	// Updated: one event, though it answers at two ports.
	now = now.Add(2 * time.Hour)
	n.answers[web+path], n.answers[tls+path] = `{"version":"28.5.0"}`, `{"version":"28.5.0"}`
	round()
	if len(told) != 1 || told[0].Kind != model.EventVersionChanged || told[0].Subject != diff.VersionSubject("web:git/gitea") {
		t.Fatalf("events = %+v", told)
	}
	since := st.rows[1].Since

	// Not answering: the version it last said stays.
	now = now.Add(2 * time.Hour)
	n.fail[web+path], n.fail[tls+path] = errors.New("timeout"), errors.New("timeout")
	round()
	if r := st.rows[1]; r.Version != "28.5.0" || r.Error == "" || !r.Since.Equal(since) {
		t.Fatalf("after a failure: %+v", r)
	}
	rows, _ := st.AppVersions(context.Background())
	run := Running(rows, Covered(st.versions, nil))
	if len(run) != 1 || run[0].Key != "web:git/gitea" || run[0].Version != "28.5.0" {
		t.Fatalf("running = %+v", run)
	}
	if u := UnreadApps(rows, Covered(st.versions, nil)); len(u) != 0 {
		t.Fatalf("unread = %+v", u)
	}

	// Something else answers there now: forgotten.
	st.idents[home.ServiceKey(1)] = store.WebIdent{App: "nginx"}
	delete(st.idents, home.ServiceKey(2))
	round()
	if len(st.rows) != 0 {
		t.Fatalf("rows = %+v", st.rows)
	}
}

type fakeLogins map[string]string // card → version

func (f fakeLogins) VersionApps() map[string]bool { return map[string]bool{"home-assistant": true} }
func (f fakeLogins) AppVersion(_ context.Context, card, _ string) (string, bool, error) {
	v, ok := f[card]
	return v, ok, nil
}

func TestLogin(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	st := newStore()
	st.add(1, "ha", "home-assistant", "http://10.0.0.7:8123/", 8123)
	st.add(2, "ha", "home-assistant", "https://10.0.0.7/", 443)
	logins := fakeLogins{}
	l := &Loop{Store: st, Get: &fakeNet{}, Logins: logins, Now: func() time.Time { return now }}
	none := func(string, string) bool { return false }
	for range 3 {
		if err := l.Round(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	rows, _ := st.AppVersions(context.Background())
	if u := UnreadApps(rows, none); len(u) != 1 || u[0].Why != store.NeedsLogin || st.saves != 1 {
		t.Fatalf("unread = %+v after %d saves", u, st.saves)
	}
	// Its widget is added: read at the next look, not an hour later.
	logins[home.ServiceKey(2)] = "2026.12.3"
	if err := l.Round(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	rows, _ = st.AppVersions(context.Background())
	if r := Running(rows, none); len(r) != 1 || r[0].Version != "2026.12.3" || len(UnreadApps(rows, none)) != 0 {
		t.Fatalf("running = %+v, rows %+v", r, rows)
	}
}

func TestCovered(t *testing.T) {
	c := Covered([]diff.VersionState{{DeviceID: "nas", Kind: diff.VersionPackage, Name: "immich"}},
		&store.MediaState{Apps: []store.MediaApp{{Name: "jf", Kind: "jellyfin", DeviceID: "ct", Version: "12.4.0"}}})
	for _, x := range []struct {
		device, app string
		want        bool
	}{{"nas", "immich", true}, {"ct", "jellyfin", true}, {"ct", "grafana", false}, {"other", "jellyfin", false}} {
		if got := c(x.device, x.app); got != x.want {
			t.Errorf("covered(%s, %s) = %v", x.device, x.app, got)
		}
	}
}
