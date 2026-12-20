package proxmox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func healthByKey(snap *collector.Snapshot) map[string]model.Health {
	out := map[string]model.Health{}
	for _, h := range snap.Health {
		out[h.Key()] = h
	}
	return out
}

// M7: the recording's disks, pools, storage and backups.
func TestParseHealth(t *testing.T) {
	snap, err := Parse("pve", load(t))
	if err != nil {
		t.Fatal(err)
	}
	node := snap.Devices[0].Key
	if len(snap.HealthRead) != 3 || snap.HealthRead[0] != node {
		t.Fatalf("health read = %v", snap.HealthRead)
	}
	hs := healthByKey(snap)
	count := map[model.HealthKind]int{}
	for _, h := range snap.Health {
		count[h.Kind]++
		if h.Kind == model.HealthFilesystem { // two running VMs without the agent: TestGuestDisks
			continue
		}
		if h.DeviceKey != node || h.Source != Kind {
			t.Errorf("%s: device %q source %q", h.Key(), h.DeviceKey, h.Source)
		}
		if h.Status != model.HealthOK {
			t.Errorf("%s: %s %v (the lab is healthy)", h.Key(), h.Status, h.Reasons)
		}
	}
	if count[model.HealthDisk] != 10 || count[model.HealthPool] != 2 || count[model.HealthStorage] != 8 || count[model.HealthBackup] != 1 {
		t.Errorf("counts = %v", count)
	}
	// SAS SSD: endurance from the list, temperature from smartctl's text.
	if d := hs["disk/sdi"]; d.LifeLeftPct == nil || *d.LifeLeftPct != 91 || d.TempC == nil || *d.TempC != 38 {
		t.Errorf("sdi = %+v", d)
	}
	// SATA SSD: "N/A" wearout, temperature from ATA attribute 194.
	if d := hs["disk/sda"]; d.LifeLeftPct != nil || d.TempC == nil || d.Detail["smart"] != "PASSED" {
		t.Errorf("sda = %+v", d)
	}
	p := hs["pool/rpool"]
	// "Sun Nov  8 00:25:15 2026" on a node eight hours behind UTC (Etc/GMT+8).
	if p.LastScrub == nil || !p.LastScrub.Equal(time.Date(2026, 11, 8, 8, 25, 15, 0, time.UTC)) || p.UsedPct == nil {
		t.Errorf("rpool = %+v", p)
	}
	if s := hs["storage/local"]; s.UsedPct == nil || *s.UsedPct < 1 || *s.UsedPct > 10 {
		t.Errorf("local = %+v", s)
	}
	if s := hs["storage/iSCSI_SSD_FAST"]; s.UsedPct != nil {
		t.Errorf("a storage without a size has no usage: %+v", s)
	}
	b := hs["backup/vzdump"]
	if b.LastSuccess == nil || b.LastSuccess.IsZero() || b.Detail["last_status"] != "OK" {
		t.Errorf("backup = %+v", b)
	}
	if jobs, _ := b.Detail["jobs"].([]map[string]any); len(jobs) != 1 || jobs[0]["schedule"] != "sun 01:00" {
		t.Errorf("jobs = %v", b.Detail["jobs"])
	}
}

