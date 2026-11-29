package proxmox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const logFixtures = "../../../testdata/proxmox/synthetic-logs"

func TestParseLogs(t *testing.T) {
	raw, err := collector.ReadRaw(logFixtures)
	if err != nil {
		t.Fatal(err)
	}
	es, err := ParseLogs(raw, time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	by := map[string][]model.LogEntry{}
	for _, e := range es {
		by[e.Action] = append(by[e.Action], e)
		if e.Key == "" {
			t.Errorf("no key: %+v", e)
		}
	}
	check := func(action string, n int) []model.LogEntry {
		t.Helper()
		if len(by[action]) != n {
			t.Fatalf("%s: %d entries, want %d (%v)", action, len(by[action]), n, by[action])
		}
		return by[action]
	}
	sh := check("shell", 1)[0]
	if sh.Category != model.LogAccess || sh.Actor != "root@pam" || sh.Host != "pve-01" || sh.Outcome != model.OutcomeSuccess {
		t.Errorf("web shell: %+v", sh)
	}
	con := check("console", 1)[0]
	if con.GuestID != "101" || !strings.HasSuffix(con.Message, "(running)") || con.Outcome != "" {
		t.Errorf("running console: %+v", con)
	}
	tasks := check("task", 5) // qmstart, vzdump, vzstop, aptupdate, unknown type
	msgs := map[string]model.LogEntry{}
	for _, e := range tasks {
		msgs[e.Message] = e
	}
	if e, ok := msgs["Started VM 101"]; !ok || e.Category != model.LogTask || e.Attrs["duration_s"] != int64(4) {
		t.Errorf("qmstart: %+v (have %v)", e, msgs)
	}
	if e := msgs["Backed up — warnings: 1"]; e.Severity != model.SevWarning {
		t.Errorf("vzdump with warnings: %+v", e)
	}
	if e := msgs["Stopped container 105 — failed: command 'lxc-stop -n 105' failed: exit code 1"]; e.Severity != model.SevError || e.Outcome != model.OutcomeFailure {
		t.Errorf("failed vzstop: %+v", e)
	}
	if e := msgs["Updated the package lists"]; e.Category != model.LogSystem {
		t.Errorf("aptupdate: %+v", e)
	}
	if _, ok := msgs["Task frobnicate (7)"]; !ok {
		t.Errorf("unknown task type not shown: %v", msgs)
	}

	// Journal: cursors, CRON and PAM session lines and task lines are left out.
	ssh := check("ssh_login", 1)[0]
	if ssh.Actor != "root" || ssh.Remote != "10.0.0.50" || ssh.Host != "pve-01" || ssh.App != "sshd-session" ||
		!ssh.TS.Equal(time.Date(2026, 11, 22, 14, 15, 2, 0, time.UTC)) {
		t.Errorf("ssh login: %+v", ssh)
	}
	if a := check("ssh_aborted", 1)[0]; a.Actor != "root" || a.Remote != "10.0.0.66" {
		t.Errorf("ssh aborted: %+v", a)
	}
	if o := check("ssh_logout", 1)[0]; o.Remote != "10.0.0.50" {
		t.Errorf("ssh logout: %+v", o)
	}
	check("login", 0) // PVE ticket renewals are dropped
	if f := check("ssh_failed", 1)[0]; f.Actor != "admin" || f.Remote != "10.0.0.66" || f.Outcome != model.OutcomeFailure {
		t.Errorf("ssh failure: %+v", f)
	}
	if f := check("login_failed", 1)[0]; f.Category != model.LogLogin || f.Actor != "root@pam" || f.Remote != "::ffff:10.0.0.66" {
		t.Errorf("web login failure: %+v", f)
	}
	check("port_down", 1)
	if up := check("port_up", 1)[0]; up.Subject != "eno1" || up.Attrs["speed"] != "1000 Mbps" {
		t.Errorf("link up: %+v", up)
	}
	if s := check("sudo", 1)[0]; s.Actor != "alice" || s.Subject != "/usr/bin/apt upgrade" {
		t.Errorf("sudo: %+v", s)
	}
	if len(es) != 15 { // 7 tasks + 8 journal lines; the other 9 journal lines are routine
		t.Errorf("%d entries, want 15", len(es))
	}
}

// The journal needs Sys.Syslog: without it the read still succeeds, with a note.
func TestFetchLogsWithoutSyslog(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s: only GET allowed", r.Method, r.URL.Path)
		}
		switch {
		case r.URL.Path == "/api2/json/cluster/tasks":
			_, _ = w.Write([]byte(`{"data":[{"upid":"UPID:n1:1:1:1:qmstart:100:root@pam:","node":"n1","type":"qmstart","id":"100","user":"root@pam","status":"OK","starttime":1795398000}]}`))
		case r.URL.Path == "/api2/json/nodes":
			_, _ = w.Write([]byte(`{"data":[{"node":"n1","status":"online"},{"node":"n2","status":"offline"}]}`))
		case strings.HasSuffix(r.URL.Path, "/time"):
			_, _ = w.Write([]byte(`{"data":{"timezone":"UTC"}}`))
		case strings.HasSuffix(r.URL.Path, "/journal"):
			// PVE answers an empty body to since + lastentries together.
			if r.URL.Query().Get("since") == "" || r.URL.Query().Get("lastentries") != "" {
				t.Errorf("journal query: %s", r.URL.RawQuery)
			}
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"data":null,"message":"Permission check failed (/nodes/n1, Sys.Syslog)\n"}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, err := New(config.Proxmox{Common: config.Common{Name: "p", URL: srv.URL, Insecure: true}, TokenID: "u@pve!t", TokenSecret: "s"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.FetchLogs(context.Background(), time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw["_missing.txt"]), "Sys.Syslog") {
		t.Errorf("no note about Sys.Syslog: %q", raw["_missing.txt"])
	}
	es, err := c.ParseLogs(raw)
	if err != nil || len(es) != 1 {
		t.Fatalf("entries %v, err %v", es, err)
	}
}

// PVE 9.2 answers an empty body when there's nothing new: no entries, no error.
func TestParseLogsEmptyJournal(t *testing.T) {
	es, err := ParseLogs(collector.Raw{JournalFile("n1"): nil, JournalFile("n2"): []byte(" \n")}, time.Now())
	if err != nil || len(es) != 0 {
		t.Fatalf("entries %v, err %v", es, err)
	}
}

// Without /nodes/<n>/time (the token can't read it), the zone comes from the
// journal's closing cursor: its t= is the last line's moment in UTC.
func TestJournalLocationFromCursor(t *testing.T) {
	at := time.Date(2026, 11, 22, 19, 47, 4, 0, time.UTC) // 11:47:04 at UTC−8
	lines := []string{
		"s=1;i=1;b=1;m=1;t=1;x=1",
		"Nov 22 11:47:04 pve-01 sshd-session[1]: Accepted password for root from 10.0.0.50 port 1 ssh2",
		"s=1;i=2;b=1;m=2;t=" + strconv.FormatInt(at.UnixMicro()+123456, 16) + ";x=2",
	}
	loc := journalLocation(collector.Raw{}, "pve-01", lines, at)
	if _, off := at.In(loc).Zone(); off != -8*3600 {
		t.Fatalf("offset %d s, want −8 h", off)
	}
	raw := collector.Raw{JournalFile("pve-01"): []byte(`{"data":["` + strings.Join(lines, `","`) + `"]}`)}
	es, err := ParseLogs(raw, at)
	if err != nil || len(es) != 1 || !es[0].TS.Equal(at) {
		t.Fatalf("entries %+v, err %v", es, err)
	}
}
