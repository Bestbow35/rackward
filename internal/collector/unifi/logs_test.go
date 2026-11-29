package unifi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParseLogs(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/unifi/synthetic-logs")
	if err != nil {
		t.Fatal(err)
	}
	c := &Collector{cfg: config.UniFi{Username: "rackward"}}
	es, err := c.ParseLogs(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 9 { // 10 unique, less Rackward's own sign-in
		t.Fatalf("%d entries, want 9", len(es))
	}
	by := map[string]model.LogEntry{}
	for _, e := range es {
		by[e.Key[len(e.Key)-2:]] = e
	}
	if e := by["01"]; e.Category != model.LogLogin || e.Actor != "Jamie Admin" || e.Remote != "10.0.0.50" ||
		e.Message != "Jamie Admin accessed UniFi Network using the web. Source IP: 10.0.0.50" || e.Attrs["platform"] != "web" ||
		e.Host != "gw-01" || e.Severity != model.SevInfo {
		t.Errorf("admin access: %+v", e)
	}
	if e := by["02"]; e.Category != model.LogConfig || e.Subject != "Guest WLAN" || e.Message != "Jamie Admin made 2 changes to Guest WLAN settings. Source IP: 10.0.0.50" {
		t.Errorf("config change: %+v", e)
	}
	if e := by["03"]; e.Category != model.LogClient || e.Host != "phone-01" || e.HostIP != "10.0.0.101" || e.Subject != "home" {
		t.Errorf("client roamed: %+v", e)
	}
	if e := by["04"]; e.Attrs["switch_port"] != "sw-core-01 Port 5" || !strings.Contains(e.Message, "Link Speed: GbE") {
		t.Errorf("wired client: %+v", e)
	}
	if e := by["05"]; e.Category != model.LogSecurity || e.Remote != "10.0.0.103" || e.Subject != "10.9.9.9" || e.Severity != model.SevNotice {
		t.Errorf("firewall: %+v", e)
	}
	if e := by["06"]; e.Category != model.LogAccess || e.Actor != "laptop-01" || e.Remote != "10.200.0.5" {
		t.Errorf("vpn: %+v", e)
	}
	if e := by["07"]; e.Category != model.LogPort || e.Subject != "sw-core-01 Port 9" || e.Severity != model.SevWarning || e.Host != "sw-core-01" {
		t.Errorf("stp flap: %+v", e)
	}
	if e := by["08"]; e.Category != model.LogNetwork || e.Severity != model.SevError || e.Message != "Internet connection WAN1 Example ISP on port 9 is down." {
		t.Errorf("wan down: %+v", e)
	}
	if e := by["10"]; e.Category != model.LogDevice || e.Host != "ap-hall" || e.HostIP != "10.0.0.21" {
		t.Errorf("device offline: %+v", e)
	}
	if !by["01"].TS.Equal(time.UnixMilli(1795394660002).UTC()) {
		t.Errorf("ts: %v", by["01"].TS)
	}
}

// The system log is the one POST the collector may send besides login and
// logout, and it uses its own session (cookie jar).
func TestFetchLogsPostOnlyToSystemLog(t *testing.T) {
	var pages []int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "TOKEN", Value: "t"})
			w.Header().Set("X-Csrf-Token", "c")
		case "POST /api/auth/logout":
		case "POST /proxy/network/v2/api/site/default/system-log/all":
			if r.Header.Get("X-Csrf-Token") != "c" {
				t.Error("no CSRF token")
			}
			b, _ := io.ReadAll(r.Body)
			var q struct {
				From int64 `json:"timestampFrom"`
				Page int   `json:"pageNumber"`
			}
			_ = json.Unmarshal(b, &q)
			pages = append(pages, q.Page)
			_, _ = w.Write([]byte(`{"data":[],"page_number":` + string(rune('0'+q.Page)) + `,"total_page_count":2}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	c, err := New(config.UniFi{Common: config.Common{Name: "u", URL: srv.URL, Insecure: true}, Site: "default",
		Username: "rackward", Password: "x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.FetchLogs(context.Background(), time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || len(raw) != 2 {
		t.Errorf("pages %v, files %v", pages, raw.Files())
	}
	// The discovery client still refuses that POST.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/proxy/network/v2/api/site/default/system-log/all", nil)
	if _, err := c.hc.Do(req); err == nil {
		t.Error("discovery client sent the system-log POST")
	}
}
