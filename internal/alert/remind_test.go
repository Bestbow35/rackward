package alert

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func remindLab(t *testing.T, every time.Duration) *testLab {
	return newLab(t, Rule{Name: "all", Kinds: []string{"service_down", "health_degraded", "health_warning", "device_new"},
		Notify: []string{"ntfy"}, Cooldown: 10 * time.Minute, Remind: every})
}

// pass jumps ahead and lets the loop look, as hours go by.
func (l *testLab) pass(d time.Duration) {
	l.t.Helper()
	l.now = l.now.Add(d)
	l.wait(5 * time.Second)
}

func (l *testLab) incidents() []store.Incident {
	l.t.Helper()
	ins, err := l.st.Incidents(l.ctx, store.IncidentQuery{})
	if err != nil {
		l.t.Fatal(err)
	}
	return ins
}

func (l *testLab) ack(id int64, by string) {
	l.t.Helper()
	at := l.now
	if by == "" {
		at = time.Time{}
	}
	if err := l.st.Acknowledge(l.ctx, id, by, at); err != nil {
		l.t.Fatal(err)
	}
}

func (l *testLab) body(i int) string { return l.sent.msgs[i] }

// Reminders come as often as asked, stop while acknowledged, survive a
// restart, and end with the problem.
func TestReminders(t *testing.T) {
	l := remindLab(t, 6*time.Hour)
	l.loop.BaseURL = "http://rackward.example"
	l.down("app/HTTP :80")
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app · HTTP :80 down")
	l.pass(5 * time.Hour)
	l.wantSent(1)
	l.pass(time.Hour)
	l.wantSent(2, "", "STILL DOWN: app · HTTP :80 down")
	if b := l.body(1); !strings.Contains(b, "For 6 h") || !strings.Contains(b, "acknowledge it: http://rackward.example/#/alerts/") {
		t.Errorf("reminder = %s", b)
	}

	// A restart doesn't send it early, nor forget it.
	old := l.loop
	l.loop = &Loop{Store: old.Store, Rules: old.Rules, Targets: old.Targets, Sender: old.Sender, GroupWait: old.GroupWait,
		RecoveryWait: old.RecoveryWait, Log: old.Log, Now: old.Now}
	l.pass(3 * time.Hour)
	l.wantSent(2)
	l.pass(3 * time.Hour)
	l.wantSent(3, "", "", "STILL DOWN")

	id := l.incidents()[0].ID
	l.ack(id, "sam")
	l.pass(48 * time.Hour)
	l.wantSent(3)
	if in := l.incidents()[0]; in.State != store.IncidentOpen || in.AckedBy != "sam" || in.AckedAt.IsZero() {
		t.Errorf("acknowledged incident = %+v", in)
	}
	l.ack(id, "")
	l.wait(5 * time.Second)
	l.wantSent(4, "", "", "", "STILL DOWN")

	l.ack(id, "sam")
	l.up("app/HTTP :80")
	l.wait(time.Minute)
	l.wantSent(5, "", "", "", "", "RESOLVED: app · HTTP :80 down") // knowing about it isn't knowing that it is over
	l.pass(48 * time.Hour)
	l.wantSent(5)
	if err := l.st.Acknowledge(l.ctx, id, "sam", l.now); err == nil {
		t.Error("a problem that is over was acknowledged")
	}
}

// Nobody asked: one message per problem, however long it lasts. News is never
// repeated.
func TestNoReminders(t *testing.T) {
	l := remindLab(t, 0)
	l.down("app/HTTP :80")
	l.pass(72 * time.Hour)
	l.wantSent(1)
	l = remindLab(t, time.Hour)
	l.event(model.Event{Kind: model.EventDeviceNew, DeviceID: "db", Summary: "new db"})
	l.pass(72 * time.Hour)
	l.wantSent(1, "new db")
}

// A reminder that can't be delivered is tried again, not piled up; one that
// waits when somebody acknowledges isn't sent.
func TestReminderNotDelivered(t *testing.T) {
	l := remindLab(t, time.Hour)
	l.down("app/HTTP :80")
	l.wait(2 * time.Minute)
	l.sent.fail = true
	l.pass(time.Hour)
	l.pass(5 * time.Hour)
	in := l.incidents()[0]
	if n := len(in.Notifications); n != 2 || in.Notifications[1].Attempts < 2 || in.Notifications[1].Again != store.AgainReminder {
		t.Fatalf("notifications = %+v", in.Notifications)
	}
	l.ack(in.ID, "sam")
	l.sent.fail = false
	l.pass(time.Hour)
	l.wantSent(1)
}

