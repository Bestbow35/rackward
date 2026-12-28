package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Incident states.
const (
	IncidentOpen       = "open"       // the root cause is down
	IncidentRecovering = "recovering" // the root cause cleared; waiting for what it took down
	IncidentResolved   = "resolved"
)

// Alert states.
const (
	AlertPending    = "pending"    // waiting for a fresh look before its root cause is decided
	AlertRoot       = "root"       // it is (part of) the incident's root cause
	AlertSuppressed = "suppressed" // an ancestor is the root cause
	AlertDropped    = "dropped"    // it cleared before anything was sent
)

// Notification kinds and states.
const (
	NotifyProblem  = "problem"
	NotifyRecovery = "recovery"
	NotifyTest     = "test"

	NotifyQueued    = "queued"
	NotifySent      = "sent"
	NotifyFailed    = "failed" // gave up after the last attempt
	NotifyCancelled = "cancelled"
)

// Incident is one root cause and everything that joined it (M6, decision 0013).
type Incident struct {
	ID         int64
	Key        string // service:<id> | device:<id> | link:<id>
	Title      string
	Cause      string
	Roots      []string // keys of the down things it was opened for
	Covers     []string // keys whose problems join it
	DeviceID   string
	ServiceID  int64
	LinkID     string
	Notice     bool
	Warning    bool // it needs a look but works: open until that is over (decision 0173)
	State      string
	OpenedAt   time.Time
	ClearedAt  time.Time
	ResolvedAt time.Time
	Note       string
	// AckedAt, AckedBy: somebody knows (decision 0173). Written by Acknowledge only, never with the rest.
	AckedAt time.Time
	AckedBy string
	Told    Told // what the last message about it knew; nil = not looked at yet

	Alerts        []Alert
	Notifications []Notification
}

// Alert is one event a rule matched.
type Alert struct {
	ID           int64
	IncidentID   int64 // 0 while pending or dropped
	Rule         string
	EventID      int64
	Kind         string
	Subject      string
	Summary      string
	State        string
	SuppressedBy string // device ID
	CreatedAt    time.Time
	RecoveredAt  time.Time
}

// Notification is one message to one target.
type Notification struct {
	ID         int64
	IncidentID int64 // 0 = a test message
	Rule       string
	Target     string
	Kind       string
	State      string
	Due        time.Time
	SentAt     time.Time
	Attempts   int
	Error      string
	Title      string
	Body       string
	CreatedAt  time.Time
	Again      string // a problem message after the first one: AgainReminder or AgainWorse (decision 0173)
}

// What one more message about the same problem is for.
const (
	AgainReminder = "reminder"
	AgainWorse    = "worse"
)

// Told is, by root of an incident, what was wrong with it and how much of it.
type Told map[string]map[string]float64

