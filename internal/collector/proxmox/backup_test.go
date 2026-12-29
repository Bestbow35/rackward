package proxmox

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestSummarizeLog(t *testing.T) {
	lines := []string{
		"INFO: starting new backup job: vzdump --quiet 1 --mode snapshot --all 1 --storage backup-nfs",
		"INFO: Starting Backup of VM 100 (lxc)",
		"INFO: Backup started at 2026-11-01 01:00:03",
		"INFO: CT Name: web-01",
		"INFO: creating vzdump archive '/mnt/pve/backup-nfs/dump/vzdump-lxc-100-2026_11_01-01_00_03.tar.zst'",
		"INFO: archive file size: 1.22GB",
		"INFO: Finished Backup of VM 100 (00:01:48)",
		"INFO: Backup finished at 2026-11-01 01:01:51",
		"INFO: Starting Backup of VM 117 (qemu)",
		"INFO: Backup started at 2026-11-01 01:21:04",
		"INFO: VM Name: media-vm",
		"ERROR: start failed: command '/usr/bin/kvm -id 117 -name media-vm -device 'virtio-net-pci,mac=02:00:00:00:00:01'' failed: got timeout",
		"ERROR: Backup of VM 117 failed - start failed: command '/usr/bin/kvm -id 117 -device 'virtio-net-pci,mac=02:00:00:00:00:01'' failed: got timeout",
		"INFO: Failed at 2026-11-01 01:24:52",
		"INFO: Backup job finished with errors",
		"TASK ERROR: job errors",
	}
	var lg struct {
		Data []map[string]any `json:"data"`
	}
	for i, l := range lines {
		lg.Data = append(lg.Data, map[string]any{"n": i + 1, "t": l})
	}
	b, _ := json.Marshal(lg)
	out, err := summarizeLog(wireTask{StartTime: 1793520003, EndTime: 1793523030, Status: "job errors"}, b)
	if err != nil {
		t.Fatal(err)
	}
	var r VzdumpRun
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	if r.Storage != "backup-nfs" || r.Status != "job errors" || len(r.Guests) != 2 {
		t.Fatalf("run %+v", r)
	}
	g := r.Guests[0]
	if g.VMID != 100 || g.Type != "lxc" || g.Name != "web-01" || !g.OK || g.Size != "1.22GB" ||
		g.Started != "2026-11-01 01:00:03" || g.Finished != "2026-11-01 01:01:51" {
		t.Errorf("guest 100 %+v", g)
	}
	g = r.Guests[1]
	if g.VMID != 117 || g.Type != "qemu" || g.OK || g.Error != "start failed: command failed: got timeout" ||
		g.Finished != "2026-11-01 01:24:52" {
		t.Errorf("guest 117 %+v", g)
	}
	if strings.Contains(string(out), "mac=") {
		t.Errorf("summary keeps the command line: %s", out)
	}
}

// The recording: one vzdump job for every guest, its last six runs.
func TestParseBackups(t *testing.T) {
	snap, err := Parse("pve", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Backups) != 1 {
		t.Fatalf("backups %+v", snap.Backups)
	}
	b := snap.Backups[0]
	if b.Kind != Kind || b.DeviceKey != snap.Devices[0].Key || len(b.Jobs) != 1 || len(b.Missing) != 0 {
		t.Fatalf("info %+v", b)
	}
	j := b.Jobs[0]
	if !j.All || !j.Enabled || j.Dest != "NFS_BackUp" || j.Schedule != "sun 01:00" || j.LastStatus != model.BackupOK ||
		j.LastSuccess == nil || j.NextRun == nil {
		t.Errorf("job %+v", j)
	}
	guests := 0
	for _, g := range snap.Guests {
		if g.GuestKind == model.GuestVM || g.GuestKind == model.GuestLXC {
			guests++
		}
	}
	if len(b.Protect) != guests {
		t.Errorf("protect %d, guests %d", len(b.Protect), guests)
	}
	for _, p := range b.Protect {
		if !p.Covered || p.JobRun == nil || p.DeviceKey == "" {
			t.Errorf("target %+v", p)
		}
	}
	copies := map[string]model.BackupCopy{}
	for _, c := range b.Copies {
		copies[c.Target] = c
	}
	// VM 117 failed twice (25 Oct, 1 Nov) and has been fine since.
	if c := copies["vm/117"]; c.LastStatus != model.BackupOK || c.LastSuccess == nil || c.DeviceKey != "qemu:117" || c.Size == 0 {
		t.Errorf("vm/117 %+v", c)
	}
	// 111 was a VM; the VMID is a container now: the old copy is nobody's.
	if c := copies["vm/111"]; c.DeviceKey != "" {
		t.Errorf("vm/111 %+v", c)
	}
}

