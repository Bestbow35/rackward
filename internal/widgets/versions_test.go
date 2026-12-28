package widgets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// readTwice reads a widget from a server that gives these answers by path
// (404 for the rest), and returns the values by field and the requests sent.
func readTwice(t *testing.T, slug string, inputs, answers map[string]string) (map[string]Value, []string) {
	t.Helper()
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, r.Method+" "+r.URL.RequestURI())
		if a, ok := answers[r.Method+" "+r.URL.Path]; ok {
			_, _ = w.Write([]byte(a))
			return
		}
		http.Error(w, "{}", http.StatusNotFound)
	}))
	defer srv.Close()
	d, _ := Get(slug)
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: inputs}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var vals []Value
	for range 2 { // the second read uses what the first one learnt
		if vals, err = c.Read(context.Background(), nil, nil); err != nil {
			t.Fatalf("%s: %v (sent %v)", slug, err, sent)
		}
	}
	out := map[string]Value{}
	for _, v := range vals {
		out[v.Key] = v
	}
	return out, sent
}

func wantValues(t *testing.T, got map[string]Value, want map[string]any) {
	t.Helper()
	for k, w := range want {
		if g := got[k]; g.Error != "" || g.Value != w {
			t.Errorf("%s = %v (%s), want %v", k, g.Value, g.Error, w)
		}
	}
}

// TestGlances5: lists come wrapped in "data" without a "key", and rates are
// per second already.
func TestGlances5(t *testing.T) {
	in := map[string]string{"version": "5", "network": "eth0", "disk": "sda", "fs": "/", "sensor": "CPU", "gpu": "intel0"}
	list := func(key, item string) string {
		return `{"_key":"` + key + `","_levels":{},"data":[{"` + key + `":"other"},` + item + `],"time_since_update":2.0}`
	}
	got, _ := readTwice(t, "glances", in, map[string]string{
		"GET /api/5/quicklook":   `{"_levels":{},"cpu":6.2,"mem":55.9,"swap":0.1,"cpu_name":"Example CPU"}`,
		"GET /api/5/system":      `{"_levels":{},"hostname":"pve-01","linux_distro":"Debian 13","os_version":"6.12.0"}`,
		"GET /api/5/mem":         `{"total":1000,"used":600}`,
		"GET /api/5/network":     list("interface_name", `{"interface_name":"eth0","bytes_recv":1000,"bytes_sent":500}`),
		"GET /api/5/diskio":      list("disk_name", `{"disk_name":"sda","read_bytes":4000,"write_bytes":2000}`),
		"GET /api/5/fs":          list("mnt_point", `{"mnt_point":"/","size":1000,"free":400,"used":600}`),
		"GET /api/5/sensors":     list("label", `{"label":"CPU","value":48,"unit":"C"}`),
		"GET /api/5/gpu":         list("gpu_id", `{"gpu_id":"intel0","proc":17,"mem":5}`),
		"GET /api/5/processlist": list("pid", `{"pid":7,"name":"qemu","cpu_percent":4.0}`),
		"GET /api/5/containers":  `{"_key":"name","data":[{"name":"web","status":"running","cpu_percent":1.5}]}`,
	})
	wantValues(t, got, map[string]any{"cpu": 6.2, "net_rx": 8000.0, "net_tx": 4000.0, "disk_read": 4000.0, "disk_write": 2000.0,
		"fs_used": 60.0, "fs_free": 400.0, "temp": 48.0, "gpu_proc": 17.0, "os": "Debian 13 · 6.12.0"})
	if c, _ := got["containers"].Value.([]Item); len(c) != 1 || c[0].Sub != "running · 1.5 % CPU" {
		t.Errorf("containers %+v", got["containers"])
	}
}

// TestGlancesWrongVersion: after an update the card says what to change.
func TestGlancesWrongVersion(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	d, _ := Get("glances")
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"version": "4"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(context.Background(), []string{"cpu"}, nil); err == nil || !strings.Contains(err.Error(), "API version") {
		t.Errorf("err = %v", err)
	}
}

