package widgets

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/store"
)

var update = flag.Bool("update", false, "rewrite testdata/widgets/*/want.json")

const fixtures = "../../testdata/widgets"

// fixedNow is the clock fixtures are read at (fields that count "recent").
var fixedNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// fixture is one widget's synthetic recording: answers by request, and the
// settings to read it with.
type fixture struct {
	// Answers by "METHOD /path" (query ignored, but "METHOD /path?cmd=x" is
	// tried first for APIs that name the read in a cmd parameter), "POST /path
	// <rpc name>" for JSON-RPC, or "RPC <method>" for TrueNAS. A string answer that starts
	// with "text:" is sent as plain text; {"status": N} with "__status" sends
	// that status.
	Answers map[string]json.RawMessage
	Conf    struct {
		Inputs map[string]string `json:"inputs"`
		Custom []Custom          `json:"custom"`
		// Errors lists fields that may not have a value with this recording.
		Errors []string `json:"errors"`
		// Arrs: the *arr apps a calendar reads (Conf.Arrs).
		Arrs []Lent `json:"arrs"`
		// URL replaces the recording server's address for a widget that
		// makes no request (iframe), so want.json doesn't hold a port.
		URL string `json:"url"`
	}
}

func loadFixture(t *testing.T, slug string) fixture {
	t.Helper()
	var f fixture
	b, err := os.ReadFile(filepath.Join(fixtures, slug, "answers.json"))
	if err != nil {
		t.Fatalf("%s: no fixtures: %v", slug, err)
	}
	if err := json.Unmarshal(b, &f.Answers); err != nil {
		t.Fatalf("%s answers.json: %v", slug, err)
	}
	if b, err := os.ReadFile(filepath.Join(fixtures, slug, "conf.json")); err == nil {
		if err := json.Unmarshal(b, &f.Conf); err != nil {
			t.Fatalf("%s conf.json: %v", slug, err)
		}
	}
	return f
}

// request is one request the recording server saw.
type request struct {
	Method, Path, Query, Body string
	Header                    http.Header
}

// recorder answers a fixture's requests and records every one.
type recorder struct {
	mu   sync.Mutex
	seen []request
	f    fixture
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.seen = append(r.seen, request{Method: req.Method, Path: req.URL.Path, Query: req.URL.RawQuery, Body: string(body),
		Header: req.Header.Clone()})
	r.mu.Unlock()
	key := req.Method + " " + req.URL.Path
	if act := req.Header.Get("SoapAction"); act != "" { // TR-064: the action names the read
		if _, a, ok := strings.Cut(act, "#"); ok {
			key += " " + a
		}
	}
	if _, ok := r.f.Answers[key+"?"+req.URL.RawQuery]; ok && req.URL.RawQuery != "" {
		key += "?" + req.URL.RawQuery
	} else if cmd := req.URL.Query().Get("cmd"); cmd != "" {
		if _, ok := r.f.Answers[key+"?cmd="+cmd]; ok {
			key += "?cmd=" + cmd
		}
	}
	if _, ok := r.f.Answers[key+" "+string(body)]; ok && len(body) > 0 {
		key += " " + string(body) // a fixed read body (Komodo's /read)
	} else if req.Method == http.MethodPost {
		if names, err := httpx.RPCNames(body); err == nil && len(names) == 1 {
			if _, ok := r.f.Answers[key+" "+names[0]]; ok {
				key += " " + names[0]
			}
		}
	}
	a, ok := r.f.Answers[key]
	if !ok {
		http.Error(w, "no fixture for "+key, http.StatusNotFound)
		return
	}
	var s string
	if json.Unmarshal(a, &s) == nil && strings.HasPrefix(s, "text:") {
		_, _ = io.WriteString(w, strings.TrimPrefix(s, "text:"))
		return
	}
	if json.Unmarshal(a, &s) == nil && strings.HasPrefix(s, "header:") { // "header:Name: value\nbody"
		h, body, _ := strings.Cut(strings.TrimPrefix(s, "header:"), "\n")
		if k, v, ok := strings.Cut(h, ": "); ok {
			w.Header().Set(k, v)
		}
		_, _ = io.WriteString(w, body)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(a)
}

// rewrite sends every request to the recording server (internet widgets'
// fixed endpoints included), under httpx's guard.
type rewrite struct{ to *url.URL }

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = rw.to.Scheme, rw.to.Host
	return http.DefaultTransport.RoundTrip(r)
}