func TestBackupJobEnabled(t *testing.T) {
	raw := load(t)
	for _, tc := range []struct {
		job     string
		enabled bool
	}{
		{`{"id":"daily","all":1,"enabled":"0","next-run":"1798333200"}`, false},
		{`{"id":"daily","all":1,"enabled":"1"}`, true},
		{`{"id":"daily","all":1,"enabled":0}`, false},
		{`{"id":"daily","all":1,"enabled":1}`, true},
		{`{"id":"daily","all":1,"enabled":null}`, true},
		{`{"id":"daily","all":1}`, true},
	} {
		raw[FileBackupJobs] = []byte(`{"data":[` + tc.job + `]}`)
		snap, err := Parse("pve", raw)
		if err != nil {
			t.Errorf("%s: %v", tc.job, err)
			continue
		}
		if len(snap.Backups) != 1 {
			t.Fatalf("%s: got %d backup records", tc.job, len(snap.Backups))
		}
		b := snap.Backups[0]
		if len(b.Jobs) != 1 || b.Jobs[0].Enabled != tc.enabled || len(b.Protect) == 0 {
			t.Errorf("%s: jobs %+v, targets %d", tc.job, b.Jobs, len(b.Protect))
		}
		for _, p := range b.Protect {
			if p.Covered != tc.enabled {
				t.Errorf("%s: %s covered = %v", tc.job, p.Target, p.Covered)
			}
		}
		jobs, _ := healthByKey(snap)["backup/vzdump"].Detail["jobs"].([]map[string]any)
		if len(jobs) != 1 || jobs[0]["enabled"] != tc.enabled {
			t.Errorf("%s: health jobs = %v", tc.job, jobs)
		}
	}
	raw[FileBackupJobs] = []byte(`{"data":[{"id":"daily","enabled":"unknown"}]}`)
	if _, err := Parse("pve", raw); err == nil {
		t.Error("invalid enabled value accepted")
	}
}

// The newest run failed for one guest: the job failed, the guest's copy says
// so and keeps its last good one.
func TestParseBackupsFailedRun(t *testing.T) {
	raw := load(t)
	node := "dev-02"
	var tasks Tasks
	if err := json.Unmarshal(raw[BackupTasksFile(node)], &tasks); err != nil {
		t.Fatal(err)
	}
	newest := runsToRead(tasks.Data)[0]
	f := VzdumpRunFile(node, newest.StartTime)
	var r VzdumpRun
	if err := json.Unmarshal(raw[f], &r); err != nil {
		t.Fatal(err)
	}
	r.Status = "job errors"
	for i := range r.Guests {
		if r.Guests[i].VMID == 117 {
			r.Guests[i].OK, r.Guests[i].Error = false, "start failed: got timeout"
		}
	}
	raw[f], _ = json.Marshal(r)
	for i := range tasks.Data {
		if tasks.Data[i].StartTime == newest.StartTime {
			tasks.Data[i].Status = "job errors"
		}
	}
	raw[BackupTasksFile(node)], _ = json.Marshal(tasks)
	snap, err := Parse("pve", raw)
	if err != nil {
		t.Fatal(err)
	}
	b := snap.Backups[0]
	j := b.Jobs[0]
	if j.LastStatus != model.BackupFailed || len(j.Failed) != 1 || !strings.Contains(j.Failed[0], "vm/117") ||
		!strings.HasPrefix(j.LastError, "1 of ") || j.LastSuccess == nil || !j.LastSuccess.Before(*j.LastRun) {
		t.Errorf("job %+v", j)
	}
	for _, c := range b.Copies {
		if c.Target == "vm/117" && (c.LastStatus != model.BackupFailed || c.LastError != "start failed: got timeout" ||
			c.LastSuccess == nil || !c.LastSuccess.Before(*c.LastRun)) {
			t.Errorf("vm/117 %+v", c)
		}
	}
}