// What the source says is broken comes through as degraded, with why.
func TestParseHealthProblems(t *testing.T) {
	raw := load(t)
	node := ""
	for f := range raw {
		if strings.HasSuffix(f, "/disks/list.json") {
			node = strings.Split(f, "/")[1]
		}
	}
	set := func(file string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		raw[file] = b
	}
	set(DisksFile(node), map[string]any{"data": []map[string]any{
		{"devpath": "/dev/sda", "health": "FAILED!", "model": "X", "type": "hdd"},
		{"devpath": "/dev/sdb", "health": "PASSED", "wearout": 7, "type": "ssd"},
	}})
	delete(raw, SmartFile(node, "sda"))
	set(SmartFile(node, "sdb"), map[string]any{"data": map[string]any{"type": "ata", "health": "PASSED", "attributes": []map[string]any{
		{"id": "  5", "raw": "12"}, {"id": "194", "raw": "41 (Min/Max 20/50)"},
	}}})
	set(ZFSFile(node), map[string]any{"data": []map[string]any{{"name": "rpool", "health": "DEGRADED", "size": 100, "alloc": 50}}})
	set(ZFSPoolFile(node, "rpool"), map[string]any{"data": map[string]any{"name": "rpool", "state": "DEGRADED",
		"scan": "resilver in progress since Sun Nov 22 10:00:00 2026", "errors": "No known data errors",
		"children": []map[string]any{{"name": "rpool", "state": "DEGRADED", "leaf": 0, "children": []map[string]any{
			{"name": "mirror-0", "state": "DEGRADED", "leaf": 0, "children": []map[string]any{
				{"name": "ata-DISK_A", "state": "ONLINE", "leaf": 1},
				{"name": "ata-DISK_B", "state": "REMOVED", "leaf": 1},
			}}}}}}})
	set(StorageFile(node), map[string]any{"data": []map[string]any{
		{"storage": "nfs", "type": "nfs", "enabled": 1, "active": 0, "total": 0},
		{"storage": "off", "type": "dir", "enabled": 0, "active": 0},
	}})
	set(BackupTasksFile(node), map[string]any{"data": []map[string]any{
		{"type": "vzdump", "status": "job errors", "starttime": 2000, "endtime": 2100},
		{"type": "vzdump", "status": "OK", "starttime": 1000, "endtime": 1100},
		{"type": "vzdump", "starttime": 3000}, // running
	}})
	snap, err := Parse("pve", raw)
	if err != nil {
		t.Fatal(err)
	}
	hs := healthByKey(snap)
	if d := hs["disk/sda"]; d.Status != model.HealthDegraded || d.Reasons[0] != "SMART FAILED!" {
		t.Errorf("sda = %+v", d)
	}
	if d := hs["disk/sdb"]; d.Status != model.HealthWarning || d.TempC == nil || *d.TempC != 41 || *d.LifeLeftPct != 7 ||
		!strings.Contains(strings.Join(d.Reasons, ";"), "12 reallocated sectors") {
		t.Errorf("sdb = %+v", d)
	}
	p := hs["pool/rpool"]
	if p.Status != model.HealthDegraded || p.Detail["resilvering"] != true {
		t.Errorf("rpool = %+v", p)
	}
	if why := strings.Join(p.Reasons, "; "); !strings.Contains(why, "pool DEGRADED") || !strings.Contains(why, "ata-DISK_B REMOVED") ||
		!strings.Contains(why, "resilvering") {
		t.Errorf("rpool reasons = %q", why)
	}
	if s := hs["storage/nfs"]; s.Status != model.HealthDegraded {
		t.Errorf("inactive storage = %+v", s)
	}
	if _, ok := hs["storage/off"]; ok {
		t.Error("a disabled storage is not reported")
	}
	b := hs["backup/vzdump"]
	if b.Status != model.HealthDegraded || b.LastSuccess == nil || !b.LastSuccess.Equal(time.Unix(1100, 0)) {
		t.Errorf("backup = %+v", b)
	}
}

// Health is read only when due, and a slow health endpoint costs the
// health read, never the inventory.
func TestCollectHealthWhenDue(t *testing.T) {
	raw := load(t)
	slow := make(chan struct{})
	defer close(slow)
	var storageSlow bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/api2/json/")
		switch {
		case strings.HasSuffix(p, "/disks/smart"):
			p = path.Join(p, path.Base(r.URL.Query().Get("disk")))
		case strings.HasSuffix(p, "/tasks"):
			p += "-vzdump"
		case strings.HasSuffix(p, "/apt/update"):
			p = strings.TrimSuffix(p, "/apt/update") + "/apt-update"
		case strings.HasSuffix(p, "/time") && !strings.HasPrefix(p, "cluster"):
		case p == "cluster/backup-info/not-backed-up":
			p = "cluster/not-backed-up"
		case strings.HasSuffix(p, "/storage") && storageSlow:
			select {
			case <-slow:
			case <-r.Context().Done():
			}
			return
		}
		b, ok := raw[p+".json"]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c, err := New(config.Proxmox{Common: config.Common{Name: "pve", URL: srv.URL, Insecure: true}, TokenID: "x", TokenSecret: "y"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil || len(snap.Health) != 0 || len(snap.HealthRead) != 0 {
		t.Fatalf("not due: err %v, %d health items", err, len(snap.Health))
	}
	snap, err = c.Collect(collector.WithHealth(context.Background(), nil))
	if err != nil || len(snap.Health) != 23 || len(snap.Warnings) != 0 || len(snap.Updates) != 1 {
		t.Fatalf("due: err %v, %d health items, warnings %v, updates %v", err, len(snap.Health), snap.Warnings, snap.Updates)
	}

	storageSlow = true
	ctx, cancel := context.WithTimeout(context.Background(), healthMargin+2*time.Second)
	defer cancel()
	snap, err = c.Collect(collector.WithHealth(ctx, nil))
	if err != nil {
		t.Fatalf("a slow health read failed the collection: %v", err)
	}
	if len(snap.Guests) != 24 || len(snap.HealthRead) != 0 || len(snap.Warnings) != 1 || !strings.Contains(snap.Warnings[0], "health not read") {
		t.Errorf("guests %d, health read %v, warnings %v", len(snap.Guests), snap.HealthRead, snap.Warnings)
	}
}
