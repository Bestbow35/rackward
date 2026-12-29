package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Health raw files (M7). Per node, under nodes/<node>/.
const (
	FileBackupJobs  = "cluster/backup.json"
	FileNotBackedUp = "cluster/not-backed-up.json"
)

// DisksFile is a node's /disks/list (disks with SMART verdict and wearout).
func DisksFile(node string) string { return path.Join("nodes", node, "disks", "list.json") }

// SmartFile is one disk's /disks/smart.
func SmartFile(node, dev string) string {
	return path.Join("nodes", node, "disks", "smart", dev+".json")
}

// ZFSFile is a node's /disks/zfs (pool list).
func ZFSFile(node string) string { return path.Join("nodes", node, "disks", "zfs.json") }

// ZFSPoolFile is one pool's /disks/zfs/<pool> (state, scan, vdev tree).
func ZFSPoolFile(node, pool string) string {
	return path.Join("nodes", node, "disks", "zfs", pool+".json")
}

// StorageFile is a node's /storage (every storage with its usage).
func StorageFile(node string) string { return path.Join("nodes", node, "storage.json") }

// TimeFile is a node's /time: its timezone (zpool prints local times).
func TimeFile(node string) string { return path.Join("nodes", node, "time.json") }

// AptFile is a node's pending package updates (/apt/update: the list from
// the node's last own apt check; reading it doesn't start one). M19.
func AptFile(node string) string { return path.Join("nodes", node, "apt-update.json") }

// BackupTasksFile is a node's recent vzdump tasks.
func BackupTasksFile(node string) string { return path.Join("nodes", node, "tasks-vzdump.json") }

// fetchHealth reads one node's disks, SMART, ZFS pools, storage and backup
// tasks. Disk list, pools, storage and tasks must all answer, or the node's
// health isn't read this time (its stored health stays). A single SMART or
// pool detail read that fails only loses that detail.
func (c *Collector) fetchHealth(ctx context.Context, node string) (collector.Raw, error) {
	n := "/nodes/" + url.PathEscape(node)
	raw := collector.Raw{}
	var mu sync.Mutex
	var wg safe.Group
	var firstErr error
	for _, e := range []struct{ file, path string }{
		{DisksFile(node), n + "/disks/list"},
		{ZFSFile(node), n + "/disks/zfs"},
		{StorageFile(node), n + "/storage"},
		{BackupTasksFile(node), n + "/tasks?typefilter=vzdump&limit=30"},
		{TimeFile(node), n + "/time"},
	} {
		wg.Go(func() {
			b, err := c.getSlow(ctx, e.path)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			raw[e.file] = b
		})
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	var disks Disks
	if err := json.Unmarshal(raw[DisksFile(node)], &disks); err != nil {
		return nil, fmt.Errorf("%s: %w", DisksFile(node), err)
	}
	var pools ZFSList
	if err := json.Unmarshal(raw[ZFSFile(node)], &pools); err != nil {
		return nil, fmt.Errorf("%s: %w", ZFSFile(node), err)
	}
	type job struct {
		file, path string
		conv       func([]byte) ([]byte, error) // nil = keep the answer as is
	}
	var jobs []job
	for _, d := range disks.Data {
		if dev := strings.TrimPrefix(d.DevPath, "/dev/"); dev != "" && dev != d.DevPath {
			jobs = append(jobs, job{SmartFile(node, dev), n + "/disks/smart?disk=" + url.QueryEscape(d.DevPath), nil})
		}
	}
	for _, p := range pools.Data {
		jobs = append(jobs, job{ZFSPoolFile(node, p.Name), n + "/disks/zfs/" + url.PathEscape(p.Name), nil})
	}
	// The newest vzdump runs' logs (M18): each guest's last backup.
	var tasks Tasks
	if err := json.Unmarshal(raw[BackupTasksFile(node)], &tasks); err != nil {
		return nil, fmt.Errorf("%s: %w", BackupTasksFile(node), err)
	}
	for _, t := range runsToRead(tasks.Data) {
		jobs = append(jobs, job{VzdumpRunFile(node, t.StartTime), n + "/tasks/" + url.PathEscape(t.UPID) + "/log?limit=20000",
			func(b []byte) ([]byte, error) { return summarizeLog(t, b) }})
	}
	sem := make(chan struct{}, 4)
	for _, j := range jobs {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			b, err := c.getSlow(ctx, j.path)
			if err == nil && j.conv != nil {
				b, err = j.conv(b)
			}
			if err != nil {
				c.log.Debug("proxmox: health detail not read", "collector", c.name, "file", j.file, "err", err)
				return
			}
			mu.Lock()
			raw[j.file] = b
			mu.Unlock()
		})
	}
	wg.Wait()
	return raw, ctx.Err()
}

