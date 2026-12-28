package alert

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// setHealth puts a health item on a device in the lab state and returns the
// event a cycle's diff would raise for the change.
func (l *testLab) setHealth(dev string, kind model.HealthKind, name string, st model.HealthStatus, why ...string) model.Event {
	l.t.Helper()
	h := model.Health{DeviceID: dev, Kind: kind, Name: name, Status: st, Reasons: why, Source: "truenas"}
	found := false
	for i := range l.state.Health {
		if x := &l.state.Health[i]; x.DeviceID == dev && x.Key() == h.Key() {
			x.Health, x.Since, x.ReadAt, found = h, l.now, l.now, true
		}
	}
	if !found {
		l.state.Health = append(l.state.Health, diff.HealthItem{Health: h, Since: l.now, ReadAt: l.now})
	}
	kinds := map[model.HealthStatus]model.EventKind{model.HealthDegraded: model.EventHealthDegraded,
		model.HealthWarning: model.EventHealthWarning, model.HealthOK: model.EventHealthOK}
	return model.Event{TS: l.now, Kind: kinds[st], DeviceID: dev, Subject: diff.HealthSubject(dev, &h),
		Summary: dev + " · " + string(kind) + " " + name + " " + string(st)}
}

func (l *testLab) emit(evs ...model.Event) {
	l.t.Helper()
	l.save()
	saved, err := l.st.SaveCheckResults(l.ctx, nil, evs)
	if err != nil {
		l.t.Fatal(err)
	}
	l.loop.Events(saved)
	l.loop.CycleDone(l.now)
}

// Done-when (M7): a degraded pool raises an event and an alert: one message,
// one recovery. The disk that degrades it is the same incident.
func TestHealthDegradedOneMessage(t *testing.T) {
	l := newLab(t, Rule{Name: "infra", Kinds: []string{"health_degraded", "device_down"}, Notify: []string{"ntfy"}})
	l.emit(l.setHealth("pve-01", model.HealthPool, "tank", model.HealthDegraded, "pool DEGRADED", "sdb REMOVED"),
		l.setHealth("pve-01", model.HealthDisk, "sdb", model.HealthDegraded, "REMOVED in pool tank"))
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: pve-01: 2 health problems")
	if body := l.sent.msgs[0]; !strings.Contains(body, "pve-01 · pool tank degraded") || !strings.Contains(body, "pve-01 · disk sdb degraded") {
		t.Errorf("body = %s", body)
	}
	l.wait(10 * time.Minute)
	l.wantSent(1)

	// Resilvered: both fine again → one recovery.
	l.emit(l.setHealth("pve-01", model.HealthPool, "tank", model.HealthWarning, "resilvering (90%)"),
		l.setHealth("pve-01", model.HealthDisk, "sdb", model.HealthOK))
	l.wait(time.Minute)
	l.wantSent(2, "DOWN", "RESOLVED: pve-01: 2 health problems")
}

// A warning is one message while it lasts; only degraded is a problem.
func TestHealthWarningIsOneMessage(t *testing.T) {
	l := newLab(t, Rule{Name: "infra", Kinds: []string{"health_degraded", "health_warning"}, Notify: []string{"ntfy"}})
	l.emit(l.setHealth("pve-01", model.HealthStorage, "local", model.HealthWarning, "88% full"))
	l.wait(time.Minute)
	l.wantSent(1, "pve-01 · storage local needs a look: 88% full")
	l.wait(10 * time.Minute)
	l.wantSent(1)
}

// Health of a device that's cut off is suppressed by the device: the root
// cause. (The ports go down at once; the links are debounced and follow two
// cycles later, joining the same incident.)
func TestHealthSuppressedByItsHost(t *testing.T) {
	l := newLab(t, Rule{Name: "infra", Kinds: []string{"health_degraded", "link_down"}, Notify: []string{"ntfy"}})
	l.setPorts(false, "sw-core-01/Port13", "sw-core-01/Port14")
	l.emit(l.setHealth("pve-01", model.HealthStorage, "nfs", model.HealthDegraded, "not active"))
	l.wait(time.Minute)
	for i := range l.state.Links[1:] {
		l.state.Links[1+i].Status = diff.LinkDown
	}
	var evs []model.Event
	for _, x := range l.state.Links[1:] {
		evs = append(evs, model.Event{TS: l.now, Kind: model.EventLinkDown, DeviceID: "sw-core-01", LinkID: x.ID, Summary: "link down"})
	}
	l.emit(evs...)
	l.wait(3 * time.Minute)
	l.wantSent(1, "DOWN: pve-01 unreachable")
}
