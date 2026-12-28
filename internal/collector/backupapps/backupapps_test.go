package backupapps

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func parsed(t *testing.T, kind string, parse collector.ParseFunc, files ...string) *model.BackupInfo {
	t.Helper()
	raw := collector.Raw{}
	for _, f := range files {
		b, err := os.ReadFile("../../../testdata/backupapps/" + kind + "/" + f)
		if err != nil {
			t.Fatal(err)
		}
		raw[f] = b
	}
	s, err := parse("bk", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Backups) != 1 || s.Backups[0].Kind != kind || s.Backups[0].Source != "bk" {
		t.Fatalf("report: %+v", s.Backups)
	}
	return &s.Backups[0]
}

// line is a job in a word: status, last run, last good run, reason.
func line(j model.BackupJob) string {
	at := func(b bool, s string) string {
		if b {
			return s
		}
		return "-"
	}
	run, good := "", ""
	if j.LastRun != nil {
		run = j.LastRun.Format("01-02T15:04")
	}
	if j.LastSuccess != nil {
		good = j.LastSuccess.Format("01-02T15:04")
	}
	return strings.Join([]string{j.Name, j.LastStatus, at(run != "", run), at(good != "", good), j.Schedule, j.LastError}, "|")
}

func check(t *testing.T, b *model.BackupInfo, jobs []string, protect string) {
	t.Helper()
	if len(b.Jobs) != len(jobs) {
		t.Fatalf("jobs: %d, want %d", len(b.Jobs), len(jobs))
	}
	for i, want := range jobs {
		if got := line(b.Jobs[i]); got != want {
			t.Errorf("job %d = %s\n      want %s", i, got, want)
		}
	}
	var names []string
	for _, p := range b.Protect {
		names = append(names, p.Name)
		if !p.Covered {
			t.Errorf("%s isn't covered", p.Name)
		}
	}
	if got := strings.Join(names, ", "); got != protect {
		t.Errorf("should have a copy: %s\n              want: %s", got, protect)
	}
}

func TestParseDuplicati(t *testing.T) {
	b := parsed(t, KindDuplicati, ParseDuplicati, FileDuplicati, FileDuplicatiNotes)
	check(t, b, []string{
		"Photos|ok|12-09T03:05|12-09T03:05|every day|",
		"Docs|warning|12-09T02:01|12-09T02:01|every 6 hours|Errors affected 2 file(s).",
		"Mail|failed|12-08T04:00|12-01T04:03|every week|The folder /mnt/usb/mail does not exist",
		"Old laptop|ok|03-01T04:03|03-01T04:03|every week|",
		"By hand||-|-||",
	}, "Photos, Docs, Mail")
	if b.Jobs[3].Enabled || !b.Jobs[0].Enabled {
		t.Error("only Old laptop is off")
	}
	if c := b.Copies[0]; c.Size != 52428800000 || c.Count != 31 || c.Dest != "b2://photos-bucket/nas" || c.Job != "1" {
		t.Errorf("copy = %+v", c)
	}
}

func TestParseKopia(t *testing.T) {
	b := parsed(t, KindKopia, ParseKopia, FileKopia)
	check(t, b, []string{
		"nas-01: /srv/photos|ok|12-09T03:12|12-09T03:12|every day|",
		"nas-01: /srv/docs|warning|12-09T04:31|12-09T04:31|04:30|3 files could not be read",
		"web-01: /srv/www|ok|12-08T22:01|12-08T22:01|from its own machine|",
		"nas-01: /srv/new||-|-|by hand|",
	}, "nas-01: /srv/photos, nas-01: /srv/docs, web-01: /srv/www")
}

func TestParseBackrest(t *testing.T) {
	b := parsed(t, KindBackrest, ParseBackrest, FileBackrest)
	check(t, b, []string{
		"photos|ok|12-09T03:01|12-09T03:01||",
		"docs|failed|12-08T20:00|12-07T20:00||open the plan in Backrest to see why",
		"by-hand||-|-||",
	}, "photos, docs")
	if b.Jobs[2].NextRun != nil {
		t.Error("a plan nothing starts has no next run")
	}
}

func TestParseUrBackup(t *testing.T) {
	b := parsed(t, KindUrBackup, ParseUrBackup, FileUrBackup)
	var got []string
	for _, j := range b.Jobs {
		got = append(got, j.Name+" "+j.LastStatus+" "+j.LastError)
	}
	want := []string{"pc-01: files ok ", "pc-01: image ok ",
		"pc-02: files warning older than UrBackup's own schedule allows", "pc-02: image warning older than UrBackup's own schedule allows",
		"nas-01: files warning 2 files could not be backed up", "pc-03: files  "}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("jobs:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, err := ParseUrBackup("bk", collector.Raw{FileUrBackup: []byte(`{"error":1}`)}); err == nil || !strings.Contains(err.Error(), "right") {
		t.Errorf("without the right: %v", err)
	}
}

