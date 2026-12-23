package alert

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// Everything Rackward can raise has a switch: a new event or health kind that
// isn't in Topics fails here.
func TestEveryKindIsATopic(t *testing.T) {
	covered := func(k model.EventKind, subject, class string) bool {
		return slices.ContainsFunc(Topics, func(t Topic) bool { return t.Covers(k, subject, class) })
	}
	src, err := os.ReadFile(filepath.Join("..", "model", "model.go"))
	if err != nil {
		t.Fatal(err)
	}
	var health []string
	for _, m := range regexp.MustCompile(`(?m)^\s*Health\w+\s+HealthKind = "(\w+)"`).FindAllStringSubmatch(string(src), -1) {
		if m[1] != string(model.HealthBackup) { // backup_failed and backup_missing say it
			health = append(health, m[1])
		}
	}
	if len(health) < 10 {
		t.Fatalf("health kinds found: %v", health)
	}
	for _, k := range append(slices.Clone(config.AlertProblemKinds), config.AlertNoticeKinds...) {
		kind := model.EventKind(k)
		if strings.HasPrefix(k, "health_") {
			for _, h := range health {
				if !covered(kind, "health:dev/"+h+"/x", classOther) {
					t.Errorf("%s of a %s has no topic", k, h)
				}
			}
			continue
		}
		for _, c := range []string{classNetwork, classServer, classGuest, classOther} {
			if !covered(kind, "x:y", c) {
				t.Errorf("%s of a %s device has no topic", k, c)
			}
		}
	}
	ids, cats := map[string]bool{}, map[string]int{}
	for _, c := range Categories {
		cats[c.ID] = 0
	}
	for _, x := range Topics {
		if ids[x.ID] || x.Label == "" || x.Level == "" || (len(x.Kinds) == 0) != x.Own {
			t.Errorf("topic %+v", x)
		}
		if _, ok := cats[x.Category]; !ok {
			t.Errorf("%s: no category %q", x.ID, x.Category)
		}
		if x.EarlyOf != "" && !ids[x.EarlyOf] {
			t.Errorf("%s comes before %s", x.ID, x.EarlyOf)
		}
		for _, k := range x.Kinds {
			if !IsProblem(k) && !IsNotice(k) {
				t.Errorf("%s: %s can't be sent", x.ID, k)
			}
		}
		ids[x.ID] = true
		cats[x.Category]++
	}
	for c, n := range cats {
		if n == 0 {
			t.Errorf("category %s is empty", c)
		}
	}
}

func choosing(t *testing.T) *testLab {
	l := newLab(t, Rule{Name: "none", Kinds: []string{"warranty_ending"}, Notify: []string{"ntfy"}})
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Box, l.loop.TargetStore, l.loop.RuleStore, l.loop.ChoiceStore = box, l.st, l.st, l.st
	return l
}

func (l *testLab) choose(set map[string]Choice) {
	l.t.Helper()
	if err := l.loop.Choose(l.ctx, set); err != nil {
		l.t.Fatal(err)
	}
}

func (l *testLab) event(e model.Event) {
	l.t.Helper()
	e.TS = l.now
	saved, err := l.st.SaveEventsOnce(l.ctx, []model.Event{e}, 0)
	if err != nil {
		l.t.Fatal(err)
	}
	l.loop.Events(saved)
	l.wait(3 * time.Minute)
}

