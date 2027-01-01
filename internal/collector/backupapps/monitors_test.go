package backupapps

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/config"
)

func TestParseZerobyte(t *testing.T) {
	b := parsed(t, KindZerobyte, ParseZerobyte, FileZerobyte)
	check(t, b, []string{
		"documents|ok|12-09T03:05|12-09T03:05|0 3 * * *|",
		"documents → offsite|failed|12-09T03:06|-|after each backup|connection refused",
		"photos|failed|12-09T03:05|12-08T21:00|0 */6 * * *|no such directory",
		"archive|running|12-01T02:00|12-01T02:00|0 2 1 * *|",
		"old laptop||-|-|0 4 * * 0|",
	}, "documents, documents → offsite, photos, archive")
	if b.Jobs[4].Enabled || b.Jobs[4].NextRun != nil {
		t.Error("old laptop is off")
	}
	// A monthly backup may get as old as its schedule says.
	if c := b.Copies[3]; c.Name != "archive" || c.MaxAgeMin < 31*24*60 {
		t.Errorf("archive = %+v", c)
	}
}

func TestParseHealthchecks(t *testing.T) {
	b := parsed(t, KindHealthchecks, ParseHealthchecks, FileHealthchecks)
	check(t, b, []string{
		"nas offsite|ok|12-09T03:05|12-09T03:05|every 30 days|",
		"db dump|ok|12-08T03:00|12-08T03:00|0 3 * * *|",
		"photos|failed|12-09T02:00|-|every day|the job said it failed",
		"mail|failed|12-08T03:00|12-07T02:00|every day|it didn't call in time",
		"unnamed check||-|-|every day|",
		"old laptop||-|-|every day|",
	}, "nas offsite, db dump, photos, mail, unnamed check")
	if b.Copies[0].MaxAgeMin != 30*24*60+60 || b.Copies[1].MaxAgeMin < 300*24*60 || b.Jobs[1].NextRun != nil {
		t.Errorf("ages: %d, %d; a running job's next run: %v", b.Copies[0].MaxAgeMin, b.Copies[1].MaxAgeMin, b.Jobs[1].NextRun)
	}
}

// Both over HTTP: only GET, the key in its header, and nothing secret kept.
func TestFetchMonitors(t *testing.T) {
	answers := map[string]string{
		"/api/v1/backups": `[{"shortId":"a/1","name":"docs","enabled":true,"cronExpression":"0 3 * * *","lastBackupAt":1796785502000,"lastBackupStatus":"error",
			"lastBackupError":"s3://KEYID:SECRET@host/x failed","nextBackupAt":null,"volume":{"config":{"backend":"smb","password":"SECRET"}},
			"repository":{"shortId":"r1","name":"s3","config":{"secretAccessKey":"SECRET"}},"mirrors":[{"repositoryId":"r2","name":"b"},{"repositoryId":"r3","name":"c"}]}]`,
		"/api/v1/backups/a%2F1/mirrors": `[{"repositoryId":"r2","enabled":true,"lastSyncTask":{"status":"failed","error":"x","finishedAt":1796785600000},"repository":{"config":{"p":"SECRET"}}},
			{"repositoryId":"r3","enabled":true,"lastCopyStatus":"success"}]`,
		"/api/v1/repositories/r1/snapshots?backupId=a%2F1": `[{"time":1796763600000},{"time":1796700000000}]`,
		"/api/v3/checks/?tag=backup+nas":                   `{"checks":[{"unique_key":"k1","name":"mail","status":"down","last_ping":"2026-12-07T02:00:00+00:00","timeout":86400,"badge_url":"SECRET"}]}`,
		"/api/v3/checks/k1/flips/?seconds=31536000":        `{"flips":[{"timestamp":"2026-12-01T00:00:00+00:00","up":0},{"timestamp":"2026-12-08T03:00:20+00:00","up":0},{"timestamp":"2026-12-02T00:00:00+00:00","up":1}]}`,
		"/api/v3/checks/?tag=none":                         `{"checks":[]}`,
		"/api/v3/checks/":                                  `{"checks":[{"name":"mail","status":"up","ping_url":"SECRET"}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.URL.RequestURI()]
		if !ok || r.Method != "GET" {
			t.Errorf("unexpected call: %s %s", r.Method, r.URL.RequestURI())
		}
		if r.Header.Get("X-Api-Key") != "key" {
			w.WriteHeader(401)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	common := config.Common{Name: "bk", Enabled: true, URL: srv.URL + "/"}
	zb := func(key string) (*Collector, error) {
		return NewZerobyte(config.Zerobyte{Common: common, APIKey: key}, nil)
	}
	hc := func(key, tag string) (*Collector, error) {
		return NewHealthchecks(config.Healthchecks{Common: common, APIKey: key, Tag: tag}, nil)
	}
	run := func(c *Collector, err error) (string, string, error) {
		if err != nil {
			t.Fatal(err)
		}
		raw, err := c.Fetch(context.Background())
		if err != nil {
			return "", "", err
		}
		kept := ""
		for _, b := range raw {
			kept += string(b)
		}
		s, err := c.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		var jobs []string
		for _, j := range s.Backups[0].Jobs {
			jobs = append(jobs, line(j))
		}
		return strings.Join(jobs, "\n"), kept, nil
	}
	for want, c := range map[string]func() (*Collector, error){
		"docs|failed|12-09T03:05|12-08T21:00|0 3 * * *|s3://host/x failed\ndocs → b|failed|12-09T03:06|-|after each backup|x": func() (*Collector, error) { return zb("key") },
		"mail|failed|12-08T03:00|12-07T02:00|every day|it didn't call in time":                                                func() (*Collector, error) { return hc("key", "backup nas") },
	} {
		got, kept, err := run(c())
		if err != nil || got != want {
			t.Errorf("%v\n got %s\nwant %s", err, got, want)
		}
		if strings.Contains(kept, "SECRET") || strings.Contains(kept, "KEYID") {
			t.Errorf("a secret is kept: %s", kept)
		}
	}
	for want, c := range map[string]func() (*Collector, error){
		"401":        func() (*Collector, error) { return zb("wrong") },
		"HTTP 401":   func() (*Collector, error) { return hc("wrong", "") },
		"read-only":  func() (*Collector, error) { return hc("key", "") },
		`tag "none"`: func() (*Collector, error) { return hc("key", "none") },
	} {
		if _, _, err := run(c()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
