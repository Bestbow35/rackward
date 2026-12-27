package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Bestbow35/rackward/internal/actions"
	"github.com/Bestbow35/rackward/internal/feeds"
	"github.com/Bestbow35/rackward/internal/model"
)

// Opt-in actions (M26, decisions 0023, 0042, 0164). Nothing here exists unless
// config.yaml turns it on (for updating Rackward itself: unless root installed
// its helper), and never without a login.

// ActionRunner offers and runs actions; *actions.Runner.
type ActionRunner interface {
	Enabled() bool
	Upgrades() actions.UpgradeStatus
	Offer(subject string, inv actions.Inventory) []actions.Action
	Run(ctx context.Context, a actions.Action) (actions.Result, error)
}

// ActionList is GET /api/actions.
type ActionList struct {
	Actions []actions.Action `json:"actions"`
}

// actionsOn: enabled for the subject, and requests are tied to a signed-in user
// (with server.auth: none nobody is).
func (s *server) actionsOn(subject string) bool {
	if subject == actions.SubjectRackward {
		return s.upgrades() != nil
	}
	return s.runner != nil && s.runner.Enabled() && s.signedIn()
}

func (s *server) signedIn() bool {
	return s.auth.cfg.Mode == AuthPassword || s.auth.cfg.Mode == AuthProxy
}

// upgrades is whether and how Rackward can be updated from the app; nil where
// it can't be.
func (s *server) upgrades() *actions.UpgradeStatus {
	if s.runner == nil || !s.signedIn() {
		return nil
	}
	if st := s.runner.Upgrades(); st.State != "" {
		return &st
	}
	return nil
}

func validSubject(subject string) bool {
	if subject == actions.SubjectRackward {
		return true
	}
	for _, p := range []string{actions.SubjectDevice, actions.SubjectApp} {
		if v, ok := strings.CutPrefix(subject, p); ok && v != "" {
			return true
		}
	}
	return false
}

// actionInventory is the stored state offers are made from.
func (s *server) actionInventory(ctx context.Context, subject string) (actions.Inventory, error) {
	var inv actions.Inventory
	if subject == actions.SubjectRackward {
		if u := s.updatesSet; u.Store != nil && u.Settings != nil && u.Settings.Rackward(ctx) {
			cache, err := u.Store.ReleaseCache(ctx)
			if err != nil {
				return inv, err
			}
			if c, ok := cache[feeds.RackwardKey]; ok {
				inv.Latest = latestDTO(c, s.build.Version).Version
			}
		}
		return inv, nil
	}
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return inv, err
	}
	inv.Devices, inv.Interfaces, inv.Addresses = st.Devices, st.Interfaces, st.Addresses
	inv.Links = st.Links
	if idata, ok := s.data.(ImpactData); ok && strings.HasPrefix(subject, actions.SubjectApp) {
		med, err := idata.LoadMedia(ctx)
		if err != nil {
			return inv, err
		}
		for _, a := range med.Apps {
			if a.Kind == "qbittorrent" {
				inv.Downloaders = append(inv.Downloaders, a.Name)
			}
		}
	}
	return inv, nil
}

func (s *server) offers(ctx context.Context, subject string) ([]actions.Action, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	inv, err := s.actionInventory(ctx, subject)
	if err != nil {
		return nil, err
	}
	return s.runner.Offer(subject, inv), nil
}

// GET /api/actions?subject=device:<id>|app:<name>|rackward
func (s *server) actionList(w http.ResponseWriter, r *http.Request) {
	subject := r.URL.Query().Get("subject")
	if !validSubject(subject) {
		writeError(w, http.StatusBadRequest, "subject must be device:<id>, app:<name> or rackward")
		return
	}
	out := ActionList{Actions: []actions.Action{}}
	if s.actionsOn(subject) {
		offered, err := s.offers(r.Context(), subject)
		if err != nil {
			s.log.Error("api: actions", "err", err)
			writeError(w, http.StatusInternalServerError, "could not list the actions")
			return
		}
		out.Actions = append(out.Actions, offered...)
	}
	writeJSON(w, http.StatusOK, out)
}