func TestOmadaSitesMoved(t *testing.T) {
	for _, tc := range []struct{ ver, sites string }{{"6.3.9", "/cid/api/v2/sites"}, {"6.4.0", "/cid/api/v2/user/sites"}, {"6.10.1", "/cid/api/v2/user/sites"}} {
		got, sent := readTwice(t, "omada", map[string]string{"username": "viewer", "password": "pw", "site": "Default"}, map[string]string{
			"GET /api/info":          `{"errorCode":0,"result":{"controllerVer":"` + tc.ver + `","omadacId":"cid"}}`,
			"POST /cid/api/v2/login": `{"errorCode":0,"result":{"token":"tok"}}`,
			"GET " + tc.sites:        `{"errorCode":0,"result":{"data":[{"id":"s1","name":"Default"}]}}`,
			"GET /cid/api/v2/sites/s1/dashboard/overviewDiagram": `{"errorCode":0,"result":{"totalClientNum":37,"connectedApNum":3,"connectedGatewayNum":1,"connectedSwitchNum":2}}`,
			"GET /cid/api/v2/sites/s1/alerts/num":                `{"errorCode":0,"result":{"alertNum":4}}`,
		})
		wantValues(t, got, map[string]any{"activeUser": 37.0, "connectedAp": 3.0, "alerts": 4.0})
		if tc.sites == "/cid/api/v2/user/sites" && !slices.Contains(sent, "GET /cid/api/v2/user/sites?currentPage=1&currentPageSize=100") {
			t.Errorf("%s: sent %v", tc.ver, sent)
		}
	}
}

// TestBookOrbitTotalsMoved: both places of the library's totals are read, and
// the one that answers is remembered.
func TestBookOrbitTotalsMoved(t *testing.T) {
	const reading = `{"inProgressBooks":3,"completedBooks":58}`
	for path, answer := range map[string]string{
		"/api/v1/statistics/library-overview": `{"books":640,"authors":212,"series":37,"storageBytes":2048}`,
		"/api/v1/statistics/summary":          `{"totalBooks":640,"totalAuthors":212,"totalSeries":37,"totalStorageBytes":2048}`,
	} {
		got, sent := readTwice(t, "bookorbit", map[string]string{"key": "k"}, map[string]string{
			"GET " + path: answer, "GET /api/v1/user-statistics/summary": reading})
		wantValues(t, got, map[string]any{"books": 640.0, "authors": 212.0, "series": 37.0, "storage": 2048.0, "finished": 58.0})
		last := sent[len(sent)-2:]
		if !slices.Contains(last, "GET "+path) {
			t.Errorf("%s: the second read asked %v", path, last)
		}
	}
}

// TestNPMplusCookie: NPMplus gives its token as a cookie that only goes over https.
func TestNPMplusCookie(t *testing.T) {
	logins, mfa := 0, false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/tokens":
			logins++
			if mfa {
				_ = json.NewEncoder(w).Encode(map[string]any{"requiresTotp": true, "expires": "2030-01-01T00:00:00Z"})
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "__Host-Http-token", Value: "s%3Atok.sig", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
			_, _ = w.Write([]byte(`{"expires":"2030-01-01T00:00:00Z"}`))
		case "GET /api/nginx/proxy-hosts":
			if c, err := r.Cookie("__Host-Http-token"); err != nil || c.Value != "s%3Atok.sig" || r.Header.Get("Authorization") != "" {
				http.Error(w, "{}", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`[{"id":1,"enabled":true},{"id":2,"enabled":false}]`))
		}
	}))
	defer srv.Close()
	d, _ := Get("npm")
	conf := &Conf{URL: srv.URL, Insecure: true, Inputs: map[string]string{"username": "p@example.com", "password": "pw"}}
	c, err := NewClient(d, conf, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		vals, err := c.Read(context.Background(), []string{"enabled", "total"}, nil)
		if err != nil || vals[0].Value != 1.0 || vals[1].Value != 2.0 {
			t.Fatalf("%+v %v", vals, err)
		}
	}
	if logins != 1 {
		t.Errorf("%d logins", logins)
	}
	mfa = true
	if c, err = NewClient(d, conf, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(context.Background(), nil, nil); err == nil || !strings.Contains(err.Error(), "two-step") {
		t.Errorf("err = %v", err)
	}
}

