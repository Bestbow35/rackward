package proxmox

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Backups (M18, decision 0033): the cluster's vzdump jobs, and each guest's
// newest backup from the node's last vzdump task logs. A read-only token
// can't list a storage's backup files (Proxmox wants VM.Backup or
// Datastore.AllocateSpace for that), but it reads task logs, which name every
// guest's result.

// maxRuns is how many recent vzdump tasks' logs are read per node.
const maxRuns = 6

// VzdumpRunFile is one vzdump task's per-guest results, summarised from its
// log at fetch: the log is free text (a failing VM's whole kvm command line),
// so only what's parsed is kept.
func VzdumpRunFile(node string, start int64) string {
	return path.Join("nodes", node, "vzdump-runs", strconv.FormatInt(start, 10)+".json")
}

// VzdumpRun is one vzdump task: its status and each guest it backed up.
// Times are the node's local time, as the log prints them.
type VzdumpRun struct {
	Start   int64         `json:"start"`
	End     int64         `json:"end,omitempty"`
	Status  string        `json:"status"`            // the task's: OK | WARNINGS: n | job errors | …
	ID      string        `json:"id,omitempty"`      // a one-off backup's VMID ("" = a scheduled job)
	Storage string        `json:"storage,omitempty"` // --storage
	Guests  []VzdumpGuest `json:"guests"`
}

// VzdumpGuest is one guest's result in a vzdump run.
type VzdumpGuest struct {
	VMID     int    `json:"vmid"`
	Type     string `json:"type"` // lxc | qemu
	Name     string `json:"name,omitempty" scrub:"name"`
	Started  string `json:"started,omitempty"`  // "2026-11-22 01:00:09", node time
	Finished string `json:"finished,omitempty"` // end of a good or failed backup, node time
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty" scrub:"label"`
	Size     string `json:"size,omitempty"` // "1.09GB"
}

var (
	reStartJob = regexp.MustCompile(`--storage\s+'?([^\s']+)`)
	reStarting = regexp.MustCompile(`^INFO: Starting Backup of VM (\d+) \((lxc|qemu)\)`)
	reName     = regexp.MustCompile(`^INFO: (?:CT|VM) Name: (.+)$`)
	reStarted  = regexp.MustCompile(`^INFO: Backup started at (.+)$`)
	reFinished = regexp.MustCompile(`^INFO: Finished Backup of VM (\d+)`)
	reEndAt    = regexp.MustCompile(`^INFO: (?:Backup finished|Failed) at (.+)$`)
	reFailed   = regexp.MustCompile(`^ERROR: Backup of VM (\d+) failed - (.*)$`)
	reSize     = regexp.MustCompile(`^INFO: archive file size: (\S+)`)
	reCommand  = regexp.MustCompile(`command '.*' failed`)
)

// summarizeLog turns a vzdump task log (/nodes/<n>/tasks/<upid>/log) into a VzdumpRun.
func summarizeLog(t wireTask, b []byte) ([]byte, error) {
	var lg envelope[[]struct {
		T string `json:"t"`
	}]
	if err := json.Unmarshal(b, &lg); err != nil {
		return nil, err
	}
	run := VzdumpRun{Start: t.StartTime, End: t.EndTime, Status: t.Status, ID: t.ID, Guests: []VzdumpGuest{}}
	var cur *VzdumpGuest
	for _, l := range lg.Data {
		line := strings.TrimSpace(l.T)
		if strings.HasPrefix(line, "INFO: starting new backup job:") {
			if m := reStartJob.FindStringSubmatch(line); m != nil {
				run.Storage = m[1]
			}
			continue
		}
		if m := reStarting.FindStringSubmatch(line); m != nil {
			id, _ := strconv.Atoi(m[1])
			run.Guests = append(run.Guests, VzdumpGuest{VMID: id, Type: m[2]})
			cur = &run.Guests[len(run.Guests)-1]
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case reName.MatchString(line):
			cur.Name = reName.FindStringSubmatch(line)[1]
		case reStarted.MatchString(line):
			cur.Started = reStarted.FindStringSubmatch(line)[1]
		case reFinished.MatchString(line):
			cur.OK = true
		case reEndAt.MatchString(line):
			cur.Finished = reEndAt.FindStringSubmatch(line)[1]
		case reSize.MatchString(line):
			cur.Size = reSize.FindStringSubmatch(line)[1]
		case reFailed.MatchString(line):
			cur.OK = false
			cur.Error = shortError(reFailed.FindStringSubmatch(line)[2])
		}
	}
	return json.Marshal(run)
}

// shortError drops a quoted command line and keeps one short sentence.
func shortError(s string) string {
	s = reCommand.ReplaceAllString(s, "command failed")
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 160 {
		s = strings.TrimSpace(s[:157]) + "…"
	}
	return s
}

