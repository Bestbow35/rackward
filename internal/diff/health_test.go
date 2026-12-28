package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func healthItem(t *testing.T, st *State, key string) *HealthItem {
	t.Helper()
	for i := range st.Health {
		if st.Health[i].Key() == key {
			return &st.Health[i]
		}
	}
	return nil
}

func setHealth(s *collector.Snapshot, key string, st model.HealthStatus, why ...string) {
	for i := range s.Health {
		if s.Health[i].Key() == key {
			s.Health[i].Status, s.Health[i].Reasons = st, why
		}
	}
}

func TestHealthEvents(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(lab(t)), model.EventBaseline)
	if n := len(w.state.Health); n != 23 {
		t.Fatalf("stored health items = %d, want the recording's 21 and the 2 VMs without a guest agent", n)
	}
	want(t, w.cycle(lab(t))) // same health → nothing
	since := healthItem(t, w.state, "pool/rpool").Since

	snaps := lab(t)
	setHealth(snaps["proxmox"], "pool/rpool", model.HealthDegraded, "pool DEGRADED", "ata-X REMOVED")
	evs := w.cycle(snaps)
	want(t, evs, model.EventHealthDegraded)
	e := evs[0]
	host := healthItem(t, w.state, "pool/rpool").DeviceID
	if e.DeviceID != host || e.Subject != "health:"+host+"/pool/rpool" ||
		!strings.Contains(e.Summary, "pool rpool degraded: pool DEGRADED; ata-X REMOVED") {
		t.Errorf("event = %+v", e)
	}
	h := healthItem(t, w.state, "pool/rpool")
	if h.Status != model.HealthDegraded || !h.Since.After(since) {
		t.Errorf("stored = %+v", h)
	}
	want(t, w.cycle(snaps)) // still degraded: nothing new

	// A cycle that doesn't read health (not due) keeps what's stored.
	quiet := lab(t)
	quiet["proxmox"].Health, quiet["proxmox"].HealthRead = nil, nil
	want(t, w.cycle(quiet))
	if h := healthItem(t, w.state, "pool/rpool"); h == nil || h.Status != model.HealthDegraded {
		t.Fatalf("kept = %+v", h)
	}
	// Nor does a failed collector.
	want(t, w.cycle(lab(t), "proxmox"))
	if h := healthItem(t, w.state, "pool/rpool"); h == nil || h.Status != model.HealthDegraded {
		t.Fatalf("kept after a failed read = %+v", h)
	}

	// Degraded → warning: no longer degraded, still worth a look.
	snaps = lab(t)
	setHealth(snaps["proxmox"], "pool/rpool", model.HealthWarning, "resilvering (80%)")
	evs = w.cycle(snaps)
	want(t, evs, model.EventHealthOK)
	if !strings.Contains(evs[0].Summary, "no longer degraded (still: resilvering (80%))") {
		t.Errorf("summary = %s", evs[0].Summary)
	}
	want(t, w.cycle(lab(t)), model.EventHealthOK) // → ok

	// ok → warning is a notice; unknown never raises anything.
	snaps = lab(t)
	setHealth(snaps["proxmox"], "storage/local", model.HealthWarning, "88% full")
	setHealth(snaps["proxmox"], "disk/sda", model.HealthUnknown)
	want(t, w.cycle(snaps), model.EventHealthWarning)

	// An item a fresh read no longer lists is dropped, quietly.
	snaps = lab(t)
	var kept []model.Health
	for _, h := range snaps["proxmox"].Health {
		if h.Key() != "disk/sdk" {
			kept = append(kept, h)
		}
	}
	snaps["proxmox"].Health = kept
	want(t, w.cycle(snaps), model.EventHealthOK) // storage/local back to ok
	if healthItem(t, w.state, "disk/sdk") != nil || len(w.state.Health) != 22 {
		t.Errorf("sdk should be gone: %d items", len(w.state.Health))
	}
}

// A device whose first health read is already broken says so right away
// (only the very first cycle on an empty inventory is a quiet baseline).
func TestHealthNewItemDegraded(t *testing.T) {
	w := newWorld(t)
	quiet := lab(t)
	quiet["proxmox"].Health, quiet["proxmox"].HealthRead = nil, nil
	want(t, w.cycle(quiet), model.EventBaseline)
	snaps := lab(t)
	setHealth(snaps["proxmox"], "storage/local", model.HealthDegraded, "not active (unreachable or unmounted)")
	want(t, w.cycle(snaps), model.EventHealthDegraded)
}

// A backup item changes on the health page but raises no health event:
// backup_failed / backup_missing say it (M18).
func TestHealthBackupItemsQuiet(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(lab(t)), model.EventBaseline)
	snaps := lab(t)
	setHealth(snaps["proxmox"], "backup/vzdump", model.HealthDegraded, "last backup failed: job errors")
	for _, e := range w.cycle(snaps) {
		if strings.HasPrefix(string(e.Kind), "health_") {
			t.Errorf("event %+v", e)
		}
	}
	if h := healthItem(t, w.state, "backup/vzdump"); h == nil || h.Status != model.HealthDegraded {
		t.Errorf("item %+v", h)
	}
}

// A drive with bad sectors whose SMART values can't be read once isn't well again: the same warning isn't sent twice
// (discussion 38). After a day without them it counts as read.
func TestHealthDiskNotJudged(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	bad := func() map[string]*collector.Snapshot {
		s := lab(t)
		setHealth(s["proxmox"], "disk/sda", model.HealthWarning, "8 pending sectors")
		return s
	}
	want(t, w.cycle(bad()), model.EventHealthWarning)
	since := healthItem(t, w.state, "disk/sda").Since
	partial := func() map[string]*collector.Snapshot {
		s := lab(t)
		for i := range s["proxmox"].Health {
			if h := &s["proxmox"].Health[i]; h.Key() == "disk/sda" {
				h.Partial = true
			}
		}
		return s
	}
	asleep := lab(t)
	setHealth(asleep["proxmox"], "disk/sda", model.HealthUnknown)
	for _, s := range []map[string]*collector.Snapshot{partial(), asleep, bad()} {
		want(t, w.cycle(s))
		if h := healthItem(t, w.state, "disk/sda"); h.Status != model.HealthWarning || !h.Since.Equal(since) || len(h.Reasons) != 1 {
			t.Errorf("the drive is %+v", h)
		}
	}
	// Worse is told, and so is really better.
	worse := lab(t)
	setHealth(worse["proxmox"], "disk/sda", model.HealthDegraded, "SMART FAILED")
	want(t, w.cycle(worse), model.EventHealthDegraded)
	want(t, w.cycle(lab(t)), model.EventHealthOK)
}