// A switch decides what is sent, from the next event on; the narrowing by
// health item and by device class holds.
func TestChoicesDecideWhatIsSent(t *testing.T) {
	l := choosing(t)
	warn := func(kind string) model.Event {
		return model.Event{Kind: model.EventHealthWarning, DeviceID: "pve-01", Subject: "health:pve-01/" + kind + "/x", Summary: kind + " needs a look"}
	}
	newDev := func(id string) model.Event {
		return model.Event{Kind: model.EventDeviceNew, DeviceID: id, Summary: "new " + id}
	}
	l.event(warn("disk"))
	l.wantSent(0) // nothing chosen yet
	l.choose(map[string]Choice{"disk.early": {On: true}, "guest_new": {On: true}})
	m, chosen, err := l.loop.Choices(l.ctx)
	if err != nil || !chosen || !m["disk.early"].On || m["pool.early"].On || len(m) != len(Topics)-1 {
		t.Fatalf("choices = %v %v %v", m, chosen, err)
	}
	l.event(warn("disk"))
	l.event(warn("cert"))
	l.event(newDev("db"))
	l.event(newDev("sw-core-01"))
	l.wantSent(2, "disk needs a look", "new db")
	l.now = l.now.Add(time.Hour)
	l.choose(map[string]Choice{"disk.early": {}, "cert.early": {On: true}})
	l.event(warn("disk"))
	l.event(warn("cert"))
	l.wantSent(3, "", "", "cert needs a look")
	for _, bad := range []map[string]Choice{{"nonsense": {On: true}}, {TopicRelease: {On: true}}, {"disk": {On: true, Notify: []string{"nobody"}}}} {
		if err := l.loop.Choose(l.ctx, bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	// Choices aren't rules, and the page can say what a message was sent for.
	if rs := l.loop.RuleList(l.ctx); len(rs) != 1 || rs[0].Name != "none" {
		t.Errorf("rules = %+v", rs)
	}
	if x := ChosenTopic("topic:cert.early"); x == nil || x.ID != "cert.early" || ChosenTopic("Services down") != nil {
		t.Errorf("ChosenTopic = %+v", x)
	}
}

// "Everywhere" includes a target added later; a target a topic names can't go.
func TestChoicesAndTargets(t *testing.T) {
	l := choosing(t)
	l.choose(map[string]Choice{"service": {On: true}})
	if err := l.loop.SaveTarget(l.ctx, "phone", "generic+https://hooks.example/token"); err != nil {
		t.Fatal(err)
	}
	l.down("app/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(2, "SSH down", "SSH down")
	if ts := l.loop.TargetList(l.ctx); len(ts) != 2 || ts[1].Choices != 1 || len(ts[1].Rules) != 0 {
		t.Errorf("targets = %+v", ts)
	}
	l.choose(map[string]Choice{"disk": {On: true, Notify: []string{"phone"}}})
	if err := l.loop.RemoveTarget(l.ctx, "phone"); !errors.Is(err, ErrTargetInUse) || !strings.Contains(err.Error(), "A disk is failing") {
		t.Errorf("remove a named target: %v", err)
	}
	l.choose(map[string]Choice{"disk": {On: true}})
	if err := l.loop.RemoveTarget(l.ctx, "phone"); err != nil {
		t.Error(err)
	}
}

// Rules the old "Choose what to hear about" made become switches, once, with
// the same messages to the same places; a rule changed by hand stays a rule.
func TestOldPresetRulesBecomeChoices(t *testing.T) {
	l := choosing(t)
	if err := l.loop.SaveTarget(l.ctx, "phone", "generic+https://hooks.example/token"); err != nil {
		t.Fatal(err)
	}
	add := func(r store.AlertRule) {
		if err := l.st.SaveAlertRule(l.ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	both := []string{"phone", "ntfy"}
	add(store.AlertRule{Name: "Devices offline", Kinds: []string{"device_down", "device_gone", "guest_stopped"}, Notify: both, CooldownS: 600})
	add(store.AlertRule{Name: "Health problems", Kinds: []string{"health_degraded"}, Notify: []string{"phone"}, CooldownS: 600})
	add(store.AlertRule{Name: "Links down", Kinds: []string{"link_down"}, Device: []string{"pve-*"}, Notify: both, CooldownS: 600})
	rs := l.loop.RuleList(l.ctx)
	if len(rs) != 2 || rs[1].Name != "Links down" {
		t.Fatalf("rules left = %+v", rs)
	}
	m, chosen, _ := l.loop.Choices(l.ctx)
	if !chosen {
		t.Fatal("nothing chosen")
	}
	var on []string
	for id, c := range m {
		if c.On {
			on = append(on, id)
		}
	}
	slices.Sort(on)
	want := []string{"app_unhealthy", "cert", "disk", "dns", "guest_gone", "guest_stopped", "hardware", "net_down", "other_down", "pool", "server_down", "space", "ups_health", "vpn", "wan"}
	if !slices.Equal(on, want) {
		t.Errorf("on = %v, want %v", on, want)
	}
	if len(m["net_down"].Notify) != 0 || !slices.Equal(m["disk"].Notify, []string{"phone"}) {
		t.Errorf("notify: net_down %v, disk %v", m["net_down"].Notify, m["disk"].Notify)
	}
	// What each old preset sent, its topics cover: nothing gets lost.
	for name, ks := range presets {
		for _, k := range ks {
			if !slices.ContainsFunc(Topics, func(x Topic) bool {
				return len(x.Kinds) > 0 && x.within(ks) && slices.Contains(x.Kinds, model.EventKind(k))
			}) {
				t.Errorf("%s: %s has no topic after the change", name, k)
			}
		}
	}
}

// A message that couldn't leave (the internet was down) isn't lost: when the
// problem is over, one message says that it happened.
func TestUnsentProblemIsToldAfterwards(t *testing.T) {
	l := choosing(t)
	l.choose(map[string]Choice{"wan": {On: true}})
	wan := diff.HealthItem{Health: model.Health{DeviceID: "gw-01", Kind: model.HealthGateway, Name: "WAN", Status: model.HealthDegraded,
		Reasons: []string{"gateway down"}, Source: "unifi"}, Since: l.now, ReadAt: l.now}
	l.state.Health = []diff.HealthItem{wan}
	l.save()
	l.sent.fail = true
	l.event(model.Event{Kind: model.EventHealthDegraded, DeviceID: "gw-01", Subject: "health:gw-01/gateway/WAN", Summary: "gw-01 WAN degraded"})
	l.wait(10 * time.Minute)
	l.wantSent(0)
	l.sent.fail = false
	l.state.Health[0].Status, l.state.Health[0].Reasons = model.HealthOK, nil
	l.save()
	l.wait(time.Minute)
	l.wantSent(1, "RESOLVED")
}
