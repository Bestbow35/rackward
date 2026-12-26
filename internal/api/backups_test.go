package api

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestBuildBackups(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	old := now.Add(-30 * 24 * time.Hour)
	st := &diff.State{Devices: []diff.Device{
		{Device: model.Device{ID: "node", Name: "pve-01"}, Present: true, FirstSeen: old},
		{Device: model.Device{ID: "g1", Name: "web-01", GuestKind: model.GuestLXC, ParentID: "node"}, Present: true, FirstSeen: old},
		{Device: model.Device{ID: "g2", Name: "db-01", GuestKind: model.GuestLXC, ParentID: "node"}, Present: true, FirstSeen: old},
		{Device: model.Device{ID: "h1", Name: "build-01"}, Present: true, FirstSeen: old},
	}, Backups: []model.BackupInfo{
		{Kind: "proxmox", Source: "pve", DeviceID: "node", Name: "pve-01",
			Jobs: []model.BackupJob{{ID: "j", Type: model.JobBackup, Enabled: true, All: true, LastRun: ago(time.Hour), LastStatus: model.BackupFailed}},
			Protect: []model.BackupTarget{{Target: "ct/1", Name: "web-01", DeviceID: "g1", Covered: true},
				{Target: "ct/2", Name: "db-01", DeviceID: "g2"}},
			Copies: []model.BackupCopy{{Target: "ct/1", Name: "web-01", DeviceID: "g1", LastRun: ago(time.Hour), LastStatus: model.BackupOK,
				LastSuccess: ago(time.Hour)}}},
		{Kind: "pbs", Source: "pbs", Name: "pbs",
			Copies: []model.BackupCopy{{Target: "host/build-01", Name: "build-01", LastRun: ago(time.Hour), LastStatus: model.BackupOK,
				LastSuccess: ago(time.Hour)}},
			Stores: []model.BackupStore{{Name: "main", Total: 100, Used: 96, VerifyFails: 1}}},
	}}
	day := func(n int) *time.Time { x := now.AddDate(0, 0, n); return &x }
	for _, tc := range []struct { // the server's own date (decision 0133)
		at        *time.Time
		in, level string
		reasons   int
	}{{day(21), "full in about 3 weeks", "warning", 1}, {day(150), "full in about 5 months", "ok", 0}, {day(-400), "", "ok", 0}, {day(4000), "", "ok", 0}, {nil, "", "ok", 0}} {
		x := &diff.State{Backups: []model.BackupInfo{{Kind: "pbs", Source: "pbs", Stores: []model.BackupStore{{Name: "main", Total: 100, Used: 50, FullAt: tc.at}}}}}
		s := buildBackups(x, config.Health{StorageWarn: 85, StorageDegraded: 95}, now).Stores[0]
		if s.FullIn != tc.in || s.Level != tc.level || len(s.Reasons) != tc.reasons {
			t.Errorf("%v: %+v", tc.at, s)
		}
	}
	rep := buildBackups(st, config.Health{StorageWarn: 85, StorageDegraded: 95}, now)
	if len(rep.Items) != 2 || rep.Items[0].DeviceName != "db-01" || rep.Items[0].Status != "missing" || !rep.Items[0].Flagged ||
		rep.Items[1].Status != "ok" || rep.Items[1].HostName != "pve-01" || rep.Counts["missing"] != 1 {
		t.Errorf("items %+v", rep.Items)
	}
	if len(rep.Others) != 1 || rep.Others[0].DeviceID != "h1" || rep.Others[0].Stale {
		t.Errorf("others %+v", rep.Others)
	}
	if len(rep.Stores) != 1 || rep.Stores[0].Level != "degraded" || len(rep.Stores[0].Reasons) != 2 || rep.Stores[0].Reasons[0] != "96% full" {
		t.Errorf("stores %+v", rep.Stores)
	}
	if len(rep.Jobs) != 1 || rep.Jobs[0].SystemName != "pve-01" || rep.MaxAge != "8 days" || rep.Have["pbs"] != 1 {
		t.Errorf("report %+v", rep)
	}
}