// parseHealth turns one node's health files into health items. ok=false when
// the node's health wasn't read this time.
func parseHealth(snap *collector.Snapshot, key, node string, raw collector.Raw, jobs *BackupJobs, notBacked int) (bool, error) {
	b, ok := raw[DisksFile(node)]
	if !ok {
		return false, nil
	}
	var disks Disks
	if err := json.Unmarshal(b, &disks); err != nil {
		return false, fmt.Errorf("proxmox %s: %w", DisksFile(node), err)
	}
	for _, d := range disks.Data {
		snap.Health = append(snap.Health, diskHealth(key, node, d, raw))
	}

	var pools ZFSList
	if err := decode(raw, ZFSFile(node), &pools); err != nil {
		return false, err
	}
	loc := nodeLocation(raw, node)
	for _, p := range pools.Data {
		h := model.Health{DeviceKey: key, Kind: model.HealthPool, Name: p.Name, Source: Kind,
			Status: health.FromZFS(p.Health), Detail: map[string]any{"size": p.Size, "alloc": p.Alloc, "free": p.Free, "frag": p.Frag}}
		if p.Size > 0 {
			h.UsedPct = pctOf(float64(p.Alloc), float64(p.Size))
		}
		if h.Status != model.HealthOK {
			h.Reasons = append(h.Reasons, "pool "+p.Health)
		}
		if b, ok := raw[ZFSPoolFile(node, p.Name)]; ok {
			var x ZFSPool
			if err := json.Unmarshal(b, &x); err != nil {
				return false, fmt.Errorf("proxmox %s: %w", ZFSPoolFile(node, p.Name), err)
			}
			zfsDetail(&h, &x.Data, loc)
		}
		snap.Health = append(snap.Health, h)
	}

	var st Storage
	if err := decode(raw, StorageFile(node), &st); err != nil {
		return false, err
	}
	for _, s := range st.Data {
		if s.Enabled == 0 {
			continue
		}
		h := model.Health{DeviceKey: key, Kind: model.HealthStorage, Name: s.Storage, Source: Kind, Status: model.HealthOK,
			Detail: map[string]any{"type": s.Type, "content": s.Content, "shared": s.Shared == 1, "total": s.Total, "used": s.Used, "avail": s.Avail}}
		if s.Total > 0 {
			h.UsedPct = pctOf(float64(s.Used), float64(s.Total))
		}
		if s.Active == 0 {
			h.Status, h.Reasons = model.HealthDegraded, []string{"not active (unreachable or unmounted)"}
		}
		snap.Health = append(snap.Health, h)
	}

	var tasks Tasks
	if err := decode(raw, BackupTasksFile(node), &tasks); err != nil {
		return false, err
	}
	if h, ok := backupHealth(key, node, tasks.Data, jobs, notBacked); ok {
		snap.Health = append(snap.Health, h)
	}
	return true, nil
}

func diskHealth(key, node string, d wireDisk, raw collector.Raw) model.Health {
	dev := strings.TrimPrefix(d.DevPath, "/dev/")
	h := model.Health{DeviceKey: key, Kind: model.HealthDisk, Name: dev, Source: Kind,
		Detail: map[string]any{"model": strings.TrimSpace(d.Vendor + " " + d.Model), "serial": d.Serial, "size": d.Size,
			"type": d.Type, "used": d.Used, "smart": d.Health}}
	switch strings.ToUpper(strings.TrimSpace(d.Health)) {
	case "PASSED", "OK":
		h.Status = model.HealthOK
	case "", "UNKNOWN":
		h.Status = model.HealthUnknown
	default:
		h.Status, h.Reasons = model.HealthDegraded, []string{"SMART " + d.Health}
	}
	if n, err := strconv.ParseFloat(string(d.Wearout), 64); err == nil {
		h.LifeLeftPct = &n
	}
	if b, ok := raw[SmartFile(node, dev)]; ok {
		var s Smart
		if json.Unmarshal(b, &s) == nil {
			smartDetail(&h, &s.Data)
		}
	} else {
		h.Partial = true
	}
	return h
}

