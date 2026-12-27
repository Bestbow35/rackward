package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/checkins"
)

// A link from the page to the script's call and back, and what the link
// can't do.
func TestCheckInLink(t *testing.T) {
	st, _ := labStore(t)
	var logged strings.Builder
	h := New(Deps{Data: st, Log: slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})), Store: fakeStore{}, Web: site,
		Auth: AuthConfig{Mode: AuthNone, Demo: true}, CheckIns: &checkins.Watch{Store: st}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	resp, body := do(t, nil, "POST", srv.URL+"/api/backups/checkins", `{"name":"nightly","device_id":"","every_min":1440,"late_min":60}`)
	var made CheckInMade
	if err := json.Unmarshal([]byte(body), &made); err != nil || resp.StatusCode != 201 || !strings.HasPrefix(made.Path, "/checkin/rwc_") {
		t.Fatalf("made: %d %s", resp.StatusCode, body)
	}
	report := func() CheckInDTO {
		t.Helper()
		_, body := do(t, nil, "GET", srv.URL+"/api/backups", "")
		if strings.Contains(body, "rwc_") || strings.Contains(body, checkins.Hash(strings.TrimPrefix(made.Path, checkInPath))) {
			t.Error("the report gives the link away")
		}
		var rep BackupsReport
		if err := json.Unmarshal([]byte(body), &rep); err != nil || len(rep.CheckIns) != 1 {
			t.Fatalf("report: %v %s", err, body)
		}
		return rep.CheckIns[0]
	}
	call := func(method, tail string, want int) {
		t.Helper()
		if resp, body := do(t, nil, method, srv.URL+made.Path+tail, ""); resp.StatusCode != want {
			t.Errorf("%s %s: %d %s, want %d", method, tail, resp.StatusCode, body, want)
		}
	}
	call("HEAD", "", 405)
	call("GET", "/$", 400)
	if c := report(); c.State != "waiting" || c.LastAt != nil {
		t.Errorf("a look counted as a run: %+v", c)
	}
	call("GET", "/3", 200)
	if c := report(); c.State != "failed" || c.LastCode != 3 {
		t.Errorf("exit code 3: %+v", c)
	}
	call("POST", "/TERM", 200)
	if c := report(); c.State != "failed" {
		t.Errorf("ended by a signal: %+v", c)
	}
	call("POST", "/0", 200)
	if c := report(); c.State != "ok" || c.LastOK == nil {
		t.Errorf("exit code 0: %+v", c)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/checkin/rwc_wrong", ""); resp.StatusCode != 404 {
		t.Errorf("a wrong link: %d", resp.StatusCode)
	}
	if strings.Contains(logged.String(), made.Path) {
		t.Error("the log gives the link away")
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/backups/checkins/1/link", ""); resp.StatusCode != 200 {
		t.Errorf("a new link: %d", resp.StatusCode)
	}
	call("GET", "", 404)
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/backups/checkins/1", ""); resp.StatusCode != 204 {
		t.Errorf("remove: %d", resp.StatusCode)
	}
	if list, _ := st.CheckIns(context.Background()); len(list) != 0 {
		t.Errorf("left: %v", list)
	}
}
