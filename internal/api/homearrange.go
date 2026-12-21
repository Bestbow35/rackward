package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/homearrange"
	"github.com/Bestbow35/rackward/internal/homeyaml"
)

// "Arrange Home for me" (decision 0106). POST /api/home/arrange/check proposes
// a layout and lists what it would change; POST /api/home/arrange applies it,
// after saving a version (decision 0105), so Versions puts Home back in one
// click. The page sends the widgets it suggests (allSuggested: only those a
// source or media app lends the login for); internal/homearrange does the
// rest. POST /api/home/arrange/offered stops the offer shown once after a new
// install's first scan. Every route is for signed-in sessions only.

// settingArrangeOffered: "1" once the offer was taken or turned down
// (migration 00054 sets it on installs that had scanned already).
const settingArrangeOffered = "home_arrange_offered"

// ArrangeDTO is a proposal: what applying it would change, and why it hides
// and adds what it does.
type ArrangeDTO struct {
	Changes  []string           `json:"changes"`
	Reasons  []string           `json:"reasons"`
	Problems []homeyaml.Problem `json:"problems"`
}

type arrangeBody struct {
	Suggested []homearrange.Suggestion `json:"suggested"`
	// Changes (apply only): the list the user accepted. When Home has changed
	// since, the proposal differs and nothing is applied.
	Changes []string `json:"changes"`
}

// arrangePlan reads the request and plans the proposal against Home now.
func (s *server) arrangePlan(ctx context.Context, w http.ResponseWriter, r *http.Request) (*homeyaml.Plan, ArrangeDTO, yamlTarget, arrangeBody, bool) {
	var t yamlTarget
	var b arrangeBody
	hd, ok := s.homeData(w)
	if !ok {
		return nil, ArrangeDTO{}, t, b, false
	}
	ld, ok := s.layoutData(w)
	if !ok {
		return nil, ArrangeDTO{}, t, b, false
	}
	data, err := readBody(w, r, 1<<20)
	if err == nil {
		err = json.Unmarshal(data, &b)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return nil, ArrangeDTO{}, t, b, false
	}
	ex, err := s.homeExisting(ctx, hd)
	if err != nil {
		s.manualError(w, "read Home", err)
		return nil, ArrangeDTO{}, t, b, false
	}
	t = yamlTarget{importTarget: importTarget{HomeData: hd, HomeLayoutData: ld, m: s.widgets.Manager}, s: s}
	prop := homearrange.Arrange(ex, b.Suggested)
	p := homeyaml.Check(prop.Doc, ex, t)
	out := ArrangeDTO{Changes: p.Changes, Reasons: prop.Reasons, Problems: append(p.Problems, p.Warnings...)}
	if out.Reasons == nil {
		out.Reasons = []string{}
	}
	return p, out, t, b, true
}

// POST /api/home/arrange/check {suggested}: the proposal, nothing changed.
func (s *server) checkHomeArrange(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if _, out, _, _, ok := s.arrangePlan(ctx, w, r); ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// POST /api/home/arrange {suggested, changes}: applies the proposal the user
// accepted. Home is saved as a version first; the result names it.
func (s *server) applyHomeArrange(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	p, out, t, b, ok := s.arrangePlan(ctx, w, r)
	switch {
	case !ok:
		return
	case len(p.Problems) > 0:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the proposal has problems: nothing changed", "problems": p.Problems})
		return
	case !slices.Equal(out.Changes, b.Changes):
		writeError(w, http.StatusConflict, "Home has changed since the proposal: look at it again")
		return
	}
	s.arrangeOffered(ctx)
	if len(p.Changes) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"done": []string{}, "problems": []homeyaml.Problem{}, "version": 0})
		return
	}
	var version int64
	if vd, ok := s.data.(HomeVersionData); ok {
		id, _, err := vd.SaveHomeVersion(ctx, "arrange")
		if err != nil {
			s.log.Error("api: save a version of Home", "cause", "arrange", "err", err)
			writeError(w, http.StatusInternalServerError, "could not save a version of Home first: nothing changed")
			return
		}
		version = id
	}
	res := homeyaml.Apply(ctx, p, t)
	s.log.Info("api: home arranged", "changes", len(res.Done), "problems", len(res.Problems))
	if len(res.Done) > 0 {
		s.triggerHome()
		s.broker.PublishHome()
	}
	writeJSON(w, http.StatusOK, map[string]any{"done": res.Done, "problems": res.Problems, "version": version})
}

// POST /api/home/arrange/offered: the offer is answered; it isn't shown again.
func (s *server) homeArrangeOffered(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if _, ok := s.homeData(w); !ok {
		return
	}
	s.arrangeOffered(ctx)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) arrangeOffered(ctx context.Context) {
	if hd, ok := s.data.(HomeData); ok {
		if err := hd.SetUISetting(ctx, settingArrangeOffered, "1"); err != nil {
			s.log.Error("api: home arrange offer", "err", err)
		}
	}
}
