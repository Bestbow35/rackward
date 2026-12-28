package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/store"
)

// AlertData is the slice of the store the alerts endpoints read (M6).
type AlertData interface {
	Incidents(ctx context.Context, q store.IncidentQuery) ([]store.Incident, error)
	IncidentByID(ctx context.Context, id int64) (store.Incident, error)
	Notifications(ctx context.Context, limit int) ([]store.Notification, error)
	Acknowledge(ctx context.Context, id int64, by string, at time.Time) error
}

// Alerter is the alert loop as the API sees it: test sends and the target
// list (names and services only, never URLs).
type Alerter interface {
	Test(ctx context.Context, target string) error
	TestURL(ctx context.Context, url string) error
	TargetList(ctx context.Context) []alert.TargetInfo
	SaveTarget(ctx context.Context, name, url string) error
	RemoveTarget(ctx context.Context, name string) error
}

// RuleEditor is an Alerter that also keeps rules made in the app (decision 0027).
type RuleEditor interface {
	RuleList(ctx context.Context) []alert.RuleInfo
	SaveRule(ctx context.Context, r alert.RuleInfo) error
	RemoveRule(ctx context.Context, name string) error
}

// AlertSettings describes the alert config for the UI (rules have no secrets).
type AlertSettings struct {
	Rules         []AlertRuleDTO `json:"rules"`
	GroupWaitS    int            `json:"group_wait_s"`
	RecoveryWaitS int            `json:"recovery_wait_s"`
}

// AlertRuleDTO is a rule from alerts.rules.
type AlertRuleDTO struct {
	Name      string   `json:"name"`
	Kinds     []string `json:"kinds"`
	Device    []string `json:"device,omitempty"`
	Service   []string `json:"service,omitempty"`
	Notify    []string `json:"notify"`
	CooldownS int      `json:"cooldown_s"`
	Immediate bool     `json:"immediate,omitempty"`
	RemindS   int      `json:"remind_s,omitempty"` // how often it reminds, 0 = never
	From      string   `json:"from"`               // config | ui
}

// AlertSettingsFrom builds the UI's view of the rules.
func AlertSettingsFrom(rules []alert.Rule, groupWait, recoveryWait time.Duration) AlertSettings {
	out := AlertSettings{Rules: []AlertRuleDTO{}, GroupWaitS: int(groupWait.Seconds()),
		RecoveryWaitS: int(recoveryWait.Seconds())}
	for _, r := range rules {
		out.Rules = append(out.Rules, AlertRuleDTO{Name: r.Name, Kinds: nonNil(r.Kinds), Device: r.Device,
			Service: r.Service, Notify: nonNil(r.Notify), CooldownS: int(r.Cooldown.Seconds()), Immediate: r.Immediate,
			RemindS: int(r.Remind.Seconds()), From: alert.FromConfig})
	}
	return out
}