// A disk's warning stays open, says so again only when it gets worse, and
// says when it is over: once it stayed fine for a while.
func TestWarningStaysOpenUntilFine(t *testing.T) {
	l := remindLab(t, 24*time.Hour)
	disk := func(st model.HealthStatus, why ...string) {
		t.Helper()
		l.emit(l.setHealth("pve-01", model.HealthDisk, "sda", st, why...))
	}
	same := func(st model.HealthStatus, why ...string) { // a cycle without an event: the status is the same
		t.Helper()
		l.setHealth("pve-01", model.HealthDisk, "sda", st, why...)
		l.cycle()
		l.wait(5 * time.Second)
	}
	disk(model.HealthWarning, "3 pending sectors")
	l.wait(time.Minute)
	l.wantSent(1, "pve-01 · disk sda needs a look: 3 pending sectors")
	in := l.incidents()[0]
	if !in.Warning || in.Notice || in.State != store.IncidentOpen {
		t.Fatalf("incident = %+v", in)
	}
	l.ack(in.ID, "sam")

	// The count grows: told, at most once a day. The word given before was for less.
	l.now = l.now.Add(2 * time.Hour)
	same(model.HealthWarning, "4 pending sectors")
	l.wantSent(1)
	l.now = l.now.Add(23 * time.Hour)
	same(model.HealthWarning, "5 pending sectors")
	l.wantSent(2, "", "WORSE: pve-01 · disk sda needs a look: 5 pending sectors")
	if in = l.incidents()[0]; !in.AckedAt.IsZero() || in.Cause != "5 pending sectors" {
		t.Errorf("after it got worse: %+v", in)
	}
	// Another fault: at once. One that was told already comes and goes silently.
	same(model.HealthWarning, "5 pending sectors", "1 media error")
	l.wantSent(3, "", "", "WORSE: pve-01 · disk sda needs a look: 5 pending sectors; 1 media error")
	same(model.HealthWarning, "5 pending sectors")
	same(model.HealthWarning, "5 pending sectors", "1 media error")
	l.wantSent(3)
	l.pass(24 * time.Hour)
	l.wantSent(4, "", "", "", "REMINDER: pve-01 · disk sda needs a look: 5 pending sectors; 1 media error")

	// Fine for a moment, or not readable: still the same warning.
	disk(model.HealthOK)
	l.wait(5 * time.Minute)
	disk(model.HealthWarning, "5 pending sectors")
	l.wait(5 * time.Minute)
	same(model.HealthUnknown)
	l.wait(20 * time.Minute)
	l.wantSent(4)
	disk(model.HealthOK)
	l.wait(5 * time.Minute)
	l.wantSent(4)
	l.wait(7 * time.Minute)
	l.wantSent(4) // read once: it may be a disk that didn't say everything
	same(model.HealthOK)
	l.wantSent(5, "", "", "", "", "FINE AGAIN: pve-01 · disk sda")
	if ins := l.incidents(); len(ins) != 1 || ins[0].State != store.IncidentResolved {
		t.Errorf("incidents = %+v", ins)
	}
}

// An item missing from a reading isn't fine; one that stays away is over.
func TestWarningItemGone(t *testing.T) {
	l := remindLab(t, 0)
	l.emit(l.setHealth("pve-01", model.HealthDisk, "sda", model.HealthWarning, "8 uncorrectable errors"))
	l.wait(time.Minute)
	kept := l.state.Health
	l.state.Health = nil
	l.cycle()
	l.wait(30 * time.Minute)
	l.state.Health = kept
	l.emit(l.setHealth("pve-01", model.HealthDisk, "sda", model.HealthWarning, "8 uncorrectable errors"))
	l.wait(30 * time.Minute)
	l.wantSent(1)
	l.state.Health = nil
	l.cycle()
	l.wait(62 * time.Minute)
	l.wantSent(2, "", "NO LONGER REPORTED: pve-01")
}

// A warning that becomes a problem: the problem says it. If nobody asked to
// hear about that, the warning does.
func TestWarningBecomesAProblem(t *testing.T) {
	for _, both := range []bool{true, false} {
		r := Rule{Name: "all", Kinds: []string{"health_warning"}, Notify: []string{"ntfy"}, Cooldown: 10 * time.Minute, Remind: time.Hour}
		want := "WORSE: pve-01 · disk sda needs a look: SMART FAILED"
		if both {
			r.Kinds, want = append(r.Kinds, "health_degraded"), "DOWN: pve-01 · disk sda degraded"
		}
		l := newLab(t, r)
		l.emit(l.setHealth("pve-01", model.HealthDisk, "sda", model.HealthWarning, "3 pending sectors"))
		l.wait(time.Minute)
		l.emit(l.setHealth("pve-01", model.HealthDisk, "sda", model.HealthDegraded, "SMART FAILED"))
		l.wait(5 * time.Minute)
		l.wantSent(2, "needs a look: 3 pending", want)
		l.pass(time.Hour)
		l.wantSent(3) // one reminder, not one for each
	}
}