// Every program over HTTP: only its own calls arrive, and no secret of a job
// is kept.
func TestFetch(t *testing.T) {
	file := func(kind, f string) string {
		b, err := os.ReadFile("../../../testdata/backupapps/" + kind + "/" + f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	hash, _ := UrBackupHash("s4lt", "r4nd", "pw", 1000)
	secretJob := `[{"Backup":{"ID":"1","Name":"Photos","TargetURL":"s3://bucket/x?auth-username=KEYID&auth-password=SECRETKEY",
		"Settings":[{"Name":"passphrase","Value":"PASSPHRASE"}],
		"Metadata":{"LastErrorDate":"20261208T040001Z","LastErrorMessage":"Failed: ftp://me:SECRETKEY@10.0.0.9/x?k=SECRETKEY refused"}},"Schedule":null}]`
	answers := map[string]func(r *http.Request, body string) (int, string){
		"POST /api/v1/auth/login": func(_ *http.Request, body string) (int, string) {
			if !strings.Contains(body, `"Password":"pw"`) {
				return 401, "{}"
			}
			return 200, `{"AccessToken":"tok"}`
		},
		"GET /api/v1/backups": func(r *http.Request, _ string) (int, string) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				return 401, "{}"
			}
			return 200, secretJob
		},
		"GET /api/v1/notifications": func(*http.Request, string) (int, string) { return 500, "" },
		"GET /api/v1/sources": func(r *http.Request, _ string) (int, string) {
			if u, p, _ := r.BasicAuth(); u != "me" || p != "pw" {
				return 401, "{}"
			}
			if c, err := r.Cookie("Kopia-Session-Cookie"); err != nil || c.Value != "s1" || r.Header.Get("X-Kopia-Csrf-Token") != "t0k" {
				return 401, "Invalid or missing CSRF token."
			}
			return 200, file(KindKopia, FileKopia)
		},
		"GET /": func(r *http.Request, _ string) (int, string) {
			if u, p, _ := r.BasicAuth(); u != "me" || p != "pw" {
				return 401, "Access denied."
			}
			return 200, `<html><head><title>KopiaUI</title><meta name="kopia-csrf-token" content="t0k" /></head></html>`
		},
		"POST /v1.Backrest/GetSummaryDashboard": func(*http.Request, string) (int, string) { return 200, file(KindBackrest, FileBackrest) },
		"POST /x?a=salt": func(*http.Request, string) (int, string) {
			return 200, `{"salt":"s4lt","rnd":"r4nd","pbkdf2_rounds":1000,"ses":"s1"}`
		},
		"POST /x?a=login": func(_ *http.Request, body string) (int, string) {
			if !strings.Contains(body, hash) {
				return 200, `{"success":false}`
			}
			return 200, `{"success":true,"session":"s2"}`
		},
		"POST /x?a=status": func(_ *http.Request, body string) (int, string) {
			if body != "ses=s2" {
				return 200, `{"error":1}`
			}
			return 200, file(KindUrBackup, FileUrBackup)
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f, ok := answers[r.Method+" "+r.URL.RequestURI()]
		if !ok {
			t.Errorf("unexpected call: %s %s", r.Method, r.URL)
			w.WriteHeader(404)
			return
		}
		code, body := f(r, string(b))
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "Kopia-Session-Cookie", Value: "s1", Path: "/"})
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	entry := func(pass string) config.BackupApp {
		return config.BackupApp{Common: config.Common{Name: "bk", Enabled: true, URL: srv.URL + "/"}, Username: "me", Password: pass}
	}
	for _, x := range []struct {
		kind  string
		build func(config.BackupApp) (*Collector, error)
		jobs  int
	}{
		{KindDuplicati, func(c config.BackupApp) (*Collector, error) { return NewDuplicati(c, nil) }, 1},
		{KindKopia, func(c config.BackupApp) (*Collector, error) { return NewKopia(c, nil) }, 4},
		{KindBackrest, func(c config.BackupApp) (*Collector, error) { return NewBackrest(c, nil) }, 3},
		{KindUrBackup, func(c config.BackupApp) (*Collector, error) { return NewUrBackup(c, nil) }, 6},
	} {
		c, err := x.build(entry("pw"))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := c.Fetch(context.Background())
		if err != nil {
			t.Errorf("%s: %v", x.kind, err)
			continue
		}
		all, _ := json.Marshal(raw)
		for f, b := range raw {
			if s := string(b); strings.Contains(s, "SECRETKEY") || strings.Contains(s, "KEYID") || strings.Contains(s, "PASSPHRASE") {
				t.Errorf("%s keeps a secret in %s: %s", x.kind, f, s)
			}
		}
		s, err := c.Parse(raw)
		if err != nil || len(s.Backups) != 1 || len(s.Backups[0].Jobs) != x.jobs {
			t.Errorf("%s: %v, %s", x.kind, err, all)
		}
		// Between two health reads nothing is asked and nothing reported.
		quiet, err := c.Collect(collector.WithHealth(context.Background(), func(string) bool { return false }))
		if err != nil || len(quiet.Backups) != 0 {
			t.Errorf("%s between reads: %v, %v", x.kind, err, quiet)
		}
		if bad, _ := x.build(entry("wrong")); x.kind != KindBackrest {
			if _, err := bad.Fetch(context.Background()); err == nil {
				t.Errorf("%s takes a wrong password", x.kind)
			}
		}
	}
}

// A Kopia server without its web page (--no-ui, --disable-csrf-token-checks) is read as before.
func TestKopiaWithoutItsPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/sources" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"sources":[]}`)
	}))
	defer srv.Close()
	c, err := NewKopia(config.BackupApp{Common: config.Common{Name: "bk", Enabled: true, URL: srv.URL}, Username: "me", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(context.Background()); err != nil {
		t.Error(err)
	}
}
