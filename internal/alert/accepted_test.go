package alert

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func (l *testLab) open() int {
	l.t.Helper()
	in, err := l.st.Incidents(l.ctx, store.IncidentQuery{Open: true, Limit: 20})
	if err != nil {
		l.t.Fatal(err)
	}
	return len(in)
}

// A share that is fine as it is (decision 0190): its open alert closes without a "resolved". Taken back, it alerts again.
func TestAcceptedHealthClosesItsAlert(t *testing.T) {
	l := newLab(t, Rule{Name: "all", Kinds: []string{"health_degraded"}, Notify: []string{"ntfy"}})
	const why = "not active (unreachable or unmounted)"
	l.emit(l.setHealth("pve-01", model.HealthStorage, "backup", model.HealthDegraded, why))
	l.wait(2 * time.Minute)
	l.wantSent(1, "backup")
	key := store.HealthKey{DeviceID: "pve-01", Kind: model.HealthStorage, Name: "backup"}
	say := func(a *diff.AcceptedHealth) {
		t.Helper()
		if err := l.st.AcceptHealth(l.ctx, map[store.HealthKey]*diff.AcceptedHealth{key: a}); err != nil {
			t.Fatal(err)
		}
		l.loop.ChecksDone()
		l.wait(time.Minute)
	}
	say(&diff.AcceptedHealth{Status: model.HealthDegraded, Reasons: []string{why}, At: l.now})
	l.wantSent(1) // closed, and nothing sent about it
	if n := l.open(); n != 0 {
		t.Errorf("%d alerts still open", n)
	}
	say(nil)
	l.now = l.now.Add(2 * time.Hour) // past the cooldown
	l.emit(l.setHealth("pve-01", model.HealthStorage, "backup", model.HealthDegraded, "97% full"))
	l.wait(2 * time.Minute)
	l.wantSent(2, "", "backup")
}

// A machine that may be off (decision 0190): neither it, what runs on it nor its cable alerts while nothing on it answers.
// With the machine on, one thing on it failing still does.
func TestMachineThatMayBeOff(t *testing.T) {
	l := newLab(t, Rule{Name: "all", Kinds: []string{"service_down", "device_gone", "link_down"}, Notify: []string{"ntfy"}})
	l.reloadServices()
	var all []string
	for n := range l.svc {
		all = append(all, n)
	}
	if err := l.st.SetFineOff(l.ctx, []string{"pve-01"}, true); err != nil {
		t.Fatal(err)
	}
	l.up(all...)
	l.cycle()
	l.down("db/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(1, "db")
	l.up("db/SSH")
	l.wait(time.Hour)
	sent := len(l.sent.msgs)
	l.down(all...)
	l.setPorts(false, "Port13", "Port14")
	l.cycle()
	l.wait(5 * time.Minute)
	if len(l.sent.msgs) != sent || l.open() != 0 {
		t.Errorf("switched off: %d messages, %d open: %v", len(l.sent.msgs)-sent, l.open(), l.sent.msgs[sent:])
	}
}