// A pool that loses a second disk is told again, though it is one problem.
func TestProblemGetsWorse(t *testing.T) {
	l := remindLab(t, 0)
	l.emit(l.setHealth("pve-01", model.HealthPool, "tank", model.HealthDegraded, "sdb REMOVED"))
	l.wait(3 * time.Minute)
	l.wantSent(1, "DOWN: pve-01 · pool tank degraded")
	l.setHealth("pve-01", model.HealthPool, "tank", model.HealthDegraded, "sdb REMOVED", "sdc REMOVED")
	l.cycle()
	l.wait(5 * time.Second)
	l.wantSent(2, "", "WORSE: pve-01 · pool tank degraded")
	if b := l.body(1); !strings.Contains(b, "sdc REMOVED") {
		t.Errorf("message = %s", b)
	}
	// Repaired, but not well yet.
	l.emit(l.setHealth("pve-01", model.HealthPool, "tank", model.HealthWarning, "last scrub 40 days ago"))
	l.wait(time.Minute)
	l.wantSent(3, "", "", "RESOLVED")
	if b := l.body(2); !strings.Contains(b, "Still needs a look: pve-01 · pool tank: last scrub 40 days ago") {
		t.Errorf("message = %s", b)
	}
}

// Something else that joins an acknowledged problem wasn't known: told.
func TestJoinsAcknowledged(t *testing.T) {
	l := remindLab(t, 0)
	l.down("app/HTTP :80")
	l.wait(time.Minute + 30*time.Second)
	l.wantSent(1)
	l.ack(l.incidents()[0].ID, "sam")
	l.down("app/SSH")
	l.wait(2 * time.Minute)
	l.wantSent(2, "", "WORSE: app")
	if in := l.incidents()[0]; !in.AckedAt.IsZero() {
		t.Error("still acknowledged")
	}
}

func TestReasonKey(t *testing.T) {
	same := [][2]string{{"last scrub 40 days ago", "last scrub 41 days ago"}, {"certificate expires in 2 days", "certificate expires in 40 h"},
		{"88% full", "91% full"}, {"full in about 3 weeks", "full within a day"}, {"1 media error", "2 media errors"}, {"58 °C, warning at 55 °C", "61 °C, warning at 55 °C"}}
	for _, p := range same {
		a, _ := reasonKey(p[0])
		b, _ := reasonKey(p[1])
		if a != b {
			t.Errorf("%q and %q are not the same reason: %q, %q", p[0], p[1], a, b)
		}
	}
	for why, want := range map[string]float64{"12 reallocated sectors": 12, "1,200 media errors": 1200, "3 read / 0 write / 4 checksum errors": 7, "88% full": 0, "61 °C, critical at 60 °C": 0} {
		if _, n := reasonKey(why); n != want {
			t.Errorf("%q counts %v, want %v", why, n, want)
		}
	}
	a, _ := reasonKey("3 pending sectors")
	if b, _ := reasonKey("3 reallocated sectors"); a == b {
		t.Error("two faults are one reason")
	}
}

func TestRemindBounds(t *testing.T) {
	l := choosing(t)
	for _, c := range []struct {
		s  int
		ok bool
	}{{0, true}, {3600, true}, {21600, true}, {30 * 86400, true}, {-1, false}, {60, false}, {31 * 86400, false}} {
		s, ok := c.s, c.ok
		if err := l.loop.Choose(l.ctx, map[string]Choice{"disk": {On: true, RemindS: s}}); (err == nil) != ok {
			t.Errorf("%d s: %v", s, err)
		}
		if err := l.loop.SaveRule(l.ctx, RuleInfo{Name: "x", Kinds: []string{"service_down"}, Notify: []string{"ntfy"}, RemindS: s}); (err == nil) != ok {
			t.Errorf("rule, %d s: %v", s, err)
		}
	}
	l.choose(map[string]Choice{"disk": {On: true, RemindS: 7200}, "device_new": {On: true, RemindS: 7200}})
	m, _, err := l.loop.Choices(l.ctx)
	if err != nil || m["disk"].RemindS != 7200 || m["device_new"].RemindS != 0 {
		t.Errorf("choices = %+v, %v", m, err)
	}
	if r := l.loop.RuleList(l.ctx); r[len(r)-1].Name != "x" || r[len(r)-1].RemindS == 0 {
		t.Errorf("rules = %+v", r)
	}
}
