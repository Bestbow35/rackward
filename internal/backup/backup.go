// Package backup judges what is protected (M18, decision 0033). Pure: it
// depends on model only, the caller passes the clock and the threshold.
//
// Each backup system reports what it should protect (a Proxmox node's guests,
// a NAS's datasets) and the newest copy of everything it holds. Assess pairs
// them: a guest counts its copies from any system (a PBS copy of "ct/101"
// protects the Proxmox guest 101), a dataset only its own NAS's.
package backup

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Statuses of a protected thing, best first.
const (
	StatusOK      = "ok"      // a good copy within max age
	StatusPending = "pending" // in a job, not copied yet (new: seen for less than max age)
	StatusLocal   = "local"   // only snapshots on the same pool
	StatusStale   = "stale"   // the last good copy is older than max age
	StatusFailed  = "failed"  // the newest attempt failed, or the newest copy failed verification
	StatusMissing = "missing" // no copy, or in a job that never made one
)

// Rank orders statuses for sorting: worse is higher.
func Rank(s string) int {
	return map[string]int{StatusOK: 0, StatusPending: 1, StatusLocal: 2, StatusStale: 3, StatusFailed: 4, StatusMissing: 5}[s]
}

// Ref is one copy counted for an item.
type Ref struct {
	Source      string     `json:"source"`
	Kind        string     `json:"kind"` // the system: proxmox | pbs | truenas…
	Job         string     `json:"job,omitempty"`
	Dest        string     `json:"dest,omitempty"`
	LastRun     *time.Time `json:"last_run,omitempty"`
	LastStatus  string     `json:"last_status,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	Count       int        `json:"count,omitempty"`
	Size        int64      `json:"size,omitempty"`
	Verified    string     `json:"verified,omitempty"`
	MaxAgeMin   int        `json:"-"`
}

// Item is one thing that should be protected, judged.
type Item struct {
	Key      string `json:"key"` // "guest:<device id>", else "<source>|<target>"
	Target   string `json:"target"`
	Name     string `json:"name,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
	// Origin is the source that lists it, System that source's kind and
	// HostID its device (the Proxmox node, the NAS).
	Origin      string     `json:"origin"`
	System      string     `json:"system"`
	HostID      string     `json:"host_id,omitempty"`
	Covered     bool       `json:"covered"`
	Status      string     `json:"status"`
	Reasons     []string   `json:"reasons"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	Copies      []Ref      `json:"copies"`
	// Ignored: the user said it needs no backup (decision 0135). The status
	// still says what is; nothing counts it or warns about it.
	Ignored bool `json:"ignored,omitempty"`
}

// Other is a copy no listed item claims: a host restic backs up, a PBS group
// of a guest on a Proxmox Rackward doesn't read.
type Other struct {
	model.BackupCopy
	Source string `json:"source"`
	Kind   string `json:"kind"`
}

// Assess judges every listed item. firstSeen gives when an item was first
// seen (zero = now), so a new guest in a job isn't "missing" before its
// first run. ignored are the keys of what needs no backup.
func Assess(infos []model.BackupInfo, now time.Time, maxAge time.Duration, firstSeen func(key, deviceID string) time.Time,
	ignored map[string]bool) ([]Item, []Other) {
	type at struct{ info, copy int }
	byDev := map[string][]at{}
	byTarget := map[string][]at{}
	for i := range infos {
		for j := range infos[i].Copies {
			c := &infos[i].Copies[j]
			if c.DeviceID != "" {
				byDev[c.DeviceID] = append(byDev[c.DeviceID], at{i, j})
			}
			byTarget[c.Target] = append(byTarget[c.Target], at{i, j})
		}
	}
	// A guest target string ("ct/101") names one guest only if no two listed
	// guests share it: two Proxmox clusters can both have a 101.
	listed := map[string]int{}
	for _, b := range infos {
		for _, t := range b.Protect {
			listed[t.Target]++
		}
	}
	used := map[at]bool{}
	var items []Item
	seen := map[string]bool{}
	for i, b := range infos {
		for _, t := range b.Protect {
			it := Item{Key: itemKey(b.Source, t), Target: t.Target, Name: t.Name, DeviceID: t.DeviceID, Origin: b.Source,
				System: b.Kind, HostID: b.DeviceID, Covered: t.Covered, Reasons: []string{}, Copies: []Ref{}}
			if seen[it.Key] {
				continue
			}
			seen[it.Key] = true
			it.Ignored = ignored[it.Key]
			var mine []at
			add := func(a at) {
				if !slices.Contains(mine, a) {
					mine = append(mine, a)
				}
			}
			if t.DeviceID != "" {
				for _, a := range byDev[t.DeviceID] {
					add(a)
				}
			}
			for _, a := range byTarget[t.Target] {
				c := &infos[a.info].Copies[a.copy]
				switch {
				case c.DeviceID != "" && t.DeviceID != "":
					continue // matched by device above (or another device's)
				case isGuest(t.Target):
					// A VMID is reused when a guest is deleted: a copy under
					// another name is the old guest's.
					if !sameName(c.Name, t.Name, listed[t.Target] > 1) {
						continue
					}
				case !isGuest(t.Target) && a.info != i:
					continue // a dataset or path is its own system's
				}
				add(a)
			}
			for _, a := range mine {
				used[a] = true
				c := infos[a.info].Copies[a.copy]
				it.Copies = append(it.Copies, Ref{Source: infos[a.info].Source, Kind: infos[a.info].Kind, Job: c.Job, Dest: c.Dest,
					LastRun: c.LastRun, LastStatus: c.LastStatus, LastError: c.LastError, LastSuccess: c.LastSuccess,
					Count: c.Count, Size: c.Size, Verified: c.Verified, MaxAgeMin: c.MaxAgeMin})
				it.Covered = it.Covered || infos[a.info].Kind == KindCheckIn // a script that runs by itself
			}
			fs := now
			if firstSeen != nil {
				if f := firstSeen(it.Key, it.DeviceID); !f.IsZero() {
					fs = f
				}
			}
			judge(&it, t, now, maxAge, fs)
			items = append(items, it)
		}
	}
	var others []Other
	for i, b := range infos {
		for j, c := range b.Copies {
			if !used[at{i, j}] {
				others = append(others, Other{BackupCopy: c, Source: b.Source, Kind: b.Kind})
			}
		}
	}
	slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.Key, b.Key) })
	return items, others
}

func itemKey(source string, t model.BackupTarget) string {
	if t.DeviceID != "" {
		return "guest:" + t.DeviceID
	}
	return source + "|" + t.Target
}

func isGuest(target string) bool {
	return strings.HasPrefix(target, "vm/") || strings.HasPrefix(target, "ct/")
}

// sameName: names that both exist must agree; when the target is ambiguous
// they must exist.
func sameName(a, b string, strict bool) bool {
	if a == "" || b == "" {
		return !strict
	}
	return strings.EqualFold(a, b)
}

func judge(it *Item, t model.BackupTarget, now time.Time, maxAge time.Duration, firstSeen time.Time) {
	var good, last *Ref
	for i := range it.Copies {
		c := &it.Copies[i]
		if c.LastSuccess != nil && !c.LastSuccess.IsZero() && (good == nil || c.LastSuccess.After(*good.LastSuccess)) {
			good = c
		}
		if c.LastRun != nil && !c.LastRun.IsZero() && (last == nil || c.LastRun.After(*last.LastRun)) {
			last = c
		}
	}
	if good != nil {
		maxAge = max(maxAge, time.Duration(good.MaxAgeMin)*time.Minute)
		ls := *good.LastSuccess
		it.LastSuccess = &ls
	}
	switch {
	case last != nil && last.LastStatus == model.BackupFailed && (good == nil || last.LastRun.After(*good.LastSuccess)):
		it.Status = StatusFailed
		why := "last backup failed"
		if last.LastError != "" {
			why += ": " + last.LastError
		}
		it.Reasons = append(it.Reasons, why)
	case good != nil && good.Verified == "failed":
		it.Status = StatusFailed
		it.Reasons = append(it.Reasons, "newest copy failed verification")
	case good != nil && now.Sub(*good.LastSuccess) <= maxAge:
		it.Status = StatusOK
	case good != nil:
		it.Status = StatusStale
		it.Reasons = append(it.Reasons, "last good backup "+Age(now.Sub(*good.LastSuccess))+" ago")
	case t.Covered && t.JobRun != nil && t.JobRun.After(firstSeen):
		it.Status = StatusMissing
		it.Reasons = append(it.Reasons, "in a backup job, but its last run ("+t.JobRun.UTC().Format("2 Jan")+") made no copy")
	case t.Covered && now.Sub(firstSeen) < maxAge:
		it.Status = StatusPending
		it.Reasons = append(it.Reasons, "in a backup job, not backed up yet")
	case t.Covered:
		it.Status = StatusMissing
		it.Reasons = append(it.Reasons, "in a backup job, but no copy on record")
	case t.LocalOnly:
		it.Status = StatusLocal
		it.Reasons = append(it.Reasons, "only snapshots on the same pool: they don't survive losing the pool")
	default:
		it.Status = StatusMissing
		it.Reasons = append(it.Reasons, "in no backup job")
	}
	if it.Status == StatusOK && !it.Covered {
		it.Reasons = append(it.Reasons, "in no backup job: only copies made by hand")
	}
}

// Age is a short human duration: "40 days", "3 h", "12 min".
func Age(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return strconv.Itoa(int(d.Hours()/24)) + " days"
	case d >= 2*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " h"
	default:
		return strconv.Itoa(int(d.Minutes())) + " min"
	}
}
