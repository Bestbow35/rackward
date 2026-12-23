package api

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/feeds"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
)

// The switches on the Alerts page (decision 0122): everything listed, off
// until chosen, changed one by one, with how often each happened.
func TestAlertChoicesAPI(t *testing.T) {
	ctx := context.Background()
	st, state := labStore(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	loop := &alert.Loop{Store: st, TargetStore: st, RuleStore: st, ChoiceStore: st, Box: box, Log: quiet,
		Rules:   []alert.Rule{{Name: "mine", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}}},
		Targets: map[string]string{"ntfy": "ntfy://ntfy.example/topic"}}
	settings := &feeds.Settings{Store: st}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Alerts: loop,
		Updates: UpdatesSetup{Store: st, Settings: settings, Loop: &feeds.Loop{Store: st, Settings: settings, Log: quiet}}})
	dev := state.Devices[0].ID
	now := time.Now()
	if _, err := st.SaveEventsOnce(ctx, []model.Event{
		{TS: now, Kind: model.EventHealthDegraded, DeviceID: dev, Subject: "health:" + dev + "/disk/sda", Summary: "a"},
		{TS: now, Kind: model.EventHealthDegraded, DeviceID: dev, Subject: "health:" + dev + "/disk/sdb", Summary: "b"},
		{TS: now, Kind: model.EventHealthDegraded, DeviceID: dev, Subject: "health:" + dev + "/pool/tank", Summary: "c"},
		{TS: now.AddDate(0, 0, -40), Kind: model.EventHealthDegraded, DeviceID: dev, Subject: "health:" + dev + "/disk/sda", Summary: "old"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	topics := func(c ChoicesDTO) map[string]TopicDTO {
		m := map[string]TopicDTO{}
		for _, g := range c.Categories {
			for _, x := range g.Topics {
				m[x.ID] = x
			}
		}
		return m
	}
	resp, body := do(t, nil, "GET", srv.URL+"/api/alerts/choices", "")
	if resp.StatusCode != 200 || strings.Contains(body, "://") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	c := decode[ChoicesDTO](t, body)
	m := topics(c)
	if c.Chosen || len(c.Categories) != len(alert.Categories) || len(m) != len(alert.Topics) {
		t.Fatalf("chosen %v, %d categories, %d topics", c.Chosen, len(c.Categories), len(m))
	}
	if m["disk"].Past != 2 || m["pool"].Past != 1 || m["space"].Past != 0 || m["disk"].Missing != "" || m["ups_low_battery"].Missing != "a UPS source" {
		t.Errorf("disk %+v pool %+v ups %+v", m["disk"], m["pool"], m["ups_low_battery"])
	}
	if r := m["service"].Rules; len(r) != 1 || r[0] != "mine" || len(m["disk"].Rules) != 0 {
		t.Errorf("rules that also send it: %v %v", r, m["disk"].Rules)
	}

	resp, body = do(t, nil, "PUT", srv.URL+"/api/alerts/choices", `{"set":{"disk":{"on":true,"notify":["ntfy"]},"rackward_release":{"on":true,"notify":[]}}}`)
	m = topics(decode[ChoicesDTO](t, body))
	if resp.StatusCode != 200 || !m["disk"].On || m["pool"].On || m["disk"].New || !m["rackward_release"].On || !settings.Rackward(ctx) {
		t.Fatalf("save: %d disk %+v release %+v", resp.StatusCode, m["disk"], m["rackward_release"])
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/alerts", "")
	if l := decode[AlertList](t, body); !l.Chosen || l.ChoicesOn != 1 || len(l.Rules) != 1 || l.Targets[0].Choices != 1 {
		t.Errorf("list: %+v", l)
	}
	for _, bad := range []string{`{"set":{"nope":{"on":true}}}`, `{"set":{"disk":{"on":true,"notify":["nobody"]}}}`, `{"sett":{}}`} {
		if resp, _ := do(t, nil, "PUT", srv.URL+"/api/alerts/choices", bad); resp.StatusCode != 400 {
			t.Errorf("%s: %d", bad, resp.StatusCode)
		}
	}
}
