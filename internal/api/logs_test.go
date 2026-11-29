package api

import (
	"context"
	"encoding/csv"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

type auditSink struct {
	mu sync.Mutex
	es []model.LogEntry
}

func (a *auditSink) record(e model.LogEntry) { a.mu.Lock(); a.es = append(a.es, e); a.mu.Unlock() }
func (a *auditSink) all() []model.LogEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]model.LogEntry(nil), a.es...)
}

// Sign-ins (failed and good), sign-outs and writes are recorded, with who and
// from where; request bodies never are.
func TestAuditTrail(t *testing.T) {
	st, next := labStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	var sink auditSink
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash}, Audit: sink.record})
	c := jarClient(t)
	do(t, c, "POST", srv.URL+"/api/login", `{"password":"wrong secret"}`, "User-Agent", "test-agent")
	do(t, c, "POST", srv.URL+"/api/login", `{"password":"correct horse"}`)
	do(t, c, "GET", srv.URL+"/api/topology", "")
	id := next.Devices[0].ID
	do(t, c, "PUT", srv.URL+"/api/layout", `{"positions":[{"device_id":"`+id+`","x":1,"y":2}]}`)
	do(t, c, "PUT", srv.URL+"/api/racks/999", `{"name":"x","units":42}`)
	do(t, c, "POST", srv.URL+"/api/sources/test", `{"kind":"unifi","password":"hunter2"}`)
	do(t, c, "POST", srv.URL+"/api/nope", `{}`)
	do(t, c, "POST", srv.URL+"/api/logout", "{}")

	es := sink.all()
	var got []string
	for _, e := range es {
		got = append(got, e.Action+"|"+e.Outcome+"|"+e.Message)
		if strings.Contains(e.Message, "hunter2") || strings.Contains(e.Message, "wrong secret") || strings.Contains(e.Message, "correct horse") {
			t.Errorf("a secret reached the log: %+v", e)
		}
		for _, v := range e.Attrs {
			if s, ok := v.(string); ok && (strings.Contains(s, "hunter2") || strings.Contains(s, "horse")) {
				t.Errorf("a secret reached the log: %+v", e)
			}
		}
		if e.Origin != model.OriginRackward || e.Remote != "127.0.0.1" {
			t.Errorf("origin/remote: %+v", e)
		}
	}
	want := []string{
		"login_failed|failure|Sign-in failed: wrong username or password",
		"login|success|Signed in",
		"api_put|success|Rearranged the map",
		"api_put|failure|Changed rack 999 — refused (404)",
		"api_post|failure|Tested a source — refused (503)",
		"logout|success|Signed out",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit trail:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if es[0].Attrs["user_agent"] != "test-agent" || es[0].Severity != model.SevWarning || es[0].Category != model.LogLogin {
		t.Errorf("failed sign-in: %+v", es[0])
	}
	if es[2].Actor != "admin" || es[2].Category != model.LogConfig {
		t.Errorf("write: %+v", es[2])
	}
}

func TestProxySignInRecordedOnce(t *testing.T) {
	st, _ := labStore(t)
	var sink auditSink
	srv := apiServer(t, Deps{Data: st, Audit: sink.record, Auth: AuthConfig{Mode: AuthProxy, ProxyHeader: "Remote-User",
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}})
	for range 3 {
		do(t, nil, "GET", srv.URL+"/api/topology", "", "Remote-User", "alice", "X-Forwarded-For", "10.0.0.50, 127.0.0.1")
	}
	es := sink.all()
	if len(es) != 1 || es[0].Actor != "alice" || es[0].Remote != "10.0.0.50" || es[0].Action != "login" {
		t.Errorf("proxy sign-ins: %+v", es)
	}
}

