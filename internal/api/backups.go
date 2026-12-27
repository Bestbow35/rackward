package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
)

// BackupItemDTO is one guest or dataset, judged (M18, decision 0033).
type BackupItemDTO struct {
	backup.Item
	DeviceName string     `json:"device_name,omitempty"`
	HostName   string     `json:"host_name,omitempty"`
	Since      *time.Time `json:"since,omitempty"` // when its status last changed
	Flagged    bool       `json:"flagged"`         // no usable recent copy, or none yet; never an ignored one
}

// BackupOtherDTO is a copy no listed guest or dataset claims.
type BackupOtherDTO struct {
	backup.Other
	SystemName string `json:"system_name"`
	DeviceID   string `json:"device_id,omitempty"` // a host copy's device, found by name
	DeviceName string `json:"device_name,omitempty"`
	Stale      bool   `json:"stale"`
}

// BackupJobDTO is one job with the system that runs it.
type BackupJobDTO struct {
	model.BackupJob
	Source     string `json:"source"`
	System     string `json:"system"`
	SystemName string `json:"system_name"`
	DeviceID   string `json:"device_id,omitempty"`
}

// BackupStoreDTO is a datastore with how full it is.
type BackupStoreDTO struct {
	model.BackupStore
	Source  string   `json:"source"`
	UsedPct *float64 `json:"used_pct,omitempty"`
	FullIn  string   `json:"full_in,omitempty"` // "full in about 3 weeks", by the server's own reckoning (decision 0133)
	Level   string   `json:"level"`             // ok | warning | degraded
	Reasons []string `json:"reasons"`
}

// BackupsReport is the Backups page.
type BackupsReport struct {
	Items   []BackupItemDTO  `json:"items"`
	Others  []BackupOtherDTO `json:"others"`
	Jobs    []BackupJobDTO   `json:"jobs"`
	Stores  []BackupStoreDTO `json:"stores"`
	Missing []string         `json:"missing"` // parts a system didn't answer for
	Counts  map[string]int   `json:"counts"`  // per status, without the ignored ones
	Ignored int              `json:"ignored"` // what needs no backup, by the user's word (decision 0135)
	MaxAge  string           `json:"max_age"` // health.backup_max_age, in words
	// Have counts the systems behind the page, by kind, so it can say what's missing.
	Have map[string]int `json:"have"`
	// Scripts with a check-in link, and when a restore was last tried (decision 0157).
	CheckIns    []CheckInDTO `json:"check_ins"`
	Restores    []RestoreDTO `json:"restores"`
	RestoreDays int          `json:"restore_days"` // 0 = no reminder
}

// fullTold: a store that is full later than this isn't worth a word, as in internal/forecast.
const fullTold = 730 * 24 * time.Hour