// actionRequest is POST /api/actions. Confirm is the target's name, typed,
// for a dangerous action.
type actionRequest struct {
	Subject string `json:"subject"`
	Kind    string `json:"kind"`
	Verb    string `json:"verb"`
	Arg     string `json:"arg"`
	Confirm string `json:"confirm"`
}

// POST /api/actions runs one action. What is offered is decided again here;
// every attempt is logged with who asked, what for and what came of it.
func (s *server) runAction(w http.ResponseWriter, r *http.Request) {
	var q actionRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil || !validSubject(q.Subject) || q.Kind == "" || q.Verb == "" {
		writeError(w, http.StatusBadRequest, `body must be JSON: {"subject": "…", "kind": "…", "verb": "…", "arg": "…", "confirm": "…"}`)
		return
	}
	refuse := func(code int, a *actions.Action, why string) {
		s.logAction(r, q, a, "refused: "+why, model.SevWarning, model.OutcomeFailure)
		writeError(w, code, why)
	}
	if !s.actionsOn(q.Subject) {
		refuse(http.StatusForbidden, nil, "actions are off")
		return
	}
	offered, err := s.offers(r.Context(), q.Subject)
	if err != nil {
		s.log.Error("api: actions", "err", err)
		writeError(w, http.StatusInternalServerError, "could not check the action")
		return
	}
	var a *actions.Action
	for i := range offered {
		if offered[i].Is(q.Kind, q.Verb, q.Arg) {
			a = &offered[i]
			break
		}
	}
	if a == nil {
		refuse(http.StatusConflict, nil, "that action isn't available (it may be off, or the target changed: reload)")
		return
	}
	if a.Dangerous && strings.TrimSpace(q.Confirm) != a.Target {
		refuse(http.StatusBadRequest, a, `type "`+a.Target+`" to confirm`)
		return
	}
	if _, busy := s.actionBusy.LoadOrStore(q.Subject, true); busy {
		refuse(http.StatusConflict, a, "another action on this is still running")
		return
	}
	defer s.actionBusy.Delete(q.Subject)
	// Not the request's context: closing the tab must not cut an action in half.
	res, err := s.runner.Run(context.WithoutCancel(r.Context()), *a)
	if err != nil {
		s.logAction(r, q, a, "failed: "+err.Error(), model.SevWarning, model.OutcomeFailure)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	outcome := model.OutcomeSuccess
	if res.Pending {
		outcome = "" // asked for; the end wasn't seen
	}
	s.logAction(r, q, a, res.Message, model.SevNotice, outcome)
	if s.trigger != nil {
		s.trigger() // the inventory catches up at once
	}
	writeJSON(w, http.StatusOK, res)
}

// logAction writes the one log entry of an attempt (category changes).
func (s *server) logAction(r *http.Request, q actionRequest, a *actions.Action, result string, sev model.Severity, outcome string) {
	e := model.LogEntry{Category: model.LogConfig, Action: "action_" + clip(q.Kind, 40), Actor: requestUser(r),
		Remote: s.auth.clientAddr(r), Severity: sev, Outcome: outcome}
	attrs := map[string]any{"kind": clip(q.Kind, 40), "verb": clip(q.Verb, 40), "target": clip(q.Subject, 200), "result": result}
	if q.Arg != "" {
		attrs["arg"] = clip(q.Arg, 200)
	}
	if a != nil {
		e.DeviceID, e.Subject = a.DeviceID, a.Target
		attrs["via"] = a.Via
		e.Message = a.Label + " — " + a.Target + " (" + a.Via + "): " + result
	} else {
		e.Subject = clip(q.Subject, 200)
		e.Message = "Action " + clip(q.Kind, 40) + "/" + clip(q.Verb, 40) + " on " + clip(q.Subject, 200) + ": " + result
	}
	e.Attrs = attrs
	s.log.Info("action", "user", e.Actor, "from", e.Remote, "result", e.Message)
	s.auth.record(e)
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
