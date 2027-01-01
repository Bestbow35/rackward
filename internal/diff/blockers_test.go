package diff

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// One cycle of blockers and their events, on a phone at 10.0.0.71 and a WAN
// address 203.0.113.10.
func blockCycle(prev *State, now time.Time, failed bool, phone bool, bs ...model.Blocker) (State, []model.Event) {
	d := &differ{prev: prev, res: &correlate.Result{Blockers: bs}, o: Options{Now: now, Failed: map[string]bool{"cs": failed}}, next: map[string]*Device{}}
	dev := Device{Device: model.Device{ID: "phone", Name: "phone-01", MgmtIP: "10.0.0.71"}, Present: phone}
	pub := Device{Device: model.Device{ID: "vps", Name: "vps-01", MgmtIP: "198.51.100.9"}, Present: phone}
	d.next["phone"], d.next["vps"] = &dev, &pub
	next := State{Devices: []Device{dev, pub}, Routers: []model.RouterInfo{{Networks: []model.Network{{Role: model.RoleWAN, Address: "203.0.113.10"}}}}}
	d.blockers(&next)
	d.ownBlocked(&next)
	return next, d.events
}

func TestOwnBlocked(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	ban := func(v string) model.Blocked {
		x := model.Blocked{Scope: model.BlockIP, Value: v, Scenario: "crowdsecurity/ssh-bf", Until: now.Add(4 * time.Hour)}
		if v == "203.0.113.0/24" {
			x.Scope = model.BlockRange
		}
		return x
	}
	cs := func(vs ...string) model.Blocker {
		b := model.Blocker{Source: "cs", Total: len(vs)}
		for _, v := range vs {
			b.Blocked = append(b.Blocked, ban(v))
		}
		return b
	}
	want := func(step string, evs []model.Event, kinds ...model.EventKind) {
		t.Helper()
		if len(evs) != len(kinds) {
			t.Fatalf("%s: %+v", step, evs)
		}
		for i, k := range kinds {
			if evs[i].Kind != k {
				t.Errorf("%s: %+v, want %s", step, evs[i], k)
			}
		}
	}
	st, evs := blockCycle(&State{}, now, false, true, cs("10.0.0.71", "192.0.2.1", "198.51.100.9", "203.0.113.0/24", "10.9.9.9"))
	want("first read", evs, model.EventOwnBlocked, model.EventOwnBlocked, model.EventOwnBlocked, model.EventOwnBlocked)
	if evs[0].DeviceID != "phone" || evs[0].Subject != "blocked:10.0.0.71" || evs[0].Summary != "CrowdSec blocks phone-01 (10.0.0.71) for another 4 h: crowdsecurity/ssh-bf" {
		t.Errorf("phone: %+v", evs[0])
	}
	if st.Blockers[0].Blocked[1].Own {
		t.Error("a stranger is taken for the user's")
	}
	// Away devices, a failed read: nothing changes.
	st, evs = blockCycle(&st, now, false, false, cs("10.0.0.71", "192.0.2.1", "198.51.100.9", "203.0.113.0/24", "10.9.9.9"))
	want("devices away", evs)
	st, evs = blockCycle(&st, now, true, true)
	want("source failed", evs)
	st, evs = blockCycle(&st, now, false, true, cs("198.51.100.9"))
	want("let in", evs, model.EventOwnUnblocked, model.EventOwnUnblocked, model.EventOwnUnblocked)
	// Cut off by the limit isn't let in, over is.
	full := model.Blocker{Source: "cs", Total: 500, Blocked: []model.Blocked{ban("192.0.2.1")}}
	st, evs = blockCycle(&st, now, false, true, full)
	want("beyond the limit", evs)
	_, evs = blockCycle(&st, now.Add(5*time.Hour), false, true, full)
	want("over", evs, model.EventOwnUnblocked)
	// The source was removed.
	_, evs = blockCycle(&st, now, false, true)
	want("removed", evs)
}

// The blocklists' count stays until they are read again.
func TestBlockersKeepLists(t *testing.T) {
	prev := State{Blockers: []model.Blocker{{Source: "cs", Total: 2, Lists: &model.BlockLists{Total: 9}}, {Source: "old", Total: 1}}}
	st, _ := blockCycle(&prev, time.Now(), false, true, model.Blocker{Source: "cs"})
	if got := st.Blockers; len(got) != 1 || got[0].Lists == nil || got[0].Lists.Total != 9 {
		t.Errorf("read without the lists: %+v", got)
	}
}
