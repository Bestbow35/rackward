package alert

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// unlist marks a guest as missing from its system's last list.
func (l *testLab) unlist(name string, missing bool) {
	for i := range l.state.Devices {
		if d := &l.state.Devices[i]; d.ID == name {
			d.Unlisted, d.Missing = missing, 0
			if missing {
				d.Missing = 1
			}
		}
	}
	l.save()
}

// deleteOn makes the n-th cycle from now the one that removes the guest.
func (l *testLab) deleteOn(n int, name string) *int {
	cycles := 0
	l.loop.Trigger = func() {
		if cycles++; cycles == n {
			l.state.Devices = slices.DeleteFunc(l.state.Devices, func(d diff.Device) bool { return d.ID == name })
		}
		l.cycle()
	}
	return &cycles
}

// Decision 0124: deleting a guest or app on purpose is not an outage.
func TestDeletedGuestSendsNothing(t *testing.T) {
	l := newLab(t)
	l.unlist("app", true)
	l.deleteOn(2, "app") // one cycle when the problem comes in, one to make sure
	l.down("app/HTTP :80", "app/SSH")
	l.wait(10 * time.Minute)
	l.wantSent(0)
}

// Missing from one list but not deleted: the problem is told once it's back.
func TestUnlistedGuestThatIsBackStillAlerts(t *testing.T) {
	l := newLab(t)
	l.unlist("app", true)
	l.down("app/HTTP :80")
	l.wait(time.Minute)
	l.wantSent(0)
	l.unlist("app", false)
	l.wait(time.Minute)
	l.wantSent(1, "DOWN: app · HTTP :80")
}

// Its system stops answering before that's certain: told after unlistedWait,
// and the sources aren't asked again and again meanwhile.
func TestUnlistedGuestAlertsInTheEnd(t *testing.T) {
	l := newLab(t)
	l.unlist("app", true)
	cycles := l.deleteOn(-1, "")
	l.down("app/HTTP :80")
	l.wait(unlistedWait - time.Minute)
	l.wantSent(0)
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app · HTTP :80")
	if limit := int(unlistedWait/recheckGap) + 1; *cycles > limit {
		t.Errorf("%d extra cycles, want at most %d", *cycles, limit)
	}
}

// Deleted right after the message went out: it closes by saying so.
func TestDeletedAfterTheMessage(t *testing.T) {
	l := newLab(t)
	l.down("app/HTTP :80")
	l.wait(time.Minute)
	l.wantSent(1, "DOWN: app · HTTP :80")
	l.deleteOn(1, "app")
	l.loop.Trigger()
	l.wait(time.Minute)
	l.wantSent(2, "", "RESOLVED: app · HTTP :80")
	if body := l.sent.msgs[1]; !strings.Contains(body, "Removed from the inventory") {
		t.Errorf("body = %q", body)
	}
}

// A container that stays as "gone" (no list says it was deleted): its check
// is paused, which isn't the service being back.
func TestGoneIsNotBack(t *testing.T) {
	l := newLab(t)
	l.down("app/HTTP :80")
	l.wait(time.Minute)
	l.wantSent(1, "DOWN: app · HTTP :80")
	for i := range l.state.Devices {
		if d := &l.state.Devices[i]; d.ID == "app" {
			d.Present, d.Missing = false, 2
		}
	}
	l.cycle()
	l.reloadServices()
	if err := l.st.SetCheckStatus(l.ctx, []int64{l.svc["app/HTTP :80"].Check.ID}, checks.StatusPaused, l.now); err != nil {
		t.Fatal(err)
	}
	l.wait(time.Minute)
	l.wantSent(2, "", "RESOLVED: app · HTTP :80")
	if body := l.sent.msgs[1]; !strings.Contains(body, "Not back") || strings.Contains(body, "Back after") {
		t.Errorf("body = %q", body)
	}
}

// The device was already "gone" and told so; once it's removed, that closes too.
func TestGoneThenRemoved(t *testing.T) {
	l := newLab(t, Rule{Name: "gone", Kinds: []string{"device_gone"}, Notify: []string{"ntfy"}})
	for i := range l.state.Devices {
		if d := &l.state.Devices[i]; d.ID == "app" {
			d.Present, d.Missing = false, 2
		}
	}
	saved, err := l.st.SaveCycle(l.ctx, l.state, []model.Event{{TS: l.now, Kind: model.EventDeviceGone, DeviceID: "app", Summary: "app gone"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	l.loop.Events(saved)
	l.wait(2 * time.Minute)
	l.wantSent(1, "DOWN: app gone")
	l.deleteOn(1, "app")
	l.loop.Trigger()
	l.wait(time.Minute)
	l.wantSent(2, "", "RESOLVED: app gone")
	if body := l.sent.msgs[1]; !strings.Contains(body, "Removed from the inventory") {
		t.Errorf("body = %q", body)
	}
}
