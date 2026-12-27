// Check-in links for scripts and restore tests (decision 0157), both on the
// Backups page.
package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/checkins"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// checkInPath starts every check-in link: "/checkin/rwc_…". Outside /api: a
// script has no login, and its secret opens this one door.
const (
	checkInPath   = "/checkin/"
	checkInPrefix = "rwc_"
)

// CheckInHits notes a script's call (checkins.Watch).
type CheckInHits interface {
	Hit(ctx context.Context, secret string, code int) error
}

// CheckInDTO is a check-in with how it is. The link's secret is never in it.
type CheckInDTO struct {
	model.CheckIn
	DeviceName string    `json:"device_name,omitempty"`
	State      string    `json:"state"`  // waiting | ok | failed | late
	DueAt      time.Time `json:"due_at"` // a call after this is late
}

// RestoreDTO is a backup system with its last tested restore.
type RestoreDTO struct {
	backup.System
	Tested string `json:"tested,omitempty"` // YYYY-MM-DD
	Note   string `json:"note,omitempty"`
	By     string `json:"by,omitempty"`
	Due    string `json:"due,omitempty"` // YYYY-MM-DD, with reminders on
	Over   bool   `json:"over"`          // that day has come
}

func checkInDTOs(st *diff.State, name func(string) string, now time.Time) []CheckInDTO {
	out := make([]CheckInDTO, 0, len(st.CheckIns))
	for _, c := range st.CheckIns {
		out = append(out, CheckInDTO{CheckIn: c, DeviceName: name(c.DeviceID), State: backup.CheckInState(&c, now), DueAt: backup.CheckInDue(&c)})
	}
	rank := map[string]int{backup.CheckInLate: 0, backup.CheckInFailed: 1}
	slices.SortStableFunc(out, func(a, b CheckInDTO) int {
		ra, ok := rank[a.State]
		if !ok {
			ra = 2
		}
		rb, ok := rank[b.State]
		if !ok {
			rb = 2
		}
		return ra - rb
	})
	return out
}

// backupData is what these pages keep.
type backupData interface {
	CreateCheckIn(ctx context.Context, in store.CheckInInput, hash, by string, now time.Time) (int64, error)
	UpdateCheckIn(ctx context.Context, id int64, in store.CheckInInput) error
	ReplaceCheckInLink(ctx context.Context, id int64, hash string) error
	DeleteCheckIn(ctx context.Context, id int64, key string) error
	RestoreTests(ctx context.Context) (map[string]model.RestoreTest, error)
	SaveRestoreTest(ctx context.Context, key, tested, note, by string, now time.Time) error
	Setting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
}

func (s *server) backupData(w http.ResponseWriter) (backupData, bool) {
	bd, ok := s.data.(backupData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "nothing to save this in")
	}
	return bd, ok
}

// addRestores fills in the restore tests; without a store for them the page
// has none.
func (s *server) addRestores(ctx context.Context, rep *BackupsReport, st *diff.State, now time.Time) error {
	bd, ok := s.data.(backupData)
	if !ok {
		return nil
	}
	v, set, err := bd.Setting(ctx, checkins.SettingRestoreDays)
	if err != nil {
		return err
	}
	tests, err := bd.RestoreTests(ctx)
	if err != nil {
		return err
	}
	rep.RestoreDays = checkins.Days(v, set)
	for _, x := range backup.Systems(st.Backups, st.CheckIns, deviceNames(st)) {
		t, ok := tests[x.Key]
		if !ok {
			t.Since = now // listed for the first time: the watch starts its clock within the hour
		}
		d := RestoreDTO{System: x, Tested: t.Tested, Note: t.Note, By: t.By}
		if due, on := backup.RestoreDue(t, rep.RestoreDays); on {
			d.Due, d.Over = due.Format(time.DateOnly), !now.Before(due)
		}
		rep.Restores = append(rep.Restores, d)
	}
	return nil
}

func deviceNames(st *diff.State) func(string) string {
	ix := newIndex(st)
	return func(id string) string {
		if d := ix.devices[id]; d != nil {
			return cmp.Or(d.Name, d.Hostname, d.MgmtIP)
		}
		return ""
	}
}

// CheckInMade is the answer that holds a link's secret: the only time it is shown.
type CheckInMade struct {
	ID   int64  `json:"id"`
	Path string `json:"path"`           // "/checkin/rwc_…"
	Base string `json:"base,omitempty"` // server.base_url, when set
}

func newCheckInSecret() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return checkInPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *server) checkInDevice(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return err
	}
	if newIndex(st).devices[id] == nil {
		return fmt.Errorf("%w: no such device", store.ErrInvalid)
	}
	return nil
}

func checkInID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "no such check-in")
		return 0, false
	}
	return id, true
}

