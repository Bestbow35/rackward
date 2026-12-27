package backup

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// KindCheckIn is the system name of the copies scripts tell about with a
// check-in link (decision 0157).
const KindCheckIn = "checkin"

// States of a check-in.
const (
	CheckInWaiting = "waiting" // never called, and not due yet
	CheckInOK      = "ok"
	CheckInFailed  = "failed" // the script said it failed
	CheckInLate    = "late"   // the call didn't come
)

// CheckInDue is when the next call is late: one interval and the allowance
// after the last call, or after the link was made.
func CheckInDue(c *model.CheckIn) time.Time {
	t := c.Created
	if c.LastAt != nil {
		t = *c.LastAt
	}
	return t.Add(time.Duration(c.EveryMin+c.LateMin) * time.Minute)
}

// CheckInState says how a check-in is. A missing call counts more than the
// last one having failed: it may not run at all any more.
func CheckInState(c *model.CheckIn, now time.Time) string {
	switch {
	case now.After(CheckInDue(c)):
		return CheckInLate
	case c.LastAt == nil:
		return CheckInWaiting
	case c.LastStatus == model.BackupFailed:
		return CheckInFailed
	}
	return CheckInOK
}

// WithCheckIns adds the check-ins that name a device to what the backup
// systems report, as copies of that device.
func WithCheckIns(infos []model.BackupInfo, list []model.CheckIn) []model.BackupInfo {
	in := model.BackupInfo{Kind: KindCheckIn, Source: "check-ins", Name: "Check-ins"}
	for _, c := range list {
		if c.DeviceID == "" || c.LastAt == nil {
			continue
		}
		cp := model.BackupCopy{Target: "checkin/" + strconv.FormatInt(c.ID, 10), Name: c.Name, DeviceID: c.DeviceID, Dest: c.Name,
			LastRun: c.LastAt, LastStatus: c.LastStatus, LastSuccess: c.LastOK, MaxAgeMin: c.EveryMin + c.LateMin}
		if c.LastStatus == model.BackupFailed {
			cp.LastError = c.Name + " said it failed" + exitCode(c.LastCode)
		}
		in.Copies = append(in.Copies, cp)
	}
	if len(in.Copies) == 0 {
		return infos
	}
	return append(slices.Clone(infos), in)
}

func exitCode(n int) string {
	if n == 0 {
		return ""
	}
	return " (exit code " + strconv.Itoa(n) + ")"
}

// System is something copies could be brought back from: a backup system, or
// a script with a check-in.
type System struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	DeviceID string `json:"device_id,omitempty"`
}

// Systems lists what a restore could be tried from. A source with several
// nodes is one: they back up to the same place. One that only takes
// snapshots on its own pool, or has made nothing yet, isn't listed.
func Systems(infos []model.BackupInfo, list []model.CheckIn, name func(deviceID string) string) []System {
	var out []System
	at := map[string]int{}
	for _, b := range infos {
		holds := len(b.Copies) > 0 || slices.ContainsFunc(b.Jobs, func(j model.BackupJob) bool {
			switch j.Type {
			case model.JobBackup, model.JobReplication, model.JobCloudSync, model.JobSync:
				return j.LastSuccess != nil
			}
			return false
		})
		if !holds {
			continue
		}
		n := name(b.DeviceID)
		if n == "" {
			n = b.Name
		}
		if n == "" {
			n = b.Source
		}
		k := b.Source + "|" + b.Kind
		if i, ok := at[k]; ok {
			out[i].Name, out[i].DeviceID = b.Source, ""
			continue
		}
		at[k] = len(out)
		out = append(out, System{Key: k, Name: n, Kind: b.Kind, DeviceID: b.DeviceID})
	}
	for _, c := range list {
		if c.LastOK != nil {
			out = append(out, System{Key: CheckInKey(c.ID), Name: c.Name, Kind: KindCheckIn, DeviceID: c.DeviceID})
		}
	}
	slices.SortStableFunc(out, func(a, b System) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// CheckInKey is a check-in's System key.
func CheckInKey(id int64) string { return KindCheckIn + "|" + strconv.FormatInt(id, 10) }

// DefaultRestoreDays is how long after a tested restore the next one is due.
const DefaultRestoreDays = 180

// RestoreFrom is the day a reminder counts from (local time): the last test,
// or when the system was first listed.
func RestoreFrom(t model.RestoreTest) string {
	if t.Tested != "" {
		return t.Tested
	}
	return t.Since.Local().Format(time.DateOnly)
}

// RestoreDue is when a restore should be tested again. days 0 = never.
func RestoreDue(t model.RestoreTest, days int) (time.Time, bool) {
	d, err := time.ParseInLocation(time.DateOnly, RestoreFrom(t), time.Local)
	if err != nil || days <= 0 {
		return time.Time{}, false
	}
	return d.AddDate(0, 0, days), true
}