// AlertDTO is one event a rule matched.
type AlertDTO struct {
	ID           int64      `json:"id"`
	Rule         string     `json:"rule"`
	Topic        string     `json:"topic,omitempty"`       // sent because this was chosen (decision 0122)
	TopicLabel   string     `json:"topic_label,omitempty"` // …in plain words
	EventID      int64      `json:"event_id,omitempty"`
	Kind         string     `json:"kind"`
	Subject      string     `json:"subject"`
	Summary      string     `json:"summary"`
	State        string     `json:"state"`
	SuppressedBy string     `json:"suppressed_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	RecoveredAt  *time.Time `json:"recovered_at,omitempty"`
}

// NotificationDTO is one message to one target.
type NotificationDTO struct {
	ID         int64      `json:"id"`
	IncidentID int64      `json:"incident_id,omitempty"`
	Rule       string     `json:"rule,omitempty"`
	Target     string     `json:"target"`
	Kind       string     `json:"kind"`
	State      string     `json:"state"`
	Due        time.Time  `json:"due_at"`
	SentAt     *time.Time `json:"sent_at,omitempty"`
	Attempts   int        `json:"attempts"`
	Error      string     `json:"error,omitempty"`
	Title      string     `json:"title,omitempty"`
	Body       string     `json:"body,omitempty"`
	Again      string     `json:"again,omitempty"` // a problem message after the first: reminder | worse
}

// IncidentDTO is one root cause with what joined it and what was sent.
type IncidentDTO struct {
	ID            int64             `json:"id"`
	Key           string            `json:"key"`
	Title         string            `json:"title"`
	Cause         string            `json:"cause,omitempty"`
	State         string            `json:"state"`
	Notice        bool              `json:"notice,omitempty"`
	Warning       bool              `json:"warning,omitempty"` // needs a look but works (decision 0173)
	DeviceID      string            `json:"device_id,omitempty"`
	ServiceID     int64             `json:"service_id,omitempty"`
	LinkID        string            `json:"link_id,omitempty"`
	OpenedAt      time.Time         `json:"opened_at"`
	ClearedAt     *time.Time        `json:"cleared_at,omitempty"`
	ResolvedAt    *time.Time        `json:"resolved_at,omitempty"`
	Note          string            `json:"note,omitempty"`
	AckedAt       *time.Time        `json:"acked_at,omitempty"` // somebody knows: no reminders (decision 0173)
	AckedBy       string            `json:"acked_by,omitempty"`
	Suppressed    int               `json:"suppressed"` // alerts sent as part of this one instead of on their own
	Sent          int               `json:"sent"`       // messages delivered
	Alerts        []AlertDTO        `json:"alerts"`
	Notifications []NotificationDTO `json:"notifications"`
}

func notificationDTO(n store.Notification) NotificationDTO {
	return NotificationDTO{ID: n.ID, IncidentID: n.IncidentID, Rule: n.Rule, Target: n.Target, Kind: n.Kind,
		State: n.State, Due: n.Due, SentAt: optTime(n.SentAt), Attempts: n.Attempts, Error: n.Error, Title: n.Title,
		Body: n.Body, Again: n.Again}
}

func incidentDTO(in store.Incident) IncidentDTO {
	d := IncidentDTO{ID: in.ID, Key: in.Key, Title: in.Title, Cause: in.Cause, State: in.State, Notice: in.Notice, Warning: in.Warning,
		DeviceID: in.DeviceID, ServiceID: in.ServiceID, LinkID: in.LinkID, OpenedAt: in.OpenedAt,
		ClearedAt: optTime(in.ClearedAt), ResolvedAt: optTime(in.ResolvedAt), Note: in.Note,
		AckedAt: optTime(in.AckedAt), AckedBy: in.AckedBy,
		Alerts: []AlertDTO{}, Notifications: []NotificationDTO{}}
	for _, a := range in.Alerts {
		if a.State == store.AlertSuppressed {
			d.Suppressed++
		}
		x := AlertDTO{ID: a.ID, Rule: a.Rule, EventID: a.EventID, Kind: a.Kind, Subject: a.Subject,
			Summary: a.Summary, State: a.State, SuppressedBy: a.SuppressedBy, CreatedAt: a.CreatedAt,
			RecoveredAt: optTime(a.RecoveredAt)}
		if t := alert.ChosenTopic(a.Rule); t != nil {
			x.Topic, x.TopicLabel = t.ID, t.Label
			if of, ok := alert.TopicByID(t.EarlyOf); ok {
				x.TopicLabel = of.Label + ": " + strings.ToLower(t.Label[:1]) + t.Label[1:]
			}
		}
		d.Alerts = append(d.Alerts, x)
	}
	for _, n := range in.Notifications {
		if n.State == store.NotifySent {
			d.Sent++
		}
		d.Notifications = append(d.Notifications, notificationDTO(n))
	}
	return d
}

// AlertList is GET /api/alerts.
type AlertList struct {
	Open      int                `json:"open"`     // problems; warnings are counted apart
	Warnings  int                `json:"warnings"` // open warnings (decision 0173)
	Incidents []IncidentDTO      `json:"incidents"`
	Targets   []alert.TargetInfo `json:"targets"`
	Tests     []NotificationDTO  `json:"tests"` // recent test messages
	// Editable: rules can be added in the app (decision 0027).
	Editable bool `json:"rules_editable"`
	// Chosen: what to be told about was chosen in the app (decision 0122);
	// ChoicesOn is how many of ChoicesOf things are on.
	Chosen    bool `json:"chosen"`
	ChoicesOn int  `json:"choices_on"`
	ChoicesOf int  `json:"choices_of"`
	AlertSettings
}

func (s *server) alertData(w http.ResponseWriter) (AlertData, bool) {
	ad, ok := s.data.(AlertData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "no alert store")
	}
	return ad, ok
}

// alerts is GET /api/alerts?limit=&before=<incident id>&open=1.
func (s *server) alerts(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.alertData(w)
	if !ok {
		return
	}
	q := store.IncidentQuery{Open: r.URL.Query().Get("open") == "1"}
	q.Limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	q.BeforeID, _ = strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	list, err := ad.Incidents(ctx, q)
	if err != nil {
		s.log.Error("api: alerts", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load alerts")
		return
	}
	open, err := ad.Incidents(ctx, store.IncidentQuery{Open: true, Limit: 500})
	if err != nil {
		s.log.Error("api: alerts", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load alerts")
		return
	}
	warnings := 0
	for _, in := range open {
		if in.Warning {
			warnings++
		}
	}
	out := AlertList{Open: len(open) - warnings, Warnings: warnings, Incidents: []IncidentDTO{}, Targets: []alert.TargetInfo{}, Tests: []NotificationDTO{},
		AlertSettings: s.alertSettings}
	if out.Rules == nil {
		out.Rules = []AlertRuleDTO{}
	}
	for _, in := range list {
		out.Incidents = append(out.Incidents, incidentDTO(in))
	}
	if s.alerter != nil {
		if ts := s.alerter.TargetList(ctx); ts != nil {
			out.Targets = ts
		}
		if re, ok := s.alerter.(RuleEditor); ok {
			out.Editable = true
			out.Rules = []AlertRuleDTO{}
			for _, r := range re.RuleList(ctx) {
				out.Rules = append(out.Rules, AlertRuleDTO{Name: r.Name, Kinds: r.Kinds, Device: r.Device, Service: r.Service,
					Notify: r.Notify, CooldownS: r.CooldownS, Immediate: r.Immediate, RemindS: r.RemindS, From: r.From})
			}
		}
	}
	if c, ok := s.alerter.(Chooser); ok {
		if m, chosen, err := c.Choices(ctx); err == nil {
			out.Chosen = chosen
			for i := range alert.Topics {
				t := &alert.Topics[i]
				if t.Own {
					continue
				}
				out.ChoicesOf++
				if m[t.ID].On {
					out.ChoicesOn++
				}
			}
		}
	}
	if ns, err := ad.Notifications(ctx, 50); err == nil {
		for _, n := range ns {
			if n.Kind == store.NotifyTest && len(out.Tests) < 10 {
				out.Tests = append(out.Tests, notificationDTO(n))
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// alertByID is GET /api/alerts/{id}.
func (s *server) alertByID(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.alertData(w)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "bad incident id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	in, err := ad.IncidentByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such incident")
	case err != nil:
		s.log.Error("api: alert", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the incident")
	default:
		writeJSON(w, http.StatusOK, incidentDTO(in))
	}
}

// ackAlert is POST /api/alerts/{id}/ack {"acked": true}: somebody knows about an open problem, so nobody is reminded of it.
// It stays on the page. false takes it back.
func (s *server) ackAlert(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.alertData(w)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "bad incident id")
		return
	}
	var body struct {
		Acked *bool `json:"acked"`
	}
	if !decodeStrict(w, r, &body) {
		return
	}
	if body.Acked == nil {
		writeError(w, http.StatusBadRequest, `body must be {"acked": true} or {"acked": false}`)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	by, at := "", time.Time{}
	if *body.Acked {
		at = time.Now().UTC()
		if by = requestUser(r); by == "anonymous" {
			by = "" // no login here: nobody to name
		}
	}
	switch err := ad.Acknowledge(ctx, id, by, at); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusConflict, "this problem is over already")
		return
	case err != nil:
		s.log.Error("api: acknowledge", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save it")
		return
	}
	s.broker.PublishAlerts()
	s.alertByID(w, r)
}

// testLock: one test message at a time (each can take up to alert.SendTimeout).
var testLock sync.Mutex

// alertTest is POST /api/alerts/test {"target": "<name>"}: send a test message now.
func (s *server) alertTest(w http.ResponseWriter, r *http.Request) {
	if s.alerter == nil {
		writeError(w, http.StatusServiceUnavailable, "alerts are not running")
		return
	}
	var body struct {
		Target string `json:"target"`
		URL    string `json:"url"` // a target not saved yet
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || (body.Target == "") == (body.URL == "") {
		writeError(w, http.StatusBadRequest, `body must be {"target": "<name>"} or {"url": "<shoutrrr URL>"}`)
		return
	}
	if body.Target != "" {
		known := false
		for _, t := range s.alerter.TargetList(r.Context()) {
			known = known || t.Name == body.Target
		}
		if !known {
			writeError(w, http.StatusNotFound, "no target named "+strconv.Quote(body.Target))
			return
		}
	}
	if !testLock.TryLock() {
		writeError(w, http.StatusTooManyRequests, "a test message is already being sent")
		return
	}
	defer testLock.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), alert.SendTimeout+5*time.Second)
	defer cancel()
	test := func() error { return s.alerter.Test(ctx, body.Target) }
	if body.URL != "" {
		test = func() error { return s.alerter.TestURL(ctx, body.URL) }
	}
	if err := test(); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// putTarget is PUT /api/alerts/targets/{name} {"url": "<shoutrrr URL>"}: add or
// replace a target (decision 0015). The URL is stored sealed and never returned.
func (s *server) putTarget(w http.ResponseWriter, r *http.Request) {
	if s.alerter == nil {
		writeError(w, http.StatusServiceUnavailable, "alerts are not running")
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || body.URL == "" {
		writeError(w, http.StatusBadRequest, `body must be {"url": "<shoutrrr URL>"}`)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	switch err := s.alerter.SaveTarget(ctx, r.PathValue("name"), body.URL); {
	case errors.Is(err, alert.ErrTargetFromConfig):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{"saved": r.PathValue("name")})
	}
}

// deleteTarget is DELETE /api/alerts/targets/{name}.
func (s *server) deleteTarget(w http.ResponseWriter, r *http.Request) {
	if s.alerter == nil {
		writeError(w, http.StatusServiceUnavailable, "alerts are not running")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	switch err := s.alerter.RemoveTarget(ctx, r.PathValue("name")); {
	case errors.Is(err, alert.ErrTargetFromConfig):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such target")
	case errors.Is(err, alert.ErrTargetInUse):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		s.log.Error("api: remove target", "err", err)
		writeError(w, http.StatusInternalServerError, "could not remove the target")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"removed": r.PathValue("name")})
	}
}

func (s *server) ruleEditor(w http.ResponseWriter) (RuleEditor, bool) {
	re, ok := s.alerter.(RuleEditor)
	if s.alerter == nil || !ok {
		writeError(w, http.StatusServiceUnavailable, "rules can't be edited here")
	}
	return re, ok && s.alerter != nil
}

// putRule is PUT /api/alerts/rules/{name} {kinds, notify, device?, service?,
// cooldown_s, immediate}: add or replace a rule made in the app (decision 0027).
func (s *server) putRule(w http.ResponseWriter, r *http.Request) {
	re, ok := s.ruleEditor(w)
	if !ok {
		return
	}
	var body alert.RuleInfo
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `body must be {"kinds": [...], "notify": [...]}`)
		return
	}
	body.Name = r.PathValue("name")
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	switch err := re.SaveRule(ctx, body); {
	case errors.Is(err, alert.ErrRuleFromConfig):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		s.broker.PublishAlerts()
		writeJSON(w, http.StatusOK, map[string]any{"saved": body.Name})
	}
}

// deleteRule is DELETE /api/alerts/rules/{name}.
func (s *server) deleteRule(w http.ResponseWriter, r *http.Request) {
	re, ok := s.ruleEditor(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	switch err := re.RemoveRule(ctx, r.PathValue("name")); {
	case errors.Is(err, alert.ErrRuleFromConfig):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such rule")
	case err != nil:
		s.log.Error("api: remove rule", "err", err)
		writeError(w, http.StatusInternalServerError, "could not remove the rule")
	default:
		s.broker.PublishAlerts()
		writeJSON(w, http.StatusOK, map[string]any{"removed": r.PathValue("name")})
	}
}