// readFixture reads every field of a Def against its recording.
func readFixture(t *testing.T, d *Def) ([]Value, *recorder) {
	t.Helper()
	vals, rec, err := readAnswers(t, d, loadFixture(t, d.Slug))
	if err != nil {
		t.Fatalf("%s: read: %v", d.Slug, err)
	}
	return vals, rec
}

// readAnswers reads a widget from a server that gives these answers.
func readAnswers(t *testing.T, d *Def, f fixture) ([]Value, *recorder, error) {
	t.Helper()
	var undo []func()
	defer func() {
		for _, u := range undo {
			u()
		}
	}()
	rec := &recorder{f: f}
	srv := httptest.NewServer(rec)
	undo = append(undo, srv.Close)
	to, _ := url.Parse(srv.URL)
	conf := &Conf{URL: srv.URL + "/", Inputs: map[string]string{}, Custom: f.Conf.Custom}
	if f.Conf.URL != "" {
		conf.URL = f.Conf.URL
	}
	if f.Conf.Arrs != nil {
		conf.Arrs = func(context.Context) ([]Lent, error) { return f.Conf.Arrs, nil }
	}
	if d.Scheme != "" {
		conf.URL = d.firstScheme() + "://" + to.Host
	}
	for _, in := range d.Inputs {
		if in.Default != "" {
			conf.Inputs[in.Name] = in.Default
		}
		if in.Secret {
			conf.Inputs[in.Name] = "test-" + in.Name
		}
	}
	for k, v := range f.Conf.Inputs {
		conf.Inputs[k] = v
	}
	tr := func(o httpx.Options) (*http.Client, error) {
		o.Transport = rewrite{to: to}
		return httpx.New(o)
	}
	old := truenasRPC
	truenasRPC = func(_ context.Context, _ *Client, _ *Conf, methods []string) (map[string]json.RawMessage, error) {
		out := map[string]json.RawMessage{}
		for _, m := range methods {
			rec.mu.Lock()
			rec.seen = append(rec.seen, request{Method: "RPC", Path: m})
			rec.mu.Unlock()
			a, ok := f.Answers["RPC "+m]
			if !ok {
				return nil, fmt.Errorf("no fixture for RPC %s", m)
			}
			out[m] = a
		}
		return out, nil
	}
	undo = append(undo, func() { truenasRPC = old })
	oldAPC := apcStatus
	apcStatus = func(_ context.Context, addr string) (map[string]any, error) {
		rec.mu.Lock()
		rec.seen = append(rec.seen, request{Method: "NIS", Path: "status"})
		rec.mu.Unlock()
		var m map[string]any
		if err := json.Unmarshal(f.Answers["NIS status"], &m); err != nil {
			return nil, fmt.Errorf("no fixture for NIS status: %w", err)
		}
		return m, nil
	}
	undo = append(undo, func() { apcStatus = oldAPC })
	oldGame := gameQuery
	gameQuery = func(_ context.Context, proto, addr string) (map[string]any, error) {
		rec.mu.Lock()
		rec.seen = append(rec.seen, request{Method: "GAME", Path: proto})
		rec.mu.Unlock()
		var m map[string]any
		if err := json.Unmarshal(f.Answers["GAME "+proto], &m); err != nil {
			return nil, fmt.Errorf("no fixture for GAME %s: %w", proto, err)
		}
		return m, nil
	}
	undo = append(undo, func() { gameQuery = oldGame })
	oldSys := sysStats
	sysStats = func(_ context.Context, disks []string, iface string) (map[string]any, error) {
		var m map[string]any
		if err := json.Unmarshal(f.Answers["SYS stats"], &m); err != nil {
			return nil, fmt.Errorf("no fixture for SYS stats: %w", err)
		}
		return m, nil // this host is read without a request
	}
	undo = append(undo, func() { sysStats = oldSys })
	oldNow := nowFunc
	nowFunc = func() time.Time { return fixedNow }
	undo = append(undo, func() { nowFunc = oldNow })
	c, err := NewClient(d, conf, nil, tr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	vals, err := c.Read(ctx, nil, f.Conf.Custom)
	return vals, rec, err
}

// TestWidgetFields reads every widget against its synthetic recording: each
// field has a value (or is listed as expected not to), equal to want.json.
func TestWidgetFields(t *testing.T) {
	for _, d := range All() {
		t.Run(d.Slug, func(t *testing.T) {
			vals, _ := readFixture(t, d)
			f := loadFixture(t, d.Slug)
			got := map[string]Value{}
			for _, v := range vals {
				got[v.Key] = v
			}
			for _, fl := range d.Fields {
				v, ok := got[fl.Key]
				if !ok {
					if !fl.StoreOnly {
						t.Errorf("%s: no value", fl.Key)
					}
					continue
				}
				if v.Error != "" && !slices.Contains(f.Conf.Errors, fl.Key) && !fl.StoreOnly {
					t.Errorf("%s: %s", fl.Key, v.Error)
				}
			}
			for _, cf := range f.Conf.Custom {
				if v := got[cf.Key]; v.Error != "" {
					t.Errorf("custom %s: %s", cf.Key, v.Error)
				}
			}
			b, err := json.MarshalIndent(vals, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			b = append(b, '\n')
			path := filepath.Join(fixtures, d.Slug, "want.json")
			if *update {
				if err := os.WriteFile(path, b, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("no want.json (go test ./internal/widgets -run TestWidgetFields -update): %v", err)
			}
			if string(want) != string(b) {
				t.Errorf("values differ from want.json:\n%s", b)
			}
		})
	}
}

// TestWidgetsNeverWrite runs every Def against a recording server: any
// request that isn't GET must be in the Def's allow-lists (decision 0065).
func TestWidgetsNeverWrite(t *testing.T) {
	for _, d := range All() {
		t.Run(d.Slug, func(t *testing.T) {
			_, rec := readFixture(t, d)
			if d.Local {
				if len(rec.seen) != 0 {
					t.Errorf("a widget that makes no request sent %d", len(rec.seen))
				}
				return
			}
			if len(rec.seen) == 0 {
				t.Fatal("the recording server saw nothing")
			}
			for _, r := range rec.seen {
				switch r.Method {
				case http.MethodGet, http.MethodHead:
					continue
				case "RPC":
					continue // TrueNAS: truenas.ReadRPC's own allow-list, tested there
				case "NIS":
					continue // apcupsd: the one status command, over its own connection
				case "GAME":
					continue // a game server's status query (gameproto.go, tested there)
				}
				if r.Query != "" && slices.ContainsFunc(d.AllowForm, func(e string) bool {
					return strings.HasPrefix(e, r.Method+" "+r.Path+"?"+r.Query+" ")
				}) {
					continue // httpx checked the form's fields before it left
				}
				key := r.Method + " " + r.Path
				if allowedWrite(d.AllowWrite, key) || slices.Contains(d.AllowBody, key+" "+r.Body) {
					continue
				}
				if slices.ContainsFunc(d.AllowBody, func(e string) bool { return strings.HasPrefix(e, key+" ") }) {
					t.Errorf("%s with body %q isn't the allowed read", key, r.Body)
					continue
				}
				names, err := httpx.RPCNames([]byte(r.Body))
				if err != nil {
					t.Errorf("%s isn't allowed and isn't JSON-RPC", key)
					continue
				}
				for _, n := range names {
					if !slices.Contains(d.AllowRPC, key+" "+n) {
						t.Errorf("%s %s isn't in the allow-lists", key, n)
					}
				}
			}
		})
	}
}

// allowedWrite is AllowWrite's match: exact, or "*" within one path segment.
func allowedWrite(list []string, key string) bool {
	for _, e := range list {
		if ok, _ := path.Match(e, key); ok || e == key {
			return true
		}
	}
	return false
}

// TestAllowListsAreReads: what a Def may send besides GET is a login or a
// read, by name. Each entry here was checked against the app's API: widen a
// list only after checking the new entry the same way.
func TestAllowListsAreReads(t *testing.T) {
	login := []string{"POST /api/auth", "POST /api/tokens", "POST /api/v2/auth/login", "POST /api/auth/login",
		"POST /api/login", "POST /webapi/auth.cgi",
		"POST /api/v1/auth/login",                              // Booklore, BookOrbit
		"POST /api/Account/login",                              // Kavita
		"POST /api/accounts/token/",                            // Dispatcharr
		"POST /api/auth/authenticate",                          // Flood
		"POST /UI/Dashboard",                                   // Jackett's admin password form
		"POST /api/collections/users/auth-with-password",       // Beszel (PocketBase): a user who may only read
		"POST /api/collections/_superusers/auth-with-password", // Beszel (PocketBase)
		"POST /api/admins/auth-with-password",                  // Beszel before 0.9
		"POST /v1/watchers/login",                              // CrowdSec Local API
		"POST /api/v1/auth/login",                              // Duplicati
		"POST /api/login",                                      // Frigate
		"POST /cgi-bin/authLogin.cgi",                          // QNAP
		"POST /api/v2/login", "POST /*/api/v2/login",           // Omada 4, and 5–6 (controller ID)
		"POST /api/greader.php/accounts/ClientLogin",   // FreshRSS (Google Reader API)
		"POST /api/v1/users/login",                     // Homebox
		"POST /api/v1/session",                         // PhotoPrism (without an app password)
		"POST /security/user/authenticate",             // Wazuh's API
		"POST /auth/token",                             // Node-RED, asking for the scope "read"
		"POST /auth/simple/login",                      // LLDAP
		"POST /realms/*/protocol/openid-connect/token", // Keycloak (client credentials)
	}
	reads := []string{
		"POST /api/statusServer",              // pyLoad 0.4: its API names the call in the path
		"POST /t_*/downloadsV2/queryPackages", // JDownloader: the call is in the path, the body is encrypted
		"POST /api/template",                  // Home Assistant: renders a template, can't call a service
	}
	rpcReads := []string{
		"query",                       // GraphQL without a mutation (httpx checks the body)
		"web.update_ui", "auth.login", // Deluge
		"torrent-get", "session-get", // Transmission
		"status", "listgroups", // NZBGet
		"cmd status", "cmd login", // xTeVe
		"trigger.get",                // Zabbix
		"session.login",              // openmediavault: sign in
		"services.getStatus",         // openmediavault
		"smart.getListBg",            // openmediavault: starts the read-only SMART list job
		"exec.getOutput",             // openmediavault: that job's output
		"downloader.getDownloadList", // openmediavault downloader plugin
	}
	bodies := []string{
		"POST /plugins/httprpc/action.php mode=list",                                                           // ruTorrent: list torrents
		`POST /api/v2/cruddb {"data":{"collection":"StatisticsJSONDB","mode":"getById","docID":"statistics"}}`, // Tdarr
		"POST /unmanic/api/v2/pending/tasks {}",                                                                // Unmanic: the pending list
		"POST /api/v1/series/list {}",                                                                          // Komga 1.x search: all series
		"POST /api/v1/books/list {}",                                                                           // Komga 1.x search: all books
		"POST /v1.Backrest/GetSummaryDashboard {}",                                                             // Backrest (Connect RPC read)
		"POST /v2/getMonitors format=json&logs=1",                                                              // UptimeRobot v2 reads with POST
	}
	for _, b := range komodoReads {
		bodies = append(bodies, "POST /read "+b) // Komodo's read endpoint, Get…Summary
	}
	for _, r := range fritzReads {
		if !strings.HasPrefix(r[1], "Get") && !strings.HasPrefix(r[1], "X_AVM_DE_Get") {
			t.Errorf("FRITZ!Box action %s isn't a Get", r[1])
		}
		bodies = append(bodies, "POST "+fritzPath(r[0])+" "+fritzBody(r[0], r[1])) // TR-064 Get… reads
	}
	forms := []string{"POST /x?a=salt username ses", "POST /x?a=login username password ses", "POST /x?a=status ses",
		"POST /x?a=usage ses"} // UrBackup
	for _, d := range All() {
		for _, a := range d.AllowWrite {
			if !slices.Contains(login, a) && !slices.Contains(reads, a) {
				t.Errorf("%s allows %q: add it to this test only if it is a login or a read", d.Slug, a)
			}
		}
		for _, a := range d.AllowForm {
			if !slices.Contains(forms, a) {
				t.Errorf("%s allows the form %q: add it to this test only if it is a read", d.Slug, a)
			}
		}
		for _, a := range d.AllowBody {
			if !slices.Contains(bodies, a) {
				t.Errorf("%s allows the body %q: add it to this test only if it is a read", d.Slug, a)
			}
		}
		for _, a := range d.AllowRPC {
			parts := strings.SplitN(a, " ", 3)
			if len(parts) != 3 || parts[0] != http.MethodPost {
				t.Errorf("%s: AllowRPC entry %q isn't \"POST /path name\"", d.Slug, a)
				continue
			}
			name := parts[2]
			ok := strings.HasSuffix(name, " info") || strings.HasSuffix(name, " status") || name == "call session login" ||
				slices.Contains(rpcReads, name)
			if !ok {
				t.Errorf("%s: RPC %q doesn't look like a read: check it and widen this test only if it is", d.Slug, name)
			}
		}
	}
}

// TestGuardRefusesOtherCalls: a widget's client refuses what isn't in its
// allow-lists before it leaves the process.
func TestGuardRefusesOtherCalls(t *testing.T) {
	d, _ := Get("openwrt")
	rec := &recorder{f: fixture{Answers: map[string]json.RawMessage{}}}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	body := map[string]any{"jsonrpc": "2.0", "method": "call", "params": []any{owNoSession, "file", "write", map[string]any{}}}
	if _, _, err := c.PostJSON(ctx, "/ubus", body, nil); err == nil {
		t.Error("a ubus file write was sent")
	}
	if _, _, err := c.Do(ctx, http.MethodDelete, "/api/thing", nil, nil, false); err == nil {
		t.Error("a DELETE was sent")
	}
	if len(rec.seen) != 0 {
		t.Errorf("the server saw %d requests, want none", len(rec.seen))
	}
}

// TestCatalogIsSound checks every Def's own consistency.
func TestCatalogIsSound(t *testing.T) {
	for _, d := range All() {
		if err := d.check(); err != nil {
			t.Error(err)
		}
	}
}

// TestEveryWidgetHasAGuide: what you need, the steps, how to tell it's
// read-only, common failures (decision 0065).
func TestEveryWidgetHasAGuide(t *testing.T) {
	for _, d := range All() {
		g := d.Guide
		if g.Needs == "" || len(g.Steps) == 0 || g.ReadOnly == "" || len(g.Failures) == 0 {
			t.Errorf("%s: the guide needs Needs, Steps, ReadOnly and Failures", d.Slug)
		}
	}
}

// TestFixturesAreSynthetic: no address outside 10.0.0.0/8 or documentation
// ranges, no real-looking domain.
func TestFixturesAreSynthetic(t *testing.T) {
	err := filepath.WalkDir(fixtures, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, bad := range []string{"192.168.", "172.16.", ".com\"", ".net\"", ".lan\"", "@gmail"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s holds %q: fixtures use 10.0.0.0/8 and invented names", p, bad)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// portedThrough is the last widget milestone built (M35: all of them).
const portedThrough = 35

// TestUpstreamIsPorted: every Homepage widget due by now is in the catalog,
// and the list covers all 165 service widgets (decision 0065).
func TestUpstreamIsPorted(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(fixtures, "upstream.txt"))
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	services, infos := 0, 0
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if parts[0] == "info" { // an info widget (M36)
			infos++
			if len(parts) < 3 {
				t.Errorf("bad line %q", line)
				continue
			}
			switch {
			case parts[2] == "left-out" && len(parts) > 3:
			case parts[2] == "M36" && len(parts) == 4 && parts[3] == "page":
				if !slices.Contains(store.InfoKinds, parts[1]) {
					t.Errorf("info %s: the page doesn't draw it (store.InfoKinds)", parts[1])
				}
			case parts[2] == "M36" && len(parts) == 5 && parts[3] == "widget":
				d, ok := Get(parts[4])
				if !ok || !d.Info {
					t.Errorf("info %s: widget %s isn't in the catalog with Info set", parts[1], parts[4])
				}
				listed[parts[4]] = true
			default:
				t.Errorf("bad info line %q", line)
			}
			continue
		}
		if len(parts) < 2 {
			t.Errorf("bad line %q", line)
			continue
		}
		name, what := parts[0], parts[1]
		listed[name] = true
		switch {
		case what == "status" || what == "left-out":
			if len(parts) < 3 {
				t.Errorf("%s: say why", name)
			}
		case strings.HasPrefix(what, "M"):
			services++
			var m int
			if _, err := fmt.Sscanf(what, "M%d", &m); err != nil {
				t.Errorf("%s: milestone %q", name, what)
			}
			if _, ok := Get(name); m <= portedThrough && !ok {
				t.Errorf("%s is due in %s but isn't ported", name, what)
			}
		default:
			t.Errorf("%s: %q isn't a milestone, status or left-out", name, what)
		}
	}
	if services != 165 {
		t.Errorf("%d service widgets listed, Homepage %s has 165", services, HomepageRef)
	}
	if infos != 14 {
		t.Errorf("%d info widgets listed, Homepage %s has 14", infos, HomepageRef)
	}
	for _, d := range All() {
		if !listed[d.Slug] && !d.Own {
			t.Errorf("%s is in the catalog but not in upstream.txt", d.Slug)
		}
	}
}

// TestWidgetsDocIsCurrent: docs/widgets.md is what `make widgets-doc` writes.
func TestWidgetsDocIsCurrent(t *testing.T) {
	b, err := os.ReadFile("../../docs/widgets.md")
	if err != nil || string(b) != Markdown() {
		t.Error("docs/widgets.md is out of date: run make widgets-doc")
	}
}