// A job that selects one guest and fails because its storage won't activate:
// the task carries the VMID and its log never names a guest.
func TestParseBackupsFailedBeforeAnyGuest(t *testing.T) {
	raw := load(t)
	node := "dev-02"
	var tasks Tasks
	if err := json.Unmarshal(raw[BackupTasksFile(node)], &tasks); err != nil {
		t.Fatal(err)
	}
	prev := runsToRead(tasks.Data)[0]
	const msg = "could not activate storage 'backup-off': directory is expected to be a mount point but is not mounted"
	task := wireTask{UPID: "UPID:x", ID: "117", Type: "vzdump", Status: msg, StartTime: prev.StartTime + 86400, EndTime: prev.StartTime + 86400}
	tasks.Data = append(tasks.Data, task)
	raw[BackupTasksFile(node)], _ = json.Marshal(tasks)
	out, err := summarizeLog(task, []byte(`{"data":[{"n":1,"t":"TASK ERROR: could not activate storage 'backup-off'"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	raw[VzdumpRunFile(node, task.StartTime)] = out

	parse := func() model.BackupInfo {
		snap, err := Parse("pve", raw)
		if err != nil {
			t.Fatal(err)
		}
		return snap.Backups[0]
	}
	// In no job that selects only this guest: a one-off. Its copy still failed.
	b := parse()
	if j := b.Jobs[0]; j.LastStatus == model.BackupFailed {
		t.Errorf("one-off changed the job: %+v", j)
	}
	found := false
	for _, c := range b.Copies {
		if c.Target == "vm/117" {
			found = true
			if c.LastStatus != model.BackupFailed || !strings.HasPrefix(c.LastError, "could not activate storage") || c.LastSuccess == nil {
				t.Errorf("vm/117 %+v", c)
			}
		}
	}
	if !found {
		t.Error("no copy for vm/117")
	}

	// The same task, run by a job for just that guest: the job failed.
	var jobs map[string][]map[string]any
	if err := json.Unmarshal(raw[FileBackupJobs], &jobs); err != nil {
		t.Fatal(err)
	}
	jobs["data"] = append(jobs["data"], map[string]any{"id": "backup-one", "type": "vzdump", "storage": "backup-off", "vmid": "117", "enabled": 1})
	raw[FileBackupJobs], _ = json.Marshal(jobs)
	b = parse()
	j := b.Jobs[len(b.Jobs)-1]
	if j.ID != "vzdump:"+node || j.LastStatus != model.BackupFailed || len(j.Failed) != 1 || !strings.Contains(j.Failed[0], "vm/117") {
		t.Errorf("job %+v", j)
	}
	// Other guests aren't judged by a run that never included them.
	for _, p := range b.Protect {
		if p.JobRun != nil && p.JobRun.Unix() == task.StartTime {
			t.Errorf("%s judged by the one-guest run", p.Target)
		}
	}
}

func TestSizeBytes(t *testing.T) {
	for in, want := range map[string]int64{"1.09GB": 1090000000, "714MB": 714000000, "512KB": 512000, "": 0, "x": 0} {
		if got := sizeBytes(in); got != want {
			t.Errorf("%q = %d", in, got)
		}
	}
}
