package backup

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// A script's good call is a copy of the guest it backs up, for as long as
// its own schedule says.
func TestACheckInCountsForItsGuest(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	ago := func(d int) *time.Time { x := now.AddDate(0, 0, -d); return &x }
	infos := []model.BackupInfo{{Kind: "proxmox", Source: "pve", Protect: []model.BackupTarget{{Target: "ct/101", Name: "web", DeviceID: "dev_1"}}}}
	status := func(c model.CheckIn) Item {
		c.ID, c.Name, c.DeviceID = 7, "nightly", "dev_1"
		items, others := Assess(WithCheckIns(infos, []model.CheckIn{c}), now, 8*24*time.Hour, nil, nil)
		if len(items) != 1 || len(others) != 0 {
			t.Fatalf("items %d, others %d", len(items), len(others))
		}
		return items[0]
	}
	month := 31 * 24 * 60
	if it := status(model.CheckIn{}); it.Status != StatusMissing {
		t.Errorf("never called: %s", it.Status)
	}
	if it := status(model.CheckIn{EveryMin: 1440, LastAt: ago(1), LastOK: ago(1), LastStatus: model.BackupOK}); it.Status != StatusOK || !it.Covered || len(it.Reasons) != 0 {
		t.Errorf("called: %+v", it)
	}
	if it := status(model.CheckIn{EveryMin: month, LastAt: ago(20), LastOK: ago(20), LastStatus: model.BackupOK}); it.Status != StatusOK {
		t.Errorf("a monthly one after 20 days: %s", it.Status)
	}
	if it := status(model.CheckIn{EveryMin: 1440, LastAt: ago(20), LastOK: ago(20), LastStatus: model.BackupOK}); it.Status != StatusStale {
		t.Errorf("a daily one after 20 days: %s", it.Status)
	}
	it := status(model.CheckIn{EveryMin: 1440, LastAt: ago(0), LastOK: ago(1), LastStatus: model.BackupFailed, LastCode: 3})
	if it.Status != StatusFailed || it.Reasons[0] != "last backup failed: nightly said it failed (exit code 3)" {
		t.Errorf("failed: %+v", it)
	}
	if len(infos) != 1 {
		t.Error("the systems' own reports changed")
	}
}

func TestSystems(t *testing.T) {
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	good := []model.BackupJob{{Type: model.JobBackup, LastSuccess: &at}}
	got := Systems([]model.BackupInfo{
		{Source: "pve", Kind: "proxmox", DeviceID: "n1", Jobs: good},
		{Source: "pve", Kind: "proxmox", DeviceID: "n2", Jobs: good},
		{Source: "nas", Kind: "truenas", Name: "nas-01", Jobs: []model.BackupJob{{Type: model.JobSnapshot, LastSuccess: &at}}},
		{Source: "pbs", Kind: "pbs", Name: "pbs-01", Copies: []model.BackupCopy{{Target: "ct/1"}}},
	}, []model.CheckIn{{ID: 3, Name: "nightly", LastOK: &at}, {ID: 4, Name: "new"}}, func(id string) string { return id })
	var names string
	for _, s := range got {
		names += s.Key + "=" + s.Name + " "
	}
	if names != "checkin|3=nightly pbs|pbs=pbs-01 pve|proxmox=pve " {
		t.Errorf("systems: %s", names)
	}
}