// TestKopiaToken: Kopia answers only with the token of its web page and the cookie that came with it.
func TestKopiaToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "rackward" || p != "pw" || r.Method != http.MethodGet {
			http.Error(w, "Access denied.", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "Kopia-Session-Cookie", Value: "s1", Path: "/"})
			_, _ = w.Write([]byte(`<html><head><title>KopiaUI</title><meta name="kopia-csrf-token" content="t0k" /></head></html>`))
		case "/api/v1/sources":
			if c, err := r.Cookie("Kopia-Session-Cookie"); err != nil || c.Value != "s1" || r.Header.Get("X-Kopia-Csrf-Token") != "t0k" {
				http.Error(w, "Invalid or missing CSRF token.", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"sources":[{"source":{"host":"nas-01","path":"/srv"},"status":"IDLE"}]}`))
		}
	}))
	defer srv.Close()
	d, _ := Get("kopia")
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"username": "rackward", "password": "pw"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	vals, err := c.Read(context.Background(), []string{"status"}, nil)
	if err != nil || len(vals) != 1 || vals[0].Value != "IDLE" {
		t.Errorf("%+v %v", vals, err)
	}
}

// TestArcaneAgents: Arcane 3 calls environments agents, and a key without a permission still shows what it may read.
func TestArcaneAgents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agents/0/containers/counts":
			_, _ = w.Write([]byte(`{"data":{"runningContainers":9}}`))
		case "/api/agents/0/images/updates/summary":
			http.Error(w, "{}", http.StatusForbidden)
		default:
			http.Error(w, "{}", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	d, _ := Get("arcane")
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"key": "k", "env": "0", "version": "1"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	vals, err := c.Read(context.Background(), []string{"running", "image_updates"}, nil)
	if err != nil || len(vals) != 2 || vals[0].Value != 9.0 || !strings.Contains(vals[1].Error, "image-updates:list") {
		t.Errorf("%+v %v", vals, err)
	}
	if _, err := c.Read(context.Background(), []string{"image_updates"}, nil); err == nil {
		t.Error("nothing could be read, and no error")
	}
}

// Keycloak 26.8 gives a client without the scope kc-admin-api a token, and refuses it.
func TestKeycloakWithoutAdminScope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"access_token":"t"}`))
			return
		}
		http.Error(w, "{}", http.StatusUnauthorized)
	}))
	defer srv.Close()
	d, _ := Get("keycloak")
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"realm": "home", "client_id": "rackward", "key": "s"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(context.Background(), []string{"users"}, nil); err == nil || !strings.Contains(err.Error(), "kc-admin-api") {
		t.Errorf("%v", err)
	}
}

// A personal space without a limit: the project's limit isn't the whole quota.
func TestOpenCloudQuota(t *testing.T) {
	d, _ := Get("opencloud")
	drive := func(kind string, total float64) any {
		return map[string]any{"driveType": kind, "quota": map[string]any{"total": total}}
	}
	for _, f := range d.Fields {
		if f.Key != "total" {
			continue
		}
		if v, err := f.Value(Docs{"drives": map[string]any{"value": []any{drive("personal", 0), drive("project", 1e9)}}}, nil); err == nil {
			t.Errorf("one without a limit: %v", v)
		}
		if v, err := f.Value(Docs{"drives": map[string]any{"value": []any{drive("personal", 2e9), drive("project", 1e9)}}}, nil); err != nil || v != 3e9 {
			t.Errorf("both with a limit: %v, %v", v, err)
		}
	}
}

// Test reads every field: without a check's UUID the counts still show.
func TestHealthchecksWithoutUUID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/checks/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"checks":[{"status":"up"},{"status":"down"}]}`))
	}))
	defer srv.Close()
	d, _ := Get("healthchecks")
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"key": "k"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := c.Read(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if (v.Key == "up" && v.Value != 1.0 && v.Value != 1) || (v.Key == "status" && v.Error == "") {
			t.Errorf("%+v", v)
		}
	}
}

// qBittorrent 5.2 answers a good login with 204 and nothing, a wrong one with 401.
func TestQbittorrentNewLogin(t *testing.T) {
	in := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.FormValue("password") == "right":
			in = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost:
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		case !in:
			http.Error(w, "Forbidden", http.StatusForbidden)
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	d, _ := Get("qbittorrent")
	for _, pw := range []string{"wrong", "right"} {
		c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"username": "admin", "password": pw}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Read(context.Background(), []string{"leech"}, nil)
		if pw == "right" && err != nil || pw == "wrong" && (err == nil || !strings.Contains(err.Error(), "refused the username or password")) {
			t.Errorf("%s: %v", pw, err)
		}
	}
}