// ATA attributes worth showing (and the counters that mean trouble when > 0).
var ataShown = map[int]string{5: "reallocated", 9: "power_on_hours", 187: "uncorrectable", 194: "temp", 190: "temp",
	197: "pending", 198: "offline_uncorrectable", 231: "life_left", 233: "media_wearout"}

var (
	reTemp    = regexp.MustCompile(`(?mi)^(?:Current Drive Temperature|Temperature):\s+(\d+)\s*(?:C|Celsius)`)
	reDefects = regexp.MustCompile(`(?mi)^Elements in grown defect list:\s+(\d+)`)
	reMediaEr = regexp.MustCompile(`(?mi)^Media and Data Integrity Errors:\s+(\d+)`)
	reHours   = regexp.MustCompile(`(?mi)^(?:Accumulated power on time, hours:minutes\s+(\d+):\d+|Power On Hours:\s+([\d,]+))`)
)

func smartDetail(h *model.Health, s *wireSmart) {
	attrs := map[string]any{}
	bad := func(name string, n int) {
		if n > 0 {
			h.Reasons = append(h.Reasons, fmt.Sprintf("%d %s sectors", n, name))
			h.Status = h.Status.Worse(model.HealthWarning)
		}
	}
	for _, a := range s.Attributes {
		id, _ := strconv.Atoi(strings.TrimSpace(a.ID))
		name, ok := ataShown[id]
		if !ok {
			continue
		}
		raw, _ := strconv.Atoi(strings.Fields(a.Raw + " 0")[0])
		attrs[name] = raw
		switch id {
		case 194, 190:
			t := float64(raw)
			if h.TempC == nil && t > 0 && t < 120 {
				h.TempC = &t
			}
		case 5:
			bad("reallocated", raw)
		case 197:
			bad("pending", raw)
		case 198:
			bad("uncorrectable", raw)
		}
	}
	if m := reTemp.FindStringSubmatch(s.Text); m != nil {
		t, _ := strconv.ParseFloat(m[1], 64)
		h.TempC = &t
	}
	if m := reDefects.FindStringSubmatch(s.Text); m != nil {
		n, _ := strconv.Atoi(m[1])
		attrs["grown_defects"] = n
		bad("grown defect", n)
	}
	if m := reMediaEr.FindStringSubmatch(s.Text); m != nil {
		n, _ := strconv.Atoi(m[1])
		attrs["media_errors"] = n
		if n > 0 {
			h.Reasons = append(h.Reasons, fmt.Sprintf("%d media errors", n))
			h.Status = h.Status.Worse(model.HealthWarning)
		}
	}
	if m := reHours.FindStringSubmatch(s.Text); m != nil {
		v := m[1] + m[2]
		n, _ := strconv.Atoi(strings.ReplaceAll(v, ",", ""))
		attrs["power_on_hours"] = n
	}
	if len(attrs) > 0 {
		h.Detail["attributes"] = attrs
	}
}

// reScrubDone: "scrub repaired 0B in 00:01:13 with 0 errors on Sun Nov  8 00:25:15 2026".
var reScrubDone = regexp.MustCompile(`^(scrub|resilver(?:ed)?) repaired \S+ in \S+ with (\d+) errors on (.+)$`)

