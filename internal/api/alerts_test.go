package api

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/store"
)

type fakeAlerter struct {
	sent  []string
	saved []string
	fail  bool
}

func (f *fakeAlerter) Test(_ context.Context, target string) error {
	if f.fail {
		return errors.New("dial tcp: connection refused")
	}
	f.sent = append(f.sent, target)
	return nil
}

func (f *fakeAlerter) TargetList(context.Context) []alert.TargetInfo {
	out := []alert.TargetInfo{{Name: "ntfy", Service: "ntfy", From: alert.FromConfig, Rules: []string{"services"}}}
	for _, t := range f.saved {
		out = append(out, alert.TargetInfo{Name: t, Service: "generic", From: alert.FromUI, Rules: []string{}})
	}
	return out
}

func (f *fakeAlerter) TestURL(_ context.Context, url string) error {
	if !strings.Contains(url, "://") {
		return errors.New("unknown notification service")
	}
	f.sent = append(f.sent, "url")
	return nil
}

func (f *fakeAlerter) SaveTarget(_ context.Context, name, url string) error {
	if name == "ntfy" {
		return alert.ErrTargetFromConfig
	}
	f.saved = append(f.saved, name)
	return nil
}

func (f *fakeAlerter) RemoveTarget(_ context.Context, name string) error {
	for i, t := range f.saved {
		if t == name {
			f.saved = append(f.saved[:i], f.saved[i+1:]...)
			return nil
		}
	}
	return store.ErrNotFound
}

func TestAlertsAPI(t *testing.T) {
	ctx := context.Background()
	st, _ := labStore(t)
	now := time.Now().UTC()
	id, err := st.CreateIncident(ctx, store.Incident{Key: "device:x", Title: "pve-01 unreachable", Cause: "its links are down",
		Roots: []string{"device:x"}, Covers: []string{"device:x"}, State: store.IncidentOpen, OpenedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddAlerts(ctx, []store.Alert{{IncidentID: id, Rule: "services", Kind: "service_down", Subject: "service:1",
		Summary: "app · SSH down", State: store.AlertSuppressed, CreatedAt: now}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddNotification(ctx, store.Notification{IncidentID: id, Rule: "services", Target: "ntfy",
		Kind: store.NotifyProblem, State: store.NotifySent, Due: now, SentAt: now, Attempts: 1, Title: "DOWN: pve-01 unreachable",
		CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	fa := &fakeAlerter{}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Alerts: fa,
		AlertSettings: AlertSettingsFrom([]alert.Rule{{Name: "services", Kinds: []string{"service_down"}, Notify: []string{"ntfy"},
			Cooldown: 10 * time.Minute}}, 30*time.Second, 10*time.Minute)})

	resp, body := do(t, nil, "GET", srv.URL+"/api/alerts", "")
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	l := decode[AlertList](t, body)
	if l.Open != 1 || len(l.Incidents) != 1 || l.Incidents[0].Suppressed != 1 || l.Incidents[0].Sent != 1 {
		t.Fatalf("list = %+v", l)
	}
	if len(l.Rules) != 1 || l.Rules[0].CooldownS != 600 || len(l.Targets) != 1 || l.GroupWaitS != 30 {
		t.Fatalf("settings = %+v", l)
	}
	if strings.Contains(body, "://") {
		t.Fatalf("a URL in the alerts response: %s", body)
	}

	resp, body = do(t, nil, "GET", srv.URL+"/api/alerts/"+strconv.FormatInt(id, 10), "")
	if resp.StatusCode != 200 || decode[IncidentDTO](t, body).Title != "pve-01 unreachable" {
		t.Fatalf("one: %d %s", resp.StatusCode, body)
	}
	// Acknowledge it, and take it back. A warning isn't one of the open problems.
	ack := srv.URL + "/api/alerts/" + strconv.FormatInt(id, 10) + "/ack"
	resp, body = do(t, nil, "POST", ack, `{"acked":true}`)
	if x := decode[IncidentDTO](t, body); resp.StatusCode != 200 || x.AckedAt == nil || x.State != store.IncidentOpen {
		t.Fatalf("ack: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "POST", ack, `{"acked":false}`)
	if resp.StatusCode != 200 || decode[IncidentDTO](t, body).AckedAt != nil {
		t.Fatalf("take back: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "POST", ack, `{}`); resp.StatusCode != 400 {
		t.Fatalf("ack without a word: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/alerts/999/ack", `{"acked":true}`); resp.StatusCode != 409 {
		t.Fatalf("ack nothing: %d", resp.StatusCode)
	}
	if _, err := st.CreateIncident(ctx, store.Incident{Key: "health:x/disk/sda", Title: "disk sda needs a look", Warning: true,
		State: store.IncidentOpen, OpenedAt: now}); err != nil {
		t.Fatal(err)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/alerts?open=1", "")
	if l := decode[AlertList](t, body); l.Open != 1 || l.Warnings != 1 || len(l.Incidents) != 2 || !l.Incidents[0].Warning {
		t.Fatalf("with a warning: %+v", l)
	}

	if resp, _ := do(t, nil, "GET", srv.URL+"/api/alerts/999", ""); resp.StatusCode != 404 {
		t.Fatalf("missing incident: %d", resp.StatusCode)
	}

	if resp, body := do(t, nil, "POST", srv.URL+"/api/alerts/test", `{"target":"ntfy"}`); resp.StatusCode != 200 || len(fa.sent) != 1 {
		t.Fatalf("test: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/alerts/test", `{"target":"nope"}`); resp.StatusCode != 404 {
		t.Fatalf("unknown target: %d", resp.StatusCode)
	}
	fa.fail = true
	if resp, body := do(t, nil, "POST", srv.URL+"/api/alerts/test", `{"target":"ntfy"}`); resp.StatusCode != 502 ||
		!strings.Contains(body, "connection refused") {
		t.Fatalf("failed test: %d %s", resp.StatusCode, body)
	}

	// Targets added in the app: save (URL never echoed), test an unsaved URL, remove.
	fa.fail = false
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/alerts/targets/phone", `{"url":"generic+https://hooks.example/secret-token"}`); resp.StatusCode != 200 ||
		strings.Contains(body, "secret-token") {
		t.Fatalf("save target: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/alerts/targets/ntfy", `{"url":"ntfy://x/y"}`); resp.StatusCode != 409 {
		t.Fatalf("replace a config target: %d", resp.StatusCode)
	}
	if resp, body := do(t, nil, "POST", srv.URL+"/api/alerts/test", `{"url":"generic+https://hooks.example/x"}`); resp.StatusCode != 200 {
		t.Fatalf("test url: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/alerts", "")
	if !strings.Contains(body, `"name":"phone"`) || strings.Contains(body, "secret-token") {
		t.Fatalf("list after save: %s", body)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/alerts/targets/phone", ""); resp.StatusCode != 200 {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/alerts/targets/phone", ""); resp.StatusCode != 404 {
		t.Fatalf("remove again: %d", resp.StatusCode)
	}
}

// nilAlerter has no targets and says so with nil.
type nilAlerter struct{ fakeAlerter }

func (nilAlerter) TargetList(context.Context) []alert.TargetInfo { return nil }

// An empty list goes out as [], never null: the alerts page reads .length.
func TestAlertsListEmptyArrays(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Alerts: &nilAlerter{}})
	resp, body := do(t, nil, "GET", srv.URL+"/api/alerts", "")
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	for _, k := range []string{"incidents", "targets", "tests", "rules"} {
		if !strings.Contains(body, `"`+k+`":[]`) {
			t.Errorf("%s is not an empty array in %s", k, body)
		}
	}
}