// LiveAlerts is the alert loop's working set.
type LiveAlerts struct {
	Pending   []Alert
	Incidents []Incident     // not resolved, with their alerts and notifications
	Queued    []Notification // every queued notification, resolved incidents' included
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// alertCursor is the setting that holds the last event the alert rules saw.
const alertCursor = "alerts.last_event"

// AlertCursor is the last event the alert rules saw; ok is false before the first one.
func (s *Store) AlertCursor(ctx context.Context) (id int64, ok bool, err error) {
	v, ok, err := s.Setting(ctx, alertCursor)
	if err != nil || !ok {
		return 0, false, err
	}
	id, err = strconv.ParseInt(v, 10, 64)
	return id, err == nil, nil
}

// AddAlertsThrough records the alerts for the events up to through, and that
// those events are done, in one step: after a crash or an error none of them
// is lost or alerted twice (decision 0131).
func (s *Store) AddAlertsThrough(ctx context.Context, as []Alert, through int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := addAlerts(ctx, tx, as); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO setting (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, alertCursor, strconv.FormatInt(through, 10)); err != nil {
		return fmt.Errorf("store: alert cursor: %w", err)
	}
	return tx.Commit()
}

// AddAlerts records alerts as pending and returns them with IDs.
func (s *Store) AddAlerts(ctx context.Context, as []Alert) ([]Alert, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	out, err := addAlerts(ctx, tx, as)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func addAlerts(ctx context.Context, tx *sql.Tx, as []Alert) ([]Alert, error) {
	out := make([]Alert, 0, len(as))
	for _, a := range as {
		if a.State == "" {
			a.State = AlertPending
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO alert (incident_id, rule, event_id, kind, subject, summary, state,
			suppressed_by_device_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			nullID(a.IncidentID), a.Rule, nullID(a.EventID), a.Kind, a.Subject, a.Summary, a.State,
			nullStr(a.SuppressedBy), ts(a.CreatedAt)).Scan(&a.ID); err != nil {
			return nil, fmt.Errorf("store: alert: %w", err)
		}
		out = append(out, a)
	}
	return out, nil
}

// UpdateAlert saves an alert's incident, state, suppressor and recovery time.
func (s *Store) UpdateAlert(ctx context.Context, a Alert) error {
	_, err := s.db.ExecContext(ctx, `UPDATE alert SET incident_id = ?, state = ?, suppressed_by_device_id = ?,
		recovered_at = ? WHERE id = ?`, nullID(a.IncidentID), a.State, s.existingDevice(ctx, a.SuppressedBy),
		optTS(a.RecoveredAt), a.ID)
	if err != nil {
		return fmt.Errorf("store: alert %d: %w", a.ID, err)
	}
	return nil
}

// existingDevice returns id if that device exists (for nullable device FKs), else nil.
func (s *Store) existingDevice(ctx context.Context, id string) any {
	if id == "" {
		return nil
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, id).Scan(&n); err != nil || n == 0 {
		return nil
	}
	return id
}

func (s *Store) existingService(ctx context.Context, id int64) any {
	if id == 0 {
		return nil
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM service WHERE id = ?`, id).Scan(&n); err != nil || n == 0 {
		return nil
	}
	return id
}

// CreateIncident inserts an incident and returns its ID.
func (s *Store) CreateIncident(ctx context.Context, in Incident) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO incident (key, title, cause, roots, covers, device_id, service_id,
		link_id, notice, state, opened_at, cleared_at, resolved_at, note, warning, told)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`, in.Key, in.Title, in.Cause, js(nonNilStrings(in.Roots)), js(nonNilStrings(in.Covers)),
		s.existingDevice(ctx, in.DeviceID), s.existingService(ctx, in.ServiceID), nullStr(in.LinkID), b2i(in.Notice),
		in.State, ts(in.OpenedAt), optTS(in.ClearedAt), optTS(in.ResolvedAt), in.Note, b2i(in.Warning), toldJS(in.Told)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: incident: %w", err)
	}
	return id, nil
}

func toldJS(t Told) string {
	if t == nil {
		return ""
	}
	return js(t)
}

// UpdateIncident saves an incident's mutable fields (not its alerts or notifications, nor who acknowledged it).
func (s *Store) UpdateIncident(ctx context.Context, in Incident) error {
	_, err := s.db.ExecContext(ctx, `UPDATE incident SET key = ?, title = ?, cause = ?, roots = ?, covers = ?,
		device_id = ?, service_id = ?, link_id = ?, state = ?, cleared_at = ?, resolved_at = ?, note = ?, told = ? WHERE id = ?`,
		in.Key, in.Title, in.Cause, js(nonNilStrings(in.Roots)), js(nonNilStrings(in.Covers)),
		s.existingDevice(ctx, in.DeviceID), s.existingService(ctx, in.ServiceID), nullStr(in.LinkID), in.State,
		optTS(in.ClearedAt), optTS(in.ResolvedAt), in.Note, toldJS(in.Told), in.ID)
	if err != nil {
		return fmt.Errorf("store: incident %d: %w", in.ID, err)
	}
	return nil
}

// Acknowledge records that by knows about an open problem since at (decision 0173): a reminder that is still waiting isn't
// sent. A zero at takes it back. ErrNotFound: there is no such problem, or it is over.
func (s *Store) Acknowledge(ctx context.Context, id int64, by string, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE incident SET acked_at = ?, acked_by = ? WHERE id = ? AND notice = 0 AND state <> 'resolved'`,
		optTS(at), by, id)
	if err != nil {
		return fmt.Errorf("store: acknowledge %d: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	if !at.IsZero() {
		if _, err := tx.ExecContext(ctx, `UPDATE notification SET state = 'cancelled', error = 'acknowledged'
			WHERE incident_id = ? AND again = 'reminder' AND state = 'queued'`, id); err != nil {
			return fmt.Errorf("store: acknowledge %d: %w", id, err)
		}
	}
	return tx.Commit()
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// AddNotification queues a notification and returns its ID.
func (s *Store) AddNotification(ctx context.Context, n Notification) (int64, error) {
	if n.State == "" {
		n.State = NotifyQueued
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO notification (incident_id, rule, target, kind, state, due_at, sent_at,
		attempts, error, title, body, created_at, again) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		nullID(n.IncidentID), n.Rule, n.Target, n.Kind, n.State, ts(n.Due), optTS(n.SentAt), n.Attempts, n.Error,
		n.Title, n.Body, ts(n.CreatedAt), n.Again).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: notification: %w", err)
	}
	return id, nil
}

// UpdateNotification saves a notification's delivery state and text.
func (s *Store) UpdateNotification(ctx context.Context, n Notification) error {
	_, err := s.db.ExecContext(ctx, `UPDATE notification SET state = ?, due_at = ?, sent_at = ?, attempts = ?, error = ?,
		title = ?, body = ? WHERE id = ?`, n.State, ts(n.Due), optTS(n.SentAt), n.Attempts, n.Error, n.Title, n.Body, n.ID)
	if err != nil {
		return fmt.Errorf("store: notification %d: %w", n.ID, err)
	}
	return nil
}

// LastProblemSent is when rule last sent a problem message about the same
// thing as incident id (an incident with the same key), not counting that
// incident's own messages, nor reminders, nor a warning before the problem. Zero if never. The rule's cooldown runs from there.
func (s *Store) LastProblemSent(ctx context.Context, rule string, incidentID int64) (time.Time, error) {
	var t sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT max(n.sent_at) FROM notification n JOIN incident i ON i.id = n.incident_id
		WHERE n.rule = ? AND n.kind = 'problem' AND n.state = 'sent' AND n.again = '' AND n.incident_id <> ?
		AND EXISTS (SELECT 1 FROM incident me WHERE me.id = ? AND me.key = i.key AND i.warning <= me.warning)`, rule, incidentID, incidentID).Scan(&t)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: last sent: %w", err)
	}
	if !t.Valid || t.String == "" {
		return time.Time{}, nil
	}
	return parseTS(t.String), nil
}

const incidentSelect = `SELECT id, key, title, cause, roots, covers, COALESCE(device_id,''), COALESCE(service_id,0),
	COALESCE(link_id,''), notice, state, opened_at, cleared_at, resolved_at, note, warning, told, acked_at, acked_by FROM incident`

func scanIncident(rows interface{ Scan(...any) error }) (Incident, error) {
	var in Incident
	var roots, covers, opened, cleared, resolved, told, acked string
	var notice int
	if err := rows.Scan(&in.ID, &in.Key, &in.Title, &in.Cause, &roots, &covers, &in.DeviceID, &in.ServiceID, &in.LinkID,
		&notice, &in.State, &opened, &cleared, &resolved, &in.Note, &in.Warning, &told, &acked, &in.AckedBy); err != nil {
		return in, err
	}
	_ = json.Unmarshal([]byte(roots), &in.Roots)
	_ = json.Unmarshal([]byte(covers), &in.Covers)
	in.Notice = notice == 1
	in.OpenedAt, in.ClearedAt, in.ResolvedAt = parseTS(opened), parseOptTS(cleared), parseOptTS(resolved)
	in.AckedAt = parseOptTS(acked)
	if told != "" {
		_ = json.Unmarshal([]byte(told), &in.Told)
	}
	return in, nil
}

const alertSelect = `SELECT id, COALESCE(incident_id,0), rule, COALESCE(event_id,0), kind, subject, summary, state,
	COALESCE(suppressed_by_device_id,''), created_at, recovered_at FROM alert`

func scanAlert(rows interface{ Scan(...any) error }) (Alert, error) {
	var a Alert
	var created, recovered string
	if err := rows.Scan(&a.ID, &a.IncidentID, &a.Rule, &a.EventID, &a.Kind, &a.Subject, &a.Summary, &a.State,
		&a.SuppressedBy, &created, &recovered); err != nil {
		return a, err
	}
	a.CreatedAt, a.RecoveredAt = parseTS(created), parseOptTS(recovered)
	return a, nil
}

const notificationSelect = `SELECT id, COALESCE(incident_id,0), rule, target, kind, state, due_at, sent_at, attempts,
	error, title, body, created_at, again FROM notification`

func scanNotification(rows interface{ Scan(...any) error }) (Notification, error) {
	var n Notification
	var due, sent, created string
	if err := rows.Scan(&n.ID, &n.IncidentID, &n.Rule, &n.Target, &n.Kind, &n.State, &due, &sent, &n.Attempts, &n.Error,
		&n.Title, &n.Body, &created, &n.Again); err != nil {
		return n, err
	}
	n.Due, n.SentAt, n.CreatedAt = parseTS(due), parseOptTS(sent), parseTS(created)
	return n, nil
}

// LiveAlerts loads the alert loop's working set.
func (s *Store) LiveAlerts(ctx context.Context) (*LiveAlerts, error) {
	live := &LiveAlerts{}
	err := s.each(ctx, "pending alerts", alertSelect+` WHERE state = 'pending' ORDER BY id`, func(rows *sql.Rows) error {
		a, err := scanAlert(rows)
		live.Pending = append(live.Pending, a)
		return err
	})
	if err != nil {
		return nil, err
	}
	live.Incidents, err = s.incidents(ctx, `WHERE state <> 'resolved' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "queued notifications", notificationSelect+` WHERE state = 'queued' ORDER BY id`,
		func(rows *sql.Rows) error {
			n, err := scanNotification(rows)
			live.Queued = append(live.Queued, n)
			return err
		})
	if err != nil {
		return nil, err
	}
	return live, nil
}

// IncidentQuery pages through incident history.
type IncidentQuery struct {
	Limit    int   // default 50
	BeforeID int64 // only incidents with id < BeforeID
	Open     bool  // only unresolved ones
	Problems bool  // no warnings
}

// Incidents returns incidents, newest first, with their alerts and notifications.
func (s *Store) Incidents(ctx context.Context, q IncidentQuery) ([]Incident, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	where, args := []string{"1=1"}, []any{}
	if q.BeforeID > 0 {
		where, args = append(where, "id < ?"), append(args, q.BeforeID)
	}
	if q.Open {
		where = append(where, "state <> 'resolved'")
	}
	if q.Problems {
		where = append(where, "warning = 0")
	}
	args = append(args, q.Limit)
	return s.incidents(ctx, "WHERE "+strings.Join(where, " AND ")+" ORDER BY id DESC LIMIT ?", args...)
}

// IncidentByID returns one incident with its alerts and notifications.
func (s *Store) IncidentByID(ctx context.Context, id int64) (Incident, error) {
	list, err := s.incidents(ctx, "WHERE id = ?", id)
	if err != nil {
		return Incident{}, err
	}
	if len(list) == 0 {
		return Incident{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) incidents(ctx context.Context, tail string, args ...any) ([]Incident, error) {
	var out []Incident
	idx := map[int64]int{}
	err := s.each(ctx, "incidents", incidentSelect+" "+tail, func(rows *sql.Rows) error {
		in, err := scanIncident(rows)
		if err == nil {
			idx[in.ID] = len(out)
			out = append(out, in)
		}
		return err
	}, args...)
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]any, 0, len(out))
	for _, in := range out {
		ids = append(ids, in.ID)
	}
	in := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ") + ")"
	err = s.each(ctx, "incident alerts", alertSelect+` WHERE incident_id IN `+in+` ORDER BY id`, func(rows *sql.Rows) error {
		a, err := scanAlert(rows)
		if err == nil {
			out[idx[a.IncidentID]].Alerts = append(out[idx[a.IncidentID]].Alerts, a)
		}
		return err
	}, ids...)
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "incident notifications", notificationSelect+` WHERE incident_id IN `+in+` ORDER BY id`,
		func(rows *sql.Rows) error {
			n, err := scanNotification(rows)
			if err == nil {
				out[idx[n.IncidentID]].Notifications = append(out[idx[n.IncidentID]].Notifications, n)
			}
			return err
		}, ids...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Notifications returns the newest notifications (tests included), newest first.
func (s *Store) Notifications(ctx context.Context, limit int) ([]Notification, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	var out []Notification
	err := s.each(ctx, "notifications", notificationSelect+` ORDER BY id DESC LIMIT ?`, func(rows *sql.Rows) error {
		n, err := scanNotification(rows)
		out = append(out, n)
		return err
	}, limit)
	return out, err
}
