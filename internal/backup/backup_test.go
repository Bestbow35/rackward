package backup

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

var now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := now.Add(-d); return &t }

const day = 24 * time.Hour

func TestAssess(t *testing.T) {
	pve := model.BackupInfo{Kind: "proxmox", Source: "pve", DeviceID: "dev_node", Protect: []model.BackupTarget{
		{Target: "ct/101", Name: "web-01", DeviceID: "dev_web", Covered: true},     // ok: vzdump yesterday
		{Target: "vm/102", Name: "media-vm", DeviceID: "dev_media", Covered: true}, // failed tonight
		{Target: "ct/103", Name: "db-01", DeviceID: "dev_db", Covered: true},       // stale: 20 days
		{Target: "ct/104", Name: "new-01", DeviceID: "dev_new", Covered: true},     // pending: new, no run since
		{Target: "ct/105", Name: "skipped", DeviceID: "dev_skip", Covered: true, // missing: a run since it appeared
			JobRun: at(2 * day)},
		{Target: "ct/106", Name: "nojob", DeviceID: "dev_nojob"},                  // missing: in no job
		{Target: "ct/107", Name: "pbs-only", DeviceID: "dev_pbsonly"},             // ok via PBS, no job
		{Target: "ct/108", Name: "reused", DeviceID: "dev_reused", Covered: true}, // the PBS copy is the old 108's
	}, Copies: []model.BackupCopy{
		{Target: "ct/101", Name: "web-01", DeviceID: "dev_web", LastRun: at(day), LastStatus: model.BackupOK, LastSuccess: at(day)},
		{Target: "vm/102", Name: "media-vm", DeviceID: "dev_media", LastRun: at(time.Hour), LastStatus: model.BackupFailed,
			LastError: "start failed", LastSuccess: at(7 * day)},
		{Target: "ct/103", Name: "db-01", DeviceID: "dev_db", LastRun: at(20 * day), LastStatus: model.BackupOK, LastSuccess: at(20 * day)},
	}}
	pbs := model.BackupInfo{Kind: "pbs", Source: "pbs", Copies: []model.BackupCopy{
		{Target: "ct/107", Name: "pbs-only", LastRun: at(day), LastStatus: model.BackupOK, LastSuccess: at(day)},
		{Target: "ct/108", Name: "jackett", LastRun: at(day), LastStatus: model.BackupOK, LastSuccess: at(day)},
		{Target: "ct/101", Name: "web-01", LastRun: at(2 * day), LastStatus: model.BackupOK, LastSuccess: at(2 * day), Verified: "ok"},
		{Target: "host/build-01", Name: "build-01", LastRun: at(day), LastStatus: model.BackupOK, LastSuccess: at(day)},
	}}
	nas := model.BackupInfo{Kind: "truenas", Source: "nas", Protect: []model.BackupTarget{
		{Target: "dataset/tank/media", Name: "tank/media", Covered: true},
		{Target: "dataset/tank/docs", Name: "tank/docs", LocalOnly: true},
	}, Copies: []model.BackupCopy{
		{Target: "dataset/tank/media", Job: "replication:1", LastRun: at(day), LastStatus: model.BackupOK, LastSuccess: at(day)},
	}}
	other := model.BackupInfo{Kind: "truenas", Source: "nas-2", Copies: []model.BackupCopy{
		{Target: "dataset/tank/docs", LastRun: at(day), LastStatus: model.BackupOK, LastSuccess: at(day)}, // another NAS's tank/docs
	}}
	first := func(key, dev string) time.Time {
		if dev == "dev_new" || dev == "dev_skip" {
			return now.Add(-3 * day)
		}
		return now.Add(-100 * day)
	}
	items, others := Assess([]model.BackupInfo{pve, pbs, nas, other}, now, 8*day, first, nil)
	by := map[string]Item{}
	for _, it := range items {
		by[it.Target] = it
	}
	for target, want := range map[string]string{
		"ct/101": StatusOK, "vm/102": StatusFailed, "ct/103": StatusStale, "ct/104": StatusPending, "ct/105": StatusMissing,
		"ct/106": StatusMissing, "ct/107": StatusOK, "ct/108": StatusMissing,
		"dataset/tank/media": StatusOK, "dataset/tank/docs": StatusLocal,
	} {
		if got := by[target]; got.Status != want {
			t.Errorf("%s: %s %v (copies %+v)", target, got.Status, got.Reasons, got.Copies)
		}
	}
	if it := by["ct/101"]; len(it.Copies) != 2 || it.Key != "guest:dev_web" || !it.LastSuccess.Equal(*at(day)) {
		t.Errorf("ct/101 %+v", it)
	}
	if it := by["vm/102"]; !strings.Contains(strings.Join(it.Reasons, ";"), "start failed") {
		t.Errorf("vm/102 %+v", it)
	}
	if it := by["ct/105"]; !strings.Contains(it.Reasons[0], "last run (24 Nov)") {
		t.Errorf("ct/105 %+v", it)
	}
	if it := by["ct/107"]; !strings.Contains(strings.Join(it.Reasons, ";"), "only copies made by hand") {
		t.Errorf("ct/107 %+v", it)
	}
	if it := by["dataset/tank/media"]; it.Key != "nas|dataset/tank/media" || it.Origin != "nas" || it.System != "truenas" {
		t.Errorf("media %+v", it)
	}
	// Left over: the old 108's copy, the host, the other NAS's dataset.
	if len(others) != 3 {
		t.Errorf("others %+v", others)
	}
}

// Two clusters both have a 101: a PBS copy goes to the one whose name it carries.
func TestAmbiguousVMID(t *testing.T) {
	a := model.BackupInfo{Kind: "proxmox", Source: "a", Protect: []model.BackupTarget{{Target: "ct/101", Name: "web", DeviceID: "d1", Covered: true}}}
	b := model.BackupInfo{Kind: "proxmox", Source: "b", Protect: []model.BackupTarget{{Target: "ct/101", Name: "db", DeviceID: "d2", Covered: true}}}
	p := model.BackupInfo{Kind: "pbs", Source: "pbs", Copies: []model.BackupCopy{
		{Target: "ct/101", Name: "db", LastStatus: model.BackupOK, LastRun: at(day), LastSuccess: at(day)},
		{Target: "ct/101", LastStatus: model.BackupOK, LastRun: at(day), LastSuccess: at(day)}, // no name: nobody's
	}}
	items, others := Assess([]model.BackupInfo{a, b, p}, now, 8*day, nil, nil)
	if items[0].DeviceID != "d1" || items[0].Status != StatusPending || items[1].Status != StatusOK || len(others) != 1 {
		t.Errorf("items %+v others %+v", items, others)
	}
}

func TestVerifyFailed(t *testing.T) {
	p := model.BackupInfo{Kind: "proxmox", Source: "pve", Protect: []model.BackupTarget{{Target: "vm/1", Name: "x", DeviceID: "d", Covered: true}}}
	s := model.BackupInfo{Kind: "pbs", Source: "pbs", Copies: []model.BackupCopy{
		{Target: "vm/1", Name: "x", LastStatus: model.BackupOK, LastRun: at(day), LastSuccess: at(day), Verified: "failed"}}}
	items, _ := Assess([]model.BackupInfo{p, s}, now, 8*day, nil, nil)
	if items[0].Status != StatusFailed || items[0].Reasons[0] != "newest copy failed verification" {
		t.Errorf("%+v", items[0])
	}
}
