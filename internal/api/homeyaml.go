package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/homeyaml"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// Home as one YAML document (decision 0082): GET /api/home/yaml writes it,
// POST /api/home/yaml/check plans one, PUT /api/home/yaml applies one. Every
// route is for signed-in sessions only (tokenRoutes lists none of them). No
// secret is ever written; a widget's keys are replaced only by keys the
// document gives.

// yamlTarget writes a YAML document: the store, and the widget manager that
// checks and seals each widget.
type yamlTarget struct {
	importTarget
	s *server
}

func (t yamlTarget) RemoveLink(ctx context.Context, key string) error {
	if !strings.HasPrefix(key, "link:") {
		return fmt.Errorf("%s is a card Rackward found, not a link", key)
	}
	if err := t.DeleteHomeTile(ctx, key); err != nil {
		return err
	}
	t.s.dropTileExtras(ctx, t.HomeData, key)
	return nil
}

func (t yamlTarget) UpdateWidget(ctx context.Context, id int64, c widgets.Config) error {
	if t.m == nil {
		return errors.New("widgets aren't available on this server")
	}
	return t.m.Update(ctx, id, c)
}

func (t yamlTarget) MoveWidget(ctx context.Context, id int64, pos int) error {
	if t.m == nil {
		return errors.New("widgets aren't available on this server")
	}
	return t.m.Move(ctx, id, pos)
}

func (t yamlTarget) CheckWidget(id int64, c widgets.Config) error {
	if t.m == nil {
		return errors.New("widgets aren't available on this server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	return t.m.Check(ctx, id, c)
}

func (yamlTarget) CheckInfo(kind string, settings map[string]string) error {
	return checkInfoSettings(kind, settings)
}

// GET /api/home/yaml {yaml}: Home now, as the document.
func (s *server) homeYAML(w http.ResponseWriter, r *http.Request) {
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
	b, err := homeyaml.Write(ex)
	if err != nil {
		s.manualError(w, "write Home as YAML", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": string(b)})
}

// yamlPlan reads the request's document and plans it against Home now.
func (s *server) yamlPlan(ctx context.Context, w http.ResponseWriter, r *http.Request) (*homeyaml.Plan, yamlTarget, bool) {
	var t yamlTarget
	hd, ok := s.homeData(w)
	if !ok {
		return nil, t, false
	}
	ld, ok := s.layoutData(w)
	if !ok {
		return nil, t, false
	}
	data, err := readBody(w, r, 2*homeyaml.MaxSize+1024)
	var b struct {
		YAML string `json:"yaml"`
	}
	if err == nil {
		err = json.Unmarshal(data, &b)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return nil, t, false
	}
	t = yamlTarget{importTarget: importTarget{HomeData: hd, HomeLayoutData: ld, m: s.widgets.Manager}, s: s}
	doc, err := homeyaml.Read([]byte(b.YAML))
	if err != nil {
		var p homeyaml.Problem
		if !errors.As(err, &p) {
			p = homeyaml.Problem{Text: err.Error()}
		}
		return &homeyaml.Plan{Changes: []string{}, Problems: []homeyaml.Problem{p}, Warnings: []homeyaml.Problem{}}, t, true
	}
	ex, err := s.homeExisting(ctx, hd)
	if err != nil {
		s.manualError(w, "read Home", err)
		return nil, t, false
	}
	return homeyaml.Check(doc, ex, t), t, true
}

// POST /api/home/yaml/check {yaml}: what applying it would change, or its problems.
func (s *server) checkHomeYAML(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	p, _, ok := s.yamlPlan(ctx, w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// PUT /api/home/yaml {yaml}: applies it. A document with a problem changes nothing.
func (s *server) putHomeYAML(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	p, t, ok := s.yamlPlan(ctx, w, r)
	if !ok {
		return
	}
	if len(p.Problems) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the document has problems: nothing changed", "problems": p.Problems})
		return
	}
	if len(p.Changes) > 0 && !s.versionFirst(ctx, w, "yaml") {
		return
	}
	res := homeyaml.Apply(ctx, p, t)
	s.log.Info("api: home applied from YAML", "changes", len(res.Done), "problems", len(res.Problems))
	if len(res.Done) > 0 {
		s.triggerHome() // new or changed links: read their pages
		s.broker.PublishHome()
	}
	writeJSON(w, http.StatusOK, res)
}
