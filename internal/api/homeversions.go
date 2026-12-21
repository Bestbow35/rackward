package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/homeversion"
	"github.com/Bestbow35/rackward/internal/store"
)

// Home's version history (decision 0105): a version is saved before each YAML
// apply, Homepage import, layout preset and "Arrange Home", and can be put
// back. A version's rows never leave the server: the list gives only each
// one's time, cause and what restoring it would change, in words.

// HomeVersionData is the slice of the store the version history uses.
type HomeVersionData interface {
	SaveHomeVersion(ctx context.Context, cause string) (int64, bool, error)
	HomeVersions(ctx context.Context) ([]store.HomeVersion, error)
	HomeVersionSnapshot(ctx context.Context, id int64) (store.HomeSnapshot, error)
	CurrentHomeSnapshot(ctx context.Context) (store.HomeSnapshot, error)
	RestoreHomeVersion(ctx context.Context, id int64) error
}

// HomeVersionDTO is a version as listed.
type HomeVersionDTO struct {
	ID    int64     `json:"id"`
	At    time.Time `json:"at"`
	Cause string    `json:"cause"` // yaml | import | preset | arrange | restore | layout | share
	// Changes is what restoring it would change, in words (names only).
	Changes []string `json:"changes"`
}

// saveHomeVersion saves Home as it is before a change. A server whose store
// keeps no versions (a test's) saves nothing.
func (s *server) saveHomeVersion(ctx context.Context, cause string) error {
	vd, ok := s.data.(HomeVersionData)
	if !ok {
		return nil
	}
	_, _, err := vd.SaveHomeVersion(ctx, cause)
	return err
}

// versionFirst saves a version before a change, or answers why it can't: then nothing changes.
func (s *server) versionFirst(ctx context.Context, w http.ResponseWriter, cause string) bool {
	if err := s.saveHomeVersion(ctx, cause); err != nil {
		s.log.Error("api: save a version of Home", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save a version of Home first: nothing changed")
		return false
	}
	return true
}

func (s *server) versionData(w http.ResponseWriter) (HomeVersionData, bool) {
	vd, ok := s.data.(HomeVersionData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "Home's versions aren't available")
	}
	return vd, ok
}

// GET /api/home/versions: the saved versions, newest first, each with what restoring it would change.
func (s *server) homeVersions(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	vd, ok := s.versionData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	list, err := vd.HomeVersions(ctx)
	if err != nil {
		s.manualError(w, "list Home's versions", err)
		return
	}
	now, err := vd.CurrentHomeSnapshot(ctx)
	if err != nil {
		s.manualError(w, "list Home's versions", err)
		return
	}
	names := map[string]string{}
	if ex, err := s.homeExisting(ctx, hd); err == nil {
		for _, t := range ex.Tiles {
			names[t.Key] = t.Name
		}
	}
	out := make([]HomeVersionDTO, 0, len(list))
	for _, v := range list {
		snap, err := vd.HomeVersionSnapshot(ctx, v.ID)
		if err != nil {
			s.manualError(w, "list Home's versions", err)
			return
		}
		out = append(out, HomeVersionDTO{ID: v.ID, At: v.At, Cause: v.Cause, Changes: homeversion.Changes(now, snap, names)})
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/home/versions {cause}: saves Home as it is now, before a change the
// page makes itself (a layout preset). The others are saved by the server.
func (s *server) postHomeVersion(w http.ResponseWriter, r *http.Request) {
	vd, ok := s.versionData(w)
	if !ok {
		return
	}
	var b struct {
		Cause string `json:"cause"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	if b.Cause != "preset" {
		writeError(w, http.StatusBadRequest, "cause: preset")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	id, saved, err := vd.SaveHomeVersion(ctx, b.Cause)
	if err != nil {
		s.manualError(w, "save a version of Home", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "saved": saved})
}

// POST /api/home/versions/{id}/restore: puts Home back as the version holds it,
// after saving Home as it is now.
func (s *server) restoreHomeVersion(w http.ResponseWriter, r *http.Request) {
	vd, ok := s.versionData(w)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "not a version")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := vd.RestoreHomeVersion(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "no such version")
			return
		}
		s.manualError(w, "restore Home", err)
		return
	}
	s.log.Info("api: home restored from a version", "version", id)
	if m := s.widgets.Manager; m != nil {
		m.Reset()
	}
	s.triggerHome() // links may be back: read their pages
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}