func TestLogEndpoints(t *testing.T) {
	st, next := labStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	dev := next.Devices[0]
	var es []model.LogEntry
	for i := range 5 {
		es = append(es, model.LogEntry{TS: now.Add(-time.Duration(i) * time.Minute), Origin: "syslog", Source: "10.0.0.7",
			Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Remote: "10.0.0.66", Actor: "root", DeviceID: dev.ID, Message: "Failed password for root"})
	}
	es = append(es, model.LogEntry{TS: now.Add(-2 * time.Hour), Origin: "rackward", Category: model.LogConfig,
		Severity: model.SevInfo, Message: "=HYPERLINK(\"x\")", Actor: "admin"})
	if _, err := st.SaveLogs(ctx, es); err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Logs: st, Auth: AuthConfig{Mode: AuthNone},
		LogSetup: func(context.Context) LogSetup {
			var s LogSetup
			s.Syslog.On, s.Syslog.Listen, s.Syslog.Port = true, ":5514", 5514
			return s
		}})

	_, body := do(t, nil, "GET", srv.URL+"/api/logs?range=24h&category=access&limit=2", "")
	page := decode[struct {
		Entries []LogEntryDTO `json:"entries"`
		Next    string        `json:"next"`
	}](t, body)
	if len(page.Entries) != 2 || page.Next == "" || page.Entries[0].DeviceName == "" {
		t.Fatalf("page 1: %s", body)
	}
	seen := len(page.Entries)
	for page.Next != "" {
		_, body = do(t, nil, "GET", srv.URL+"/api/logs?range=24h&category=access&limit=2&before="+page.Next, "")
		page = decode[struct {
			Entries []LogEntryDTO `json:"entries"`
			Next    string        `json:"next"`
		}](t, body)
		seen += len(page.Entries)
	}
	if seen != 5 {
		t.Errorf("paged through %d of 5", seen)
	}
	for q, code := range map[string]int{"category=nope": 400, "severity=loud": 400, "range=2y": 400, "outcome=maybe": 400,
		"before=garbage": 400, "limit=5000": 400, "from=1&to=0": 400, "q=" + strings.Repeat("x", 201): 400, "severity=warning": 200} {
		if resp, b := do(t, nil, "GET", srv.URL+"/api/logs?"+q, ""); resp.StatusCode != code {
			t.Errorf("%s: %d %s", q, resp.StatusCode, b)
		}
	}

	_, body = do(t, nil, "GET", srv.URL+"/api/logs/summary?range=6h", "")
	sum := decode[struct {
		Summary store.LogSummary `json:"summary"`
	}](t, body)
	if sum.Summary.Total != 6 || sum.Summary.Categories["access"] != 5 || sum.Summary.Failures != 5 ||
		len(sum.Summary.FailedLogins) != 1 || sum.Summary.BucketSec != 300 || len(sum.Summary.Buckets) < 72 {
		t.Errorf("summary: %+v", sum.Summary)
	}

	resp, body := do(t, nil, "GET", srv.URL+"/api/logs/export?range=24h&format=csv", "")
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") {
		t.Errorf("export headers: %v", resp.Header)
	}
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(rows) != 7 || rows[0][0] != "time" {
		t.Fatalf("csv: %v %q", err, body)
	}
	if !strings.HasPrefix(rows[6][12], "'=") {
		t.Errorf("formula not neutralised: %q", rows[6][12])
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/logs/export?format=xml", ""); resp.StatusCode != 400 {
		t.Errorf("xml export: %d", resp.StatusCode)
	}
	if _, body := do(t, nil, "GET", srv.URL+"/api/logs/export?format=json&category=config", ""); !strings.Contains(body, "HYPERLINK") {
		t.Errorf("json export: %s", body)
	}

	_, body = do(t, nil, "GET", srv.URL+"/api/logs/setup", "")
	setup := decode[struct {
		Setup   LogSetup `json:"setup"`
		Senders []struct {
			Addr       string `json:"addr"`
			Count      int    `json:"count"`
			DeviceName string `json:"device_name"`
		} `json:"senders"`
	}](t, body)
	if !setup.Setup.Syslog.On || setup.Setup.Syslog.Port != 5514 || len(setup.Senders) != 1 || setup.Senders[0].Count != 5 ||
		setup.Senders[0].DeviceName == "" {
		t.Errorf("setup: %s", body)
	}

	all, _ := st.Logs(ctx, store.LogQuery{})
	if resp, body := do(t, nil, "GET", srv.URL+"/api/logs/"+strconv.FormatInt(all[0].ID, 10), ""); resp.StatusCode != 200 || !strings.Contains(body, `"device_name"`) {
		t.Errorf("by id: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/logs/999999", ""); resp.StatusCode != 404 {
		t.Errorf("missing id: %d", resp.StatusCode)
	}
}

func TestLogsNeedLogin(t *testing.T) {
	st, _ := labStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("x"), bcrypt.MinCost)
	srv := apiServer(t, Deps{Data: st, Logs: st, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash}})
	for _, p := range []string{"/api/logs", "/api/logs/summary", "/api/logs/export", "/api/logs/setup", "/api/logs/1"} {
		if resp, _ := do(t, nil, "GET", srv.URL+p, ""); resp.StatusCode != 401 {
			t.Errorf("%s without login: %d", p, resp.StatusCode)
		}
	}
}