// POST /api/backups/checkins {name, device_id, every_min, late_min}
func (s *server) addCheckIn(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.backupData(w)
	if !ok {
		return
	}
	var in store.CheckInInput
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	secret, err := newCheckInSecret()
	if err == nil {
		err = s.checkInDevice(ctx, in.DeviceID)
	}
	var id int64
	if err == nil {
		id, err = bd.CreateCheckIn(ctx, in, checkins.Hash(secret), identityOf(r).Name, time.Now())
	}
	if err != nil {
		s.manualError(w, "add the check-in", err)
		return
	}
	writeJSON(w, http.StatusCreated, CheckInMade{ID: id, Path: checkInPath + secret, Base: s.baseURL})
}

// PUT /api/backups/checkins/{id}
func (s *server) putCheckIn(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.backupData(w)
	if !ok {
		return
	}
	id, ok := checkInID(w, r)
	if !ok {
		return
	}
	var in store.CheckInInput
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	err := s.checkInDevice(ctx, in.DeviceID)
	if err == nil {
		err = bd.UpdateCheckIn(ctx, id, in)
	}
	if err != nil {
		s.manualError(w, "save the check-in", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/backups/checkins/{id}/link: a new link; the old one stops working.
func (s *server) newCheckInLink(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.backupData(w)
	if !ok {
		return
	}
	id, ok := checkInID(w, r)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	secret, err := newCheckInSecret()
	if err == nil {
		err = bd.ReplaceCheckInLink(ctx, id, checkins.Hash(secret))
	}
	if err != nil {
		s.manualError(w, "make a new link", err)
		return
	}
	writeJSON(w, http.StatusOK, CheckInMade{ID: id, Path: checkInPath + secret, Base: s.baseURL})
}

// DELETE /api/backups/checkins/{id}
func (s *server) deleteCheckIn(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.backupData(w)
	if !ok {
		return
	}
	id, ok := checkInID(w, r)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := bd.DeleteCheckIn(ctx, id, backup.CheckInKey(id)); err != nil {
		s.manualError(w, "remove the check-in", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/backups/restores {key, tested, note}: a restore was tried on that
// day; "" = not after all.
func (s *server) putRestoreTest(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.backupData(w)
	if !ok {
		return
	}
	var in struct {
		Key    string `json:"key"`
		Tested string `json:"tested"`
		Note   string `json:"note"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	if !slices.ContainsFunc(backup.Systems(st.Backups, st.CheckIns, deviceNames(st)), func(x backup.System) bool { return x.Key == in.Key }) {
		writeError(w, http.StatusNotFound, "no such backup system")
		return
	}
	if err := bd.SaveRestoreTest(ctx, in.Key, in.Tested, in.Note, identityOf(r).Name, time.Now()); err != nil {
		s.manualError(w, "save the restore test", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/backups/restores/reminder {days}: 0 = none.
func (s *server) putRestoreDays(w http.ResponseWriter, r *http.Request) {
	bd, ok := s.backupData(w)
	if !ok {
		return
	}
	var in struct {
		Days *int `json:"days"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	if in.Days == nil || *in.Days < 0 || *in.Days > checkins.MaxRestoreDays {
		writeError(w, http.StatusBadRequest, "between 0 (no reminder) and "+strconv.Itoa(checkins.MaxRestoreDays)+" days")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := bd.SetSetting(ctx, checkins.SettingRestoreDays, strconv.Itoa(*in.Days)); err != nil {
		s.manualError(w, "save the reminder", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkIn answers a script's call: GET or POST /checkin/<secret>[/<result>],
// result being its exit code, "ok" or "fail". Anyone may call; what isn't a
// known link is a 404. Answers are one line of text, for a cron mail.
func (d Deps) checkIn(w http.ResponseWriter, r *http.Request) {
	say := func(code int, msg string) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, msg+"\n")
	}
	if r.Method == http.MethodHead { // a look, not a run
		w.Header().Set("Allow", "GET, POST")
		say(http.StatusMethodNotAllowed, "")
		return
	}
	code := 0
	switch res := strings.ToLower(r.PathValue("result")); res {
	case "", "ok":
	case "fail", "failed":
		code = -1
	default:
		n, err := strconv.ParseInt(res, 10, 32) // Windows has large and negative ones
		switch {
		case err == nil:
			code = int(n)
		case strings.Trim(res, "abcdefghijklmnopqrstuvwxyz") == "": // systemd: the signal that ended it, "TERM"
			code = -1
		default:
			say(http.StatusBadRequest, "after the link comes the exit code, ok or fail")
			return
		}
	}
	secret := r.PathValue("secret")
	if d.CheckIns == nil || !strings.HasPrefix(secret, checkInPrefix) || len(secret) > 128 {
		say(http.StatusNotFound, "no such check-in")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	switch err := d.CheckIns.Hit(ctx, secret, code); {
	case errors.Is(err, store.ErrNotFound):
		say(http.StatusNotFound, "no such check-in")
	case err != nil:
		d.Log.Error("check-in", "err", err)
		say(http.StatusInternalServerError, "could not save it; try again")
	default:
		say(http.StatusOK, "ok")
	}
}

// logPath is a request's path for the log: a check-in link is a secret.
func logPath(p string) string {
	if strings.HasPrefix(p, checkInPath) {
		return checkInPath + "…"
	}
	return p
}
