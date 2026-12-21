package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
)

// Decision 0106: the offer shows once; a proposal changes nothing until it is accepted as it was shown; applying it
// saves a version first, which puts Home back.
func TestHomeArrangeAPI(t *testing.T) {
	l := newTokenLab(t, func(d *Deps) { d.Widgets = widgetSetup(t, d.Data.(*store.Store)) })
	ctx := context.Background()
	var guest string
	for _, d := range l.state.Devices {
		if d.GuestID == "100" {
			guest = d.ID
		}
	}
	if _, err := l.st.SaveDiscovered(ctx, []store.Discovered{
		{DeviceID: guest, Name: "HTTP :3000", Port: 3000, Protocol: "http", Kind: "http", Target: "http://10.0.2.18:3000/"},
		{DeviceID: guest, Name: "HTTP :8081", Port: 8081, Protocol: "http", Kind: "http", Target: "http://10.0.2.18:8081/"},
	}, time.Now(), 60, 5); err != nil {
		t.Fatal(err)
	}
	svcs, _ := l.st.Services(ctx)
	for _, v := range svcs {
		if v.Port == 3000 {
			if err := l.st.SaveWebIdent(ctx, store.WebIdent{Key: home.ServiceKey(v.ID), Target: v.Check.Target, OK: true,
				Status: 200, App: "grafana", Title: "Grafana", ReadAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
	}
	offer := func() bool {
		_, body := do(t, l.c, "GET", l.url+"/api/home", "")
		return decode[HomeDTO](t, body).ArrangeOffer
	}
	if !offer() {
		t.Fatal("a new install with found cards: no offer")
	}
	snap := func() string {
		s, err := l.st.CurrentHomeSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(s)
		return string(b)
	}
	before := snap()

	resp, body := do(t, l.c, "POST", l.url+"/api/home/arrange/check", `{"suggested":[]}`)
	prop := decode[ArrangeDTO](t, body)
	if resp.StatusCode != 200 || len(prop.Changes) == 0 || len(prop.Problems) > 0 || len(prop.Reasons) != 1 ||
		!strings.Contains(prop.Reasons[0], "port 8081") || !strings.Contains(prop.Reasons[0], "Grafana") {
		t.Fatalf("check: %d %s", resp.StatusCode, body)
	}
	if snap() != before || !offer() {
		t.Fatal("a check changed something")
	}
	// Accepting another list than the proposal's changes nothing.
	stale, _ := json.Marshal(map[string]any{"suggested": []any{}, "changes": append(prop.Changes[1:], "something else")})
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/arrange", string(stale)); resp.StatusCode != http.StatusConflict {
		t.Errorf("a stale proposal: %d", resp.StatusCode)
	}
	ok, _ := json.Marshal(map[string]any{"suggested": []any{}, "changes": prop.Changes})
	resp, body = do(t, l.c, "POST", l.url+"/api/home/arrange", string(ok))
	var res struct {
		Done     []string `json:"done"`
		Problems []any    `json:"problems"`
		Version  int64    `json:"version"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil || resp.StatusCode != 200 || len(res.Problems) > 0 ||
		len(res.Done) != len(prop.Changes) || res.Version == 0 {
		t.Fatalf("apply: %d %s", resp.StatusCode, body)
	}
	if snap() == before || offer() {
		t.Error("applied: nothing changed, or the offer is still there")
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home/versions", "")
	if list := decode[[]HomeVersionDTO](t, body); len(list) != 1 || list[0].Cause != "arrange" || list[0].ID != res.Version {
		t.Errorf("versions: %s", body)
	}
	// Proposed again: nothing left to change.
	_, body = do(t, l.c, "POST", l.url+"/api/home/arrange/check", `{"suggested":[]}`)
	if again := decode[ArrangeDTO](t, body); len(again.Changes) != 0 {
		t.Errorf("a second proposal changes %q", again.Changes)
	}
	// Undo: the version puts Home back as it was.
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/versions/"+itoa64(res.Version)+"/restore", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("restore: %d", resp.StatusCode)
	}
	if after := snap(); after != before {
		t.Errorf("after the undo:\n%s\nbefore:\n%s", after, before)
	}

	// Turned down: no offer, also after a restore (the setting isn't part of Home's versions).
	if err := l.st.SetUISetting(ctx, settingArrangeOffered, ""); err != nil {
		t.Fatal(err)
	}
	if !offer() {
		t.Fatal("no offer")
	}
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/arrange/offered", ""); resp.StatusCode != http.StatusNoContent || offer() {
		t.Errorf("turned down: %d, offer %v", resp.StatusCode, offer())
	}
	secret, _ := l.mint(t, "reader")
	for _, path := range []string{"/api/home/arrange/check", "/api/home/arrange", "/api/home/arrange/offered"} {
		if resp, _ := do(t, nil, "POST", l.url+path, `{}`, bearerOf(secret)...); resp.StatusCode != http.StatusForbidden {
			t.Errorf("a token posts %s: %d", path, resp.StatusCode)
		}
	}
	if strings.Contains(before, "home_arrange_offered") {
		t.Error("the offer is in Home's versions")
	}
}
