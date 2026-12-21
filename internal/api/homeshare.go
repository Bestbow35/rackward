package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/homeshare"
	"github.com/Bestbow35/rackward/internal/homeyaml"
)

// Shareable layouts (decision 0110). GET /api/home/share is the layout being
// viewed as a file safe to post (internal/homeshare builds it from an
// allow-list of fields); the page shows it and downloads exactly that text.
// POST /api/home/share/check {yaml} reads someone's file strictly and lists
// what it would change, what matched, what is missing and what stays put;
// POST /api/home/share {yaml, changes} applies it as shown, after saving a
// version (decision 0105). Signed-in sessions only.

// LayoutShareDTO is what importing a shared layout would do.
type LayoutShareDTO struct {
	homeshare.Report
	Changes  []string           `json:"changes"`
	Problems []homeyaml.Problem `json:"problems"`
}

type layoutShareBody struct {
	YAML    string   `json:"yaml"`
	Changes []string `json:"changes"` // apply only: the list the user accepted
}

// GET /api/home/share: the layout as a file to share.
func (s *server) exportHomeShare(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	ex, err := s.homeExisting(ctx, hd)
	if err != nil {
		s.manualError(w, "read Home", err)
		return
	}
	b, err := homeshare.Export(ex)
	if err != nil {
		s.log.Error("api: share Home's layout", "err", err)
		writeError(w, http.StatusInternalServerError, "could not write the layout")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": string(b)})
}

// sharePlan reads someone's file and plans it against Home now.
func (s *server) sharePlan(ctx context.Context, w http.ResponseWriter, r *http.Request) (*homeyaml.Plan, LayoutShareDTO, yamlTarget, layoutShareBody, bool) {
	var t yamlTarget
	var b layoutShareBody
	hd, ok := s.homeData(w)
	if !ok {
		return nil, LayoutShareDTO{}, t, b, false
	}
	ld, ok := s.layoutData(w)
	if !ok {
		return nil, LayoutShareDTO{}, t, b, false
	}
	data, err := readBody(w, r, 2*homeshare.MaxSize+4096)
	if err == nil {
		err = json.Unmarshal(data, &b)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return nil, LayoutShareDTO{}, t, b, false
	}
	f, err := homeshare.Read([]byte(b.YAML))
	if err != nil {
		var p homeyaml.Problem
		if !errors.As(err, &p) {
			p = homeyaml.Problem{Text: err.Error()}
		}
		writeJSON(w, http.StatusOK, LayoutShareDTO{Report: homeshare.Report{Matched: []string{}, Missing: []string{}, Staying: []string{}},
			Changes: []string{}, Problems: []homeyaml.Problem{p}})
		return nil, LayoutShareDTO{}, t, b, false
	}
	ex, err := s.homeExisting(ctx, hd)
	if err != nil {
		s.manualError(w, "read Home", err)
		return nil, LayoutShareDTO{}, t, b, false
	}
	t = yamlTarget{importTarget: importTarget{HomeData: hd, HomeLayoutData: ld, m: s.widgets.Manager}, s: s}
	doc, rep := homeshare.Propose(f, ex)
	p := homeyaml.Check(doc, ex, t)
	return p, LayoutShareDTO{Report: rep, Changes: p.Changes, Problems: append(p.Problems, p.Warnings...)}, t, b, true
}

// POST /api/home/share/check {yaml}: what importing it would do; nothing changes.
func (s *server) checkHomeShare(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if _, out, _, _, ok := s.sharePlan(ctx, w, r); ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// POST /api/home/share {yaml, changes}: imports it as shown. Home is saved as
// a version first; the result names it.
func (s *server) applyHomeShare(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	p, out, t, b, ok := s.sharePlan(ctx, w, r)
	switch {
	case !ok:
		return
	case len(p.Problems) > 0:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the layout has problems: nothing changed", "problems": p.Problems})
		return
	case !slices.Equal(out.Changes, b.Changes):
		writeError(w, http.StatusConflict, "Home has changed since you looked: look at it again")
		return
	}
	if len(p.Changes) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"done": []string{}, "problems": []homeyaml.Problem{}, "version": 0})
		return
	}
	var version int64
	if vd, ok := s.data.(HomeVersionData); ok {
		id, _, err := vd.SaveHomeVersion(ctx, "share")
		if err != nil {
			s.log.Error("api: save a version of Home", "cause", "share", "err", err)
			writeError(w, http.StatusInternalServerError, "could not save a version of Home first: nothing changed")
			return
		}
		version = id
	}
	res := homeyaml.Apply(ctx, p, t)
	s.log.Info("api: shared layout imported", "changes", len(res.Done), "problems", len(res.Problems))
	if len(res.Done) > 0 {
		s.triggerHome()
		s.broker.PublishHome()
	}
	writeJSON(w, http.StatusOK, map[string]any{"done": res.Done, "problems": res.Problems, "version": version})
}