// GET /api/backups
func (s *server) backups(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		s.log.Error("api: backups", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	now := time.Now()
	rep := buildBackups(st, s.rules, now)
	if err := s.addRestores(ctx, &rep, st, now); err != nil {
		s.log.Error("api: restore tests", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the restore tests")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// PUT /api/backups/ignored {key, ignored}: this guest or dataset needs no
// backup, or does after all (decision 0135).
func (s *server) ignoreBackup(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.data.(interface {
		IgnoreBackup(ctx context.Context, key string, on bool) error
	})
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "nothing to save this in")
		return
	}
	var b struct {
		Key     string `json:"key"`
		Ignored bool   `json:"ignored"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	if !slices.ContainsFunc(buildBackups(st, s.rules, time.Now()).Items, func(x BackupItemDTO) bool { return x.Key == b.Key }) {
		writeError(w, http.StatusNotFound, "no such VM, container or dataset")
		return
	}
	if err := bd.IgnoreBackup(ctx, b.Key, b.Ignored); err != nil {
		s.manualError(w, "save the choice", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func buildBackups(st *diff.State, rules config.Health, now time.Time) BackupsReport {
	if rules.BackupMaxAge <= 0 {
		rules.BackupMaxAge = 8 * 24 * time.Hour
	}
	rep := BackupsReport{Items: []BackupItemDTO{}, Others: []BackupOtherDTO{}, Jobs: []BackupJobDTO{}, Stores: []BackupStoreDTO{},
		CheckIns: []CheckInDTO{}, Restores: []RestoreDTO{}, Missing: []string{}, Counts: map[string]int{}, Have: map[string]int{}, MaxAge: backup.Age(rules.BackupMaxAge)}
	ix := newIndex(st)
	name := func(id string) string {
		if d := ix.devices[id]; d != nil {
			return cmp.Or(d.Name, d.Hostname, d.MgmtIP)
		}
		return ""
	}
	rep.CheckIns = checkInDTOs(st, name, now)
	state := map[string]diff.BackupState{}
	for _, x := range st.BackupStates {
		state[x.Key] = x
	}
	sysName := map[string]string{}
	for _, b := range st.Backups {
		rep.Have[b.Kind]++
		n := cmp.Or(name(b.DeviceID), b.Name, b.Source)
		sysName[b.Source+"|"+b.Kind] = n
		for _, j := range b.Jobs {
			rep.Jobs = append(rep.Jobs, BackupJobDTO{BackupJob: j, Source: b.Source, System: b.Kind, SystemName: n, DeviceID: b.DeviceID})
		}
		for _, x := range b.Stores {
			d := BackupStoreDTO{BackupStore: x, Source: b.Source, Level: "ok", Reasons: []string{}}
			if x.Total > 0 {
				p := float64(x.Used) / float64(x.Total) * 100
				d.UsedPct = &p
				switch {
				case p >= rules.StorageDegraded:
					d.Level = "degraded"
				case p >= rules.StorageWarn:
					d.Level = "warning"
				}
				if d.Level != "ok" {
					d.Reasons = append(d.Reasons, strconv.FormatFloat(p, 'f', 0, 64)+"% full")
				}
			}
			if x.FullAt != nil && x.FullAt.After(now) && x.FullAt.Sub(now) <= fullTold {
				left := x.FullAt.Sub(now)
				d.FullIn = health.FullIn(left)
				if left <= rules.FullWarn() {
					d.Level = worseLevel(d.Level, "warning")
					d.Reasons = append(d.Reasons, d.FullIn)
				}
			}
			if x.VerifyFails > 0 {
				d.Level = worseLevel(d.Level, "degraded")
				d.Reasons = append(d.Reasons, plural(x.VerifyFails, "newest copy", "newest copies")+" failed verification")
			}
			if x.GCStatus == model.BackupFailed {
				d.Level = worseLevel(d.Level, "warning")
				d.Reasons = append(d.Reasons, "last garbage collection failed")
			}
			rep.Stores = append(rep.Stores, d)
		}
		for _, m := range b.Missing {
			rep.Missing = append(rep.Missing, n+": "+m)
		}
	}
	firstSeen := func(key, dev string) time.Time {
		t := state[key].FirstSeen
		if d := ix.devices[dev]; d != nil && !d.FirstSeen.IsZero() && (t.IsZero() || d.FirstSeen.Before(t)) {
			t = d.FirstSeen
		}
		return t
	}
	items, others := backup.Assess(backup.WithCheckIns(st.Backups, st.CheckIns), now, rules.BackupMaxAge, firstSeen, st.IgnoredBackups)
	for _, it := range items {
		if it.DeviceID != "" {
			if d := ix.devices[it.DeviceID]; d == nil || !d.Present {
				continue // a deleted guest
			}
		}
		d := BackupItemDTO{Item: it, DeviceName: name(it.DeviceID), HostName: name(it.HostID),
			Flagged: it.Status != backup.StatusOK && !it.Ignored}
		if x, ok := state[it.Key]; ok && x.Status == it.Status {
			t := x.Since
			d.Since = &t
		}
		if it.Ignored {
			rep.Ignored++
		} else {
			rep.Counts[it.Status]++
		}
		rep.Items = append(rep.Items, d)
	}
	slices.SortStableFunc(rep.Items, func(a, b BackupItemDTO) int {
		if ra, rb := backup.Rank(a.Status), backup.Rank(b.Status); ra != rb {
			return rb - ra
		}
		return strings.Compare(strings.ToLower(cmp.Or(a.DeviceName, a.Name)), strings.ToLower(cmp.Or(b.DeviceName, b.Name)))
	})

	// A host's copies (restic, Borg, PBS host backups) find their device by name.
	byName := map[string][]string{}
	for i := range st.Devices {
		d := &st.Devices[i]
		if !d.Present {
			continue
		}
		for _, n := range d.Names() {
			if k := strings.ToLower(n); k != "" && !slices.Contains(byName[k], d.ID) {
				byName[k] = append(byName[k], d.ID)
			}
		}
	}
	for _, o := range others {
		if o.Kind == backup.KindCheckIn {
			continue // on the list of check-ins
		}
		d := BackupOtherDTO{Other: o, SystemName: cmp.Or(sysName[o.Source+"|"+o.Kind], o.Source)}
		if h, ok := strings.CutPrefix(o.Target, "host/"); ok {
			if ids := byName[strings.ToLower(h)]; len(ids) == 1 {
				d.DeviceID, d.DeviceName = ids[0], name(ids[0])
			}
		}
		d.Stale = o.LastSuccess == nil || now.Sub(*o.LastSuccess) > rules.BackupMaxAge || o.LastStatus == model.BackupFailed
		rep.Others = append(rep.Others, d)
	}
	slices.SortStableFunc(rep.Jobs, func(a, b BackupJobDTO) int {
		if fa, fb := a.LastStatus == model.BackupFailed, b.LastStatus == model.BackupFailed; fa != fb {
			if fa {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.SystemName, b.SystemName); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return rep
}

func worseLevel(a, b string) string {
	r := map[string]int{"ok": 0, "warning": 1, "degraded": 2}
	if r[b] > r[a] {
		return b
	}
	return a
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