// zfsDetail adds a pool's scan state and vdev problems (from /disks/zfs/<pool>).
func zfsDetail(h *model.Health, p *wireZFSPool, loc *time.Location) {
	if p.State != "" {
		h.Status = health.FromZFS(p.State)
		h.Reasons = nil
		if h.Status != model.HealthOK {
			h.Reasons = append(h.Reasons, "pool "+p.State)
		}
	}
	h.Detail["scan"] = p.Scan
	h.Detail["errors"] = p.Errors
	scan := strings.TrimSpace(p.Scan)
	switch {
	case strings.Contains(scan, "resilver in progress"):
		h.Detail["resilvering"] = true
		h.Status = h.Status.Worse(model.HealthWarning)
		h.Reasons = append(h.Reasons, "resilvering")
	case strings.Contains(scan, "scrub in progress"):
		h.Detail["scrubbing"] = true
	}
	if m := reScrubDone.FindStringSubmatch(scan); m != nil {
		// zpool prints the node's local time, single spaces after Fields/Join.
		if t, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(strings.Fields(m[3]), " "), loc); err == nil && m[1] == "scrub" {
			t = t.UTC()
			h.LastScrub = &t
		}
		if n, _ := strconv.Atoi(m[2]); n > 0 {
			h.Status = h.Status.Worse(model.HealthWarning)
			h.Reasons = append(h.Reasons, fmt.Sprintf("last %s found %d errors", m[1], n))
		}
	}
	if e := strings.TrimSpace(p.Errors); e != "" && !strings.HasPrefix(e, "No known data errors") {
		h.Status = h.Status.Worse(model.HealthDegraded)
		h.Reasons = append(h.Reasons, e)
	}
	var bad []string
	var walk func(v *wireVdev)
	walk = func(v *wireVdev) {
		if v.Leaf == 1 {
			if st := health.FromZFS(v.State); st != model.HealthOK {
				bad = append(bad, v.Disk+" "+v.State)
			} else if v.Read+v.Write+v.Cksum > 0 {
				bad = append(bad, fmt.Sprintf("%s %d read / %d write / %d checksum errors", v.Disk, v.Read, v.Write, v.Cksum))
				h.Status = h.Status.Worse(model.HealthWarning)
			}
		}
		for i := range v.Children {
			walk(&v.Children[i])
		}
	}
	for i := range p.Children {
		walk(&p.Children[i])
	}
	if len(bad) > 0 {
		h.Reasons = append(h.Reasons, bad...)
	}
}

// backupHealth grades a node's backups by its newest finished vzdump task.
// Tasks don't name the job that started them, so this is one item per node
// ("vzdump"), with the cluster's jobs for this node listed in the detail.
func backupHealth(key, node string, tasks []wireTask, jobs *BackupJobs, notBacked int) (model.Health, bool) {
	var mine []map[string]any
	if jobs != nil {
		for _, j := range jobs.Data {
			if j.Type != "" && j.Type != "vzdump" {
				continue
			}
			if j.Node != "" && j.Node != node {
				continue
			}
			x := map[string]any{"id": j.ID, "schedule": j.Schedule, "storage": j.Storage, "enabled": j.Enabled == nil || *j.Enabled != 0}
			if j.NextRun > 0 {
				x["next_run"] = time.Unix(int64(j.NextRun), 0).UTC()
			}
			mine = append(mine, x)
		}
	}
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].StartTime > tasks[j].StartTime })
	var last *wireTask
	var lastOK time.Time
	for i := range tasks {
		t := &tasks[i]
		if t.EndTime == 0 || t.Status == "" {
			continue // still running
		}
		if last == nil {
			last = t
		}
		if lastOK.IsZero() && (t.Status == "OK" || strings.HasPrefix(t.Status, "WARNINGS")) {
			lastOK = time.Unix(t.EndTime, 0).UTC()
		}
	}
	if last == nil && len(mine) == 0 {
		return model.Health{}, false // no backups set up here
	}
	h := model.Health{DeviceKey: key, Kind: model.HealthBackup, Name: "vzdump", Source: Kind, Status: model.HealthUnknown,
		LastSuccess: &lastOK, Detail: map[string]any{"jobs": mine, "not_backed_up": notBacked}}
	if last != nil {
		h.Detail["last_run"] = time.Unix(last.StartTime, 0).UTC()
		h.Detail["last_status"] = last.Status
		switch {
		case last.Status == "OK":
			h.Status = model.HealthOK
		case strings.HasPrefix(last.Status, "WARNINGS"):
			h.Status, h.Reasons = model.HealthWarning, []string{"last backup: " + strings.ToLower(last.Status)}
		default:
			h.Status, h.Reasons = model.HealthDegraded, []string{"last backup failed: " + last.Status}
		}
	} else {
		h.Reasons = []string{"no backup has run yet"}
	}
	if notBacked > 0 {
		h.Reasons = append(h.Reasons, fmt.Sprintf("%d guests in no backup job", notBacked))
	}
	return h, true
}

// nodeLocation is the node's timezone (UTC when unknown).
func nodeLocation(raw collector.Raw, node string) *time.Location {
	var t NodeTime
	if b, ok := raw[TimeFile(node)]; ok && json.Unmarshal(b, &t) == nil && t.Data.Timezone != "" {
		if loc, err := time.LoadLocation(t.Data.Timezone); err == nil {
			return loc
		}
	}
	return time.UTC
}

func pctOf(a, b float64) *float64 {
	v := a / b * 100
	return &v
}