// runsToRead picks the newest finished vzdump tasks whose logs are read.
func runsToRead(tasks []wireTask) []wireTask {
	var out []wireTask
	for _, t := range tasks {
		if t.EndTime != 0 && t.Status != "" && t.UPID != "" {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTime > out[j].StartTime })
	if len(out) > maxRuns {
		out = out[:maxRuns]
	}
	return out
}

func runStatus(s string) string {
	switch {
	case s == "OK":
		return model.BackupOK
	case strings.HasPrefix(s, "WARNINGS"):
		return model.BackupWarning
	}
	return model.BackupFailed
}

func target(typ string, vmid int) string {
	if typ == "qemu" {
		return "vm/" + strconv.Itoa(vmid)
	}
	return "ct/" + strconv.Itoa(vmid)
}

// guestKey is the guest's device key in this snapshot.
func guestKey(typ string, vmid int) string { return fmt.Sprintf("%s:%d", typ, vmid) }

func vmidSet(s string) map[int]bool {
	out := map[int]bool{}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out[n] = true
		}
	}
	return out
}

// parseBackups builds a node's BackupInfo from the cluster's jobs, the
// guests in no job, the node's guests and its last vzdump runs. Only called
// when the node's health (and with it its tasks) was read.
func parseBackups(snap *collector.Snapshot, key, node string, raw collector.Raw, jobs *BackupJobs, notBacked map[int]bool,
	nbRead bool) error {
	loc := nodeLocation(raw, node)
	info := model.BackupInfo{DeviceKey: key, Kind: Kind, Source: snap.Collector, Name: node,
		Jobs: []model.BackupJob{}, Copies: []model.BackupCopy{}}
	if snap.Collector == "" {
		info.Source = Kind
	}

	type cover struct {
		enabled, all, pool bool
		ids, exclude       map[int]bool
	}
	var covers []cover
	if jobs != nil {
		for _, j := range jobs.Data {
			if (j.Type != "" && j.Type != "vzdump") || (j.Node != "" && j.Node != node) {
				continue
			}
			en := j.Enabled == nil || *j.Enabled != 0
			bj := model.BackupJob{ID: j.ID, Name: firstNonEmpty(j.Comment, j.ID), Type: model.JobBackup, Schedule: j.Schedule,
				Enabled: en, Dest: j.Storage, All: j.All != 0}
			c := cover{enabled: en, all: j.All != 0, pool: j.Pool != "", ids: vmidSet(j.VMID), exclude: vmidSet(j.Exclude)}
			for id := range c.exclude {
				bj.Exclude = append(bj.Exclude, strconv.Itoa(id))
			}
			for id := range c.ids {
				bj.Targets = append(bj.Targets, strconv.Itoa(id))
			}
			if j.Pool != "" {
				bj.Targets = append(bj.Targets, "pool "+j.Pool)
			}
			slices.Sort(bj.Exclude)
			slices.Sort(bj.Targets)
			if j.NextRun > 0 {
				t := time.Unix(j.NextRun, 0).UTC()
				bj.NextRun = &t
			}
			info.Jobs = append(info.Jobs, bj)
			covers = append(covers, c)
		}
	}
	covered := func(vmid int) bool {
		for _, c := range covers {
			if !c.enabled || c.exclude[vmid] {
				continue
			}
			if c.all || c.ids[vmid] || (c.pool && nbRead && !notBacked[vmid]) {
				return true
			}
		}
		return false
	}

	// Newest first: the first run that names a guest is its last attempt.
	var tasks Tasks
	if err := decode(raw, BackupTasksFile(node), &tasks); err != nil {
		return err
	}
	var runs []VzdumpRun
	read := 0
	want := runsToRead(tasks.Data)
	for _, t := range want {
		b, ok := raw[VzdumpRunFile(node, t.StartTime)]
		if !ok {
			continue
		}
		var r VzdumpRun
		if err := json.Unmarshal(b, &r); err != nil {
			return fmt.Errorf("proxmox %s: %w", VzdumpRunFile(node, t.StartTime), err)
		}
		runs = append(runs, r)
		read++
	}
	if read < len(want) {
		info.Missing = append(info.Missing, fmt.Sprintf("task logs: %d of %d read", read, len(want)))
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].Start > runs[j].Start })
	at := func(s string, fallback int64) *time.Time {
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc); err == nil {
			t = t.UTC()
			return &t
		}
		if fallback > 0 {
			t := time.Unix(fallback, 0).UTC()
			return &t
		}
		return nil
	}
	names := map[string]string{}
	for _, g := range snap.Guests {
		names[g.Key] = g.Name
	}
	copies := map[string]*model.BackupCopy{}
	var order []string
	// A task that failed before its log named a guest (its storage didn't
	// activate) still says which guest, when it was for one.
	for i := range runs {
		r := &runs[i]
		id, err := strconv.Atoi(r.ID)
		if err != nil || len(r.Guests) > 0 || runStatus(r.Status) != model.BackupFailed {
			continue
		}
		for _, typ := range []string{"lxc", "qemu"} {
			if n, ok := names[guestKey(typ, id)]; ok {
				r.Guests = []VzdumpGuest{{VMID: id, Type: typ, Name: n, Error: shortError(r.Status)}}
			}
		}
	}
	for _, r := range runs {
		for _, g := range r.Guests {
			tg := target(g.Type, g.VMID)
			c := copies[tg]
			if c == nil {
				c = &model.BackupCopy{Target: tg, Name: g.Name, Dest: r.Storage}
				// A VMID is reused after a guest is deleted: only a copy under
				// the guest's current name is that guest's.
				if n, ok := names[guestKey(g.Type, g.VMID)]; ok && (g.Name == "" || strings.EqualFold(n, g.Name)) {
					c.DeviceKey = guestKey(g.Type, g.VMID)
				}
				copies[tg] = c
				order = append(order, tg)
			}
			end := at(g.Finished, r.End)
			if c.LastRun == nil {
				c.LastRun, c.LastStatus = end, model.BackupOK
				if !g.OK {
					c.LastStatus, c.LastError = model.BackupFailed, firstNonEmpty(g.Error, "backup failed")
				}
			}
			if g.OK && c.LastSuccess == nil {
				c.LastSuccess, c.Size, c.Dest = end, sizeBytes(g.Size), r.Storage
			}
		}
	}
	for _, tg := range order {
		info.Copies = append(info.Copies, *copies[tg])
	}

	// The jobs' runs' result goes on the job when the node has exactly one
	// (tasks don't name their job); else on a "vzdump on <node>" entry. A task
	// for one guest is a job's run when a job selects just that guest; else
	// it's a one-off backup. lastAll is the newest run of the other jobs: it
	// says when a covered guest should have had a copy.
	oneGuestJob := func(r *VzdumpRun) bool {
		return slices.ContainsFunc(info.Jobs, func(j model.BackupJob) bool {
			return !j.All && len(j.Targets) == 1 && j.Targets[0] == r.ID && (r.Storage == "" || r.Storage == j.Dest)
		})
	}
	var last, lastOK, lastAll *VzdumpRun
	for i := range runs {
		r := &runs[i]
		if r.ID != "" && !oneGuestJob(r) {
			continue
		}
		if r.ID == "" && lastAll == nil {
			lastAll = r
		}
		if last == nil {
			last = r
		}
		if lastOK == nil && runStatus(r.Status) != model.BackupFailed {
			lastOK = r
		}
	}
	if last != nil || len(info.Jobs) > 0 {
		var j *model.BackupJob
		if len(info.Jobs) == 1 {
			j = &info.Jobs[0]
		} else if last != nil {
			info.Jobs = append(info.Jobs, model.BackupJob{ID: "vzdump:" + node, Name: "vzdump runs on " + node, Type: model.JobBackup,
				Enabled: true})
			j = &info.Jobs[len(info.Jobs)-1]
		}
		if j != nil && last != nil {
			t := time.Unix(last.End, 0).UTC()
			j.LastRun, j.LastStatus = &t, runStatus(last.Status)
			total := len(last.Guests)
			for _, g := range last.Guests {
				if !g.OK {
					j.Failed = append(j.Failed, firstNonEmpty(g.Name, "guest")+" ("+target(g.Type, g.VMID)+")")
				}
			}
			if j.LastStatus == model.BackupFailed {
				if len(j.Failed) > 0 {
					j.LastError = fmt.Sprintf("%d of %d guests failed", len(j.Failed), total)
				} else {
					j.LastError = last.Status
				}
			}
			if lastOK != nil {
				t := time.Unix(lastOK.End, 0).UTC()
				j.LastSuccess = &t
			}
		}
	}

	for _, g := range snap.Guests {
		if g.ParentKey != key || (g.GuestKind != model.GuestVM && g.GuestKind != model.GuestLXC) {
			continue
		}
		typ := "lxc"
		if g.GuestKind == model.GuestVM {
			typ = "qemu"
		}
		id, _ := strconv.Atoi(g.GuestID)
		t := model.BackupTarget{Target: target(typ, id), Name: g.Name, DeviceKey: g.Key, Covered: covered(id)}
		if t.Covered && lastAll != nil {
			r := time.Unix(lastAll.Start, 0).UTC()
			t.JobRun = &r
		}
		info.Protect = append(info.Protect, t)
	}
	snap.Backups = append(snap.Backups, info)
	return nil
}

// sizeBytes reads "1.09GB" / "714MB" / "512KB" (vzdump's archive size).
func sizeBytes(s string) int64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.ToUpper(s), "B"))
	if s == "" {
		return 0
	}
	mult := 1.0
	switch s[len(s)-1] {
	case 'K':
		mult = 1e3
	case 'M':
		mult = 1e6
	case 'G':
		mult = 1e9
	case 'T':
		mult = 1e12
	}
	if mult > 1 {
		s = s[:len(s)-1]
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int64(f * mult)
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
