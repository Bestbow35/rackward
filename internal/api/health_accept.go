package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// PUT /api/health/accepted {device_id, kind, name, accepted, note}: this item is fine as it is, or isn't after all (decision
// 0190). A storage that several Proxmox servers share is one thing: the word counts on each of them.
func (s *server) acceptHealth(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.data.(interface {
		AcceptHealth(ctx context.Context, items map[store.HealthKey]*diff.AcceptedHealth) error
	})
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "nothing to save this in")
		return
	}
	var b struct {
		DeviceID string           `json:"device_id"`
		Kind     model.HealthKind `json:"kind"`
		Name     string           `json:"name"`
		Accepted bool             `json:"accepted"`
		Note     string           `json:"note"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	b.Note = strings.TrimSpace(b.Note)
	if utf8.RuneCountInString(b.Note) > maxAcceptNote {
		writeError(w, http.StatusBadRequest, "the comment is at most "+strconv.Itoa(maxAcceptNote)+" characters")
		return
	}
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	var it *diff.HealthItem
	for i := range ix.st.Health {
		if h := &ix.st.Health[i]; h.DeviceID == b.DeviceID && h.Kind == b.Kind && h.Name == b.Name {
			it = h
		}
	}
	if it == nil {
		writeError(w, http.StatusNotFound, "the latest reading doesn't have that any more")
		return
	}
	by := requestUser(r)
	if by == "anonymous" {
		by = "" // no login is asked for (auth.user)
	}
	now := time.Now().UTC()
	word := func(h *diff.HealthItem) (a *diff.AcceptedHealth, ok bool) {
		if !b.Accepted {
			return nil, true
		}
		if had, ok := ix.st.AcceptedHealth[diff.HealthSubject(h.DeviceID, &h.Health)]; ok && h.Real() == model.HealthOK {
			had.Note, had.By, had.At = b.Note, by, now // well at the moment: only the comment changes
			return &had, true
		}
		if !diff.CanAccept(h.Kind) || h.Real() != model.HealthWarning && h.Real() != model.HealthDegraded {
			return nil, false
		}
		return &diff.AcceptedHealth{Status: h.Real(), Reasons: h.Reasons, Note: b.Note, By: by, At: now}, true
	}
	a, ok := word(it)
	if !ok {
		writeError(w, http.StatusBadRequest, "there is nothing to accept: it is fine, or this kind can't be accepted")
		return
	}
	items := map[store.HealthKey]*diff.AcceptedHealth{{DeviceID: it.DeviceID, Kind: it.Kind, Name: it.Name}: a}
	if shared(it) {
		for i := range ix.st.Health {
			h := &ix.st.Health[i]
			if h.DeviceID == it.DeviceID || h.Kind != it.Kind || h.Name != it.Name || h.Source != it.Source || !shared(h) || !ix.sameCluster(h.DeviceID, it.DeviceID) {
				continue
			}
			if a, ok := word(h); ok {
				items[store.HealthKey{DeviceID: h.DeviceID, Kind: h.Kind, Name: h.Name}] = a
			}
		}
	}
	if err := ad.AcceptHealth(ctx, items); err != nil {
		s.manualError(w, "save the choice", err)
		return
	}
	// An open alert about it closes now, not at the next tick.
	if a, ok := s.alerter.(interface{ ChecksDone() }); ok {
		a.ChecksDone()
	}
	w.WriteHeader(http.StatusNoContent)
}

func shared(h *diff.HealthItem) bool {
	on, _ := h.Detail["shared"].(bool)
	return on && h.Kind == model.HealthStorage
}

// sameCluster: one source reads both, so a shared storage of one name is one storage.
func (ix *index) sameCluster(a, b string) bool {
	x, y := ix.devices[a], ix.devices[b]
	if x == nil || y == nil {
		return false
	}
	src, _, _ := strings.Cut(x.CorrelateID, "/")
	of, _, _ := strings.Cut(y.CorrelateID, "/")
	return src != "" && src == of
}
