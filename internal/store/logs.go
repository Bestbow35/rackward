package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Logs (decision 0021, migration 00017): log_entry is written only through
// SaveLogs, by internal/logs. Reads page newest first by (ts, id).

// LogCursor is a position in the newest-first order: entries strictly older
// than it come next.
type LogCursor struct {
	TS time.Time
	ID int64
}

// LogQuery filters log entries. Zero values don't filter.
type LogQuery struct {
	From, To    time.Time // [From, To)
	Categories  []string
	MinSeverity int // model.Severity.Rank()
	DeviceID    string
	Origins     []string
	Source      string
	Actor       string
	Remote      string
	Host        string
	Outcome     string
	// Text: every word must appear in the message, actor, host, address,
	// app or subject (case-insensitive).
	Text   string
	Before *LogCursor
	// AfterID: only entries stored after this ID (live tail), any ts.
	AfterID int64
	Limit   int
}

const logColumns = `id, ts, received_at, origin, source, category, action, severity, outcome,
	COALESCE(device_id,''), host, host_ip, app, actor, remote, subject, message, COALESCE(attrs,''), COALESCE(event_id,0)`

func scanLog(rows *sql.Rows) (model.LogEntry, error) {
	var e model.LogEntry
	var t, recv, cat, sev, attrs string
	if err := rows.Scan(&e.ID, &t, &recv, &e.Origin, &e.Source, &cat, &e.Action, &sev, &e.Outcome, &e.DeviceID,
		&e.Host, &e.HostIP, &e.App, &e.Actor, &e.Remote, &e.Subject, &e.Message, &attrs, &e.EventID); err != nil {
		return e, err
	}
	e.TS, e.ReceivedAt = parseTS(t), parseTS(recv)
	e.Category, e.Severity = model.LogCategory(cat), model.Severity(sev)
	if attrs != "" {
		_ = json.Unmarshal([]byte(attrs), &e.Attrs)
	}
	return e, nil
}

// SaveLogs stores entries in one transaction and returns the ones that are
// new or changed, with their IDs. An entry with a Key replaces the stored
// entry with the same origin + source + key when its message, outcome or
// severity changed (a task that finished), and is skipped otherwise; an
// entry with an EventID is stored once.
func (s *Store) SaveLogs(ctx context.Context, entries []model.LogEntry) ([]model.LogEntry, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO log_entry (ts, received_at, origin, source, category, action, severity, sev,
		outcome, device_id, host, host_ip, app, actor, remote, subject, message, attrs, event_id, dedup)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (origin, source, dedup) WHERE dedup IS NOT NULL DO UPDATE SET
			ts = excluded.ts, severity = excluded.severity, sev = excluded.sev, outcome = excluded.outcome,
			message = excluded.message, attrs = excluded.attrs, action = excluded.action, category = excluded.category,
			device_id = COALESCE(excluded.device_id, log_entry.device_id)
			WHERE log_entry.message <> excluded.message OR log_entry.outcome <> excluded.outcome
				OR log_entry.severity <> excluded.severity
		ON CONFLICT (event_id) WHERE event_id IS NOT NULL DO NOTHING
		RETURNING id`)
	if err != nil {
		return nil, fmt.Errorf("store: logs: %w", err)
	}
	defer func() { _ = stmt.Close() }()
	now := time.Now().UTC()
	var out []model.LogEntry
	for _, e := range entries {
		if e.ReceivedAt.IsZero() {
			e.ReceivedAt = now
		}
		if e.TS.IsZero() {
			e.TS = e.ReceivedAt
		}
		if e.Severity == "" {
			e.Severity = model.SevInfo
		}
		if e.Category == "" {
			e.Category = model.LogSystem
		}
		var dedup, event, dev any
		if e.Key != "" {
			dedup = e.Key
		}
		if e.EventID > 0 {
			event = e.EventID
		}
		if e.DeviceID != "" {
			dev = e.DeviceID
		}
		var id int64
		err := stmt.QueryRowContext(ctx, ts(e.TS), ts(e.ReceivedAt), e.Origin, e.Source, string(e.Category), e.Action,
			string(e.Severity), e.Severity.Rank(), e.Outcome, dev, e.Host, e.HostIP, e.App, e.Actor, e.Remote, e.Subject,
			e.Message, jsOrNull(e.Attrs), event, dedup).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			continue // already stored, unchanged
		}
		if err != nil {
			return nil, fmt.Errorf("store: log entry: %w", err)
		}
		e.ID = id
		out = append(out, e)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit logs: %w", err)
	}
	return out, nil
}

func likeEscape(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(s)) + "%"
}

func in(col string, vals []string, where []string, args []any) ([]string, []any) {
	if len(vals) == 0 {
		return where, args
	}
	where = append(where, col+" IN ("+strings.TrimSuffix(strings.Repeat("?, ", len(vals)), ", ")+")")
	for _, v := range vals {
		args = append(args, v)
	}
	return where, args
}

// where builds the filter. skipCategory leaves the category filter out (the
// summary counts every category over the other filters).
func (q LogQuery) where(skipCategory bool) (string, []any) {
	where, args := []string{"1=1"}, []any{}
	if !q.From.IsZero() {
		where, args = append(where, "ts >= ?"), append(args, ts(q.From))
	}
	if !q.To.IsZero() {
		where, args = append(where, "ts < ?"), append(args, ts(q.To))
	}
	if !skipCategory {
		where, args = in("category", q.Categories, where, args)
	}
	where, args = in("origin", q.Origins, where, args)
	if q.MinSeverity > 0 {
		where, args = append(where, "sev >= ?"), append(args, q.MinSeverity)
	}
	for _, f := range []struct{ col, val string }{
		{"device_id", q.DeviceID}, {"source", q.Source}, {"actor", q.Actor}, {"remote", q.Remote},
		{"host", q.Host}, {"outcome", q.Outcome},
	} {
		if f.val != "" {
			where, args = append(where, f.col+" = ?"), append(args, f.val)
		}
	}
	for _, w := range strings.Fields(q.Text) {
		p := likeEscape(w)
		where = append(where, `(lower(message) LIKE ? ESCAPE '\' OR lower(actor) LIKE ? ESCAPE '\' OR lower(host) LIKE ? ESCAPE '\'
			OR lower(remote) LIKE ? ESCAPE '\' OR lower(app) LIKE ? ESCAPE '\' OR lower(subject) LIKE ? ESCAPE '\'
			OR host_ip LIKE ? ESCAPE '\')`)
		args = append(args, p, p, p, p, p, p, p)
	}
	if q.Before != nil {
		where = append(where, "(ts < ? OR (ts = ? AND id < ?))")
		args = append(args, ts(q.Before.TS), ts(q.Before.TS), q.Before.ID)
	}
	if q.AfterID > 0 {
		where, args = append(where, "id > ?"), append(args, q.AfterID)
	}
	return strings.Join(where, " AND "), args
}

// Logs returns matching entries, newest first.
func (s *Store) Logs(ctx context.Context, q LogQuery) ([]model.LogEntry, error) {
	if q.Limit <= 0 || q.Limit > 50000 {
		q.Limit = 200
	}
	where, args := q.where(false)
	args = append(args, q.Limit)
	var out []model.LogEntry
	err := s.each(ctx, "logs", `SELECT `+logColumns+` FROM log_entry WHERE `+where+ //nolint:gosec // where is built from constants
		` ORDER BY ts DESC, id DESC LIMIT ?`, func(rows *sql.Rows) error {
		e, err := scanLog(rows)
		if err == nil {
			out = append(out, e)
		}
		return err
	}, args...)
	return out, err
}

// LogEntry returns one entry.
func (s *Store) LogEntry(ctx context.Context, id int64) (model.LogEntry, error) {
	var out []model.LogEntry
	err := s.each(ctx, "log entry", `SELECT `+logColumns+` FROM log_entry WHERE id = ?`, func(rows *sql.Rows) error {
		e, err := scanLog(rows)
		if err == nil {
			out = append(out, e)
		}
		return err
	}, id)
	if err != nil {
		return model.LogEntry{}, err
	}
	if len(out) == 0 {
		return model.LogEntry{}, ErrNotFound
	}
	return out[0], nil
}

// LogBucket is one bar of the timeline: entries per severity band.
type LogBucket struct {
	Start   time.Time `json:"t"`
	Info    int       `json:"info"`    // debug, info, notice
	Warning int       `json:"warning"` // warning
	Error   int       `json:"error"`   // error, critical
}

// LogSummary is what the logs page shows above the list.
type LogSummary struct {
	Total      int            `json:"total"`
	Categories map[string]int `json:"categories"` // over every filter but the category
	Severities map[string]int `json:"severities"`
	Failures   int            `json:"failures"` // outcome = failure
	// FailedLogins: sign-ins and SSH attempts that failed, by address.
	FailedLogins []Count     `json:"failed_logins"`
	Buckets      []LogBucket `json:"buckets"`
	BucketSec    int         `json:"bucket_s"`
	// Recurring: the warnings and errors that happened most often, grouped
	// by what they say (a broken timer failing every two minutes is one row).
	Recurring []Recurring `json:"recurring"`
}

// Recurring is one warning or error seen again and again.
type Recurring struct {
	Category  string    `json:"category"`
	Action    string    `json:"action,omitempty"`
	Severity  string    `json:"severity"`
	App       string    `json:"app,omitempty"`
	Subject   string    `json:"subject,omitempty"`
	Actor     string    `json:"actor,omitempty"`
	Remote    string    `json:"remote,omitempty"`
	Message   string    `json:"message"` // one of them, as an example
	N         int       `json:"n"`
	DeviceIDs []string  `json:"device_ids"`
	Hosts     []string  `json:"hosts"` // as logged, for entries on no device
	Last      time.Time `json:"last"`
}

// recurringMin: how often a warning must repeat to be listed.
const recurringMin = 3

// Count is a value with how often it appears.
type Count struct {
	Value string `json:"value"`
	N     int    `json:"n"`
}

// LogSummary counts entries over q (Before/AfterID/Limit are ignored) and
// cuts [from, to) into buckets of bucket each.
func (s *Store) LogSummary(ctx context.Context, q LogQuery, bucket time.Duration) (*LogSummary, error) {
	q.Before, q.AfterID = nil, 0
	out := &LogSummary{Categories: map[string]int{}, Severities: map[string]int{}, FailedLogins: []Count{}, Buckets: []LogBucket{}}
	where, args := q.where(true)
	if err := s.each(ctx, "log categories", `SELECT category, count(*) FROM log_entry WHERE `+where+ //nolint:gosec // built from constants
		` GROUP BY category`, func(rows *sql.Rows) error {
		var c string
		var n int
		if err := rows.Scan(&c, &n); err != nil {
			return err
		}
		out.Categories[c] = n
		return nil
	}, args...); err != nil {
		return nil, err
	}
	where, args = q.where(false)
	if err := s.each(ctx, "log severities", `SELECT severity, count(*), sum(outcome = 'failure') FROM log_entry WHERE `+where+ //nolint:gosec // built from constants
		` GROUP BY severity`, func(rows *sql.Rows) error {
		var sev string
		var n, f int
		if err := rows.Scan(&sev, &n, &f); err != nil {
			return err
		}
		out.Severities[sev] = n
		out.Total += n
		out.Failures += f
		return nil
	}, args...); err != nil {
		return nil, err
	}
	if err := s.each(ctx, "failed logins", `SELECT remote, count(*) FROM log_entry WHERE `+where+ //nolint:gosec // built from constants
		` AND outcome = 'failure' AND category IN ('login', 'access') AND remote <> '' GROUP BY remote ORDER BY 2 DESC LIMIT 5`,
		func(rows *sql.Rows) error {
			var c Count
			if err := rows.Scan(&c.Value, &c.N); err != nil {
				return err
			}
			out.FailedLogins = append(out.FailedLogins, c)
			return nil
		}, args...); err != nil {
		return nil, err
	}
	out.Recurring = []Recurring{}
	// Known entries group by what they are (an SSH failure's port differs every
	// time); lines no rule knew group by their text.
	if err := s.each(ctx, "recurring", `SELECT category, action, max(severity), app, subject, actor, remote, max(message), count(*),
		COALESCE(group_concat(DISTINCT device_id), ''), COALESCE(group_concat(DISTINCT CASE WHEN device_id IS NULL THEN host END), ''), max(ts)
		FROM log_entry WHERE `+where+` AND sev >= 3
		GROUP BY category, action, app, subject, actor, remote, CASE WHEN action IN ('', 'kernel') THEN message ELSE '' END
		HAVING count(*) >= ? ORDER BY count(*) DESC LIMIT 6`, //nolint:gosec // built from constants
		func(rows *sql.Rows) error {
			var r Recurring
			var devs, hosts, last string
			if err := rows.Scan(&r.Category, &r.Action, &r.Severity, &r.App, &r.Subject, &r.Actor, &r.Remote, &r.Message, &r.N, &devs, &hosts, &last); err != nil {
				return err
			}
			r.DeviceIDs, r.Hosts, r.Last = splitNonEmpty(devs), splitNonEmpty(hosts), parseTS(last)
			out.Recurring = append(out.Recurring, r)
			return nil
		}, append(args, recurringMin)...); err != nil {
		return nil, err
	}
	if bucket <= 0 || q.From.IsZero() || q.To.IsZero() {
		return out, nil
	}
	sec := int64(bucket / time.Second)
	out.BucketSec = int(sec)
	from := q.From.UTC().Unix()
	n := int((q.To.UTC().Unix() - from + sec - 1) / sec)
	if n > 1000 {
		return nil, fmt.Errorf("store: too many log buckets (%d)", n)
	}
	for i := range n {
		out.Buckets = append(out.Buckets, LogBucket{Start: time.Unix(from+int64(i)*sec, 0).UTC()})
	}
	bargs := append([]any{from, sec}, args...)
	err := s.each(ctx, "log timeline", `SELECT (CAST(strftime('%s', substr(ts, 1, 19)) AS INTEGER) - ?) / ? AS b,
		sum(sev <= 2), sum(sev = 3), sum(sev >= 4) FROM log_entry WHERE `+where+` GROUP BY b`, //nolint:gosec // built from constants
		func(rows *sql.Rows) error {
			var b, i, w, e int
			if err := rows.Scan(&b, &i, &w, &e); err != nil {
				return err
			}
			if b >= 0 && b < len(out.Buckets) {
				out.Buckets[b].Info, out.Buckets[b].Warning, out.Buckets[b].Error = i, w, e
			}
			return nil
		}, bargs...)
	return out, err
}

// LatestLog is the newest ts stored for an origin + source (zero if none):
// where a source's next log read starts.
func (s *Store) LatestLog(ctx context.Context, origin, source string) (time.Time, error) {
	var t sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT max(ts) FROM log_entry WHERE origin = ? AND source = ?`, origin, source).Scan(&t)
	if err != nil || !t.Valid {
		return time.Time{}, err
	}
	return parseTS(t.String), nil
}

// LastMirroredEvent is the highest event ID already copied into the log.
func (s *Store) LastMirroredEvent(ctx context.Context) (int64, error) {
	var id sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT max(event_id) FROM log_entry`).Scan(&id)
	return id.Int64, err
}

// LastEvent is the newest event's ID (0 = none yet).
func (s *Store) LastEvent(ctx context.Context) (int64, error) {
	var id int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(max(id), 0) FROM event`).Scan(&id); err != nil {
		return 0, fmt.Errorf("store: last event: %w", err)
	}
	return id, nil
}

// EventsAfter returns events with an ID above id, oldest first.
func (s *Store) EventsAfter(ctx context.Context, id int64, limit int) ([]model.Event, error) {
	var out []model.Event
	err := s.each(ctx, "events", `SELECT id, ts, kind, COALESCE(device_id,''), COALESCE(link_id,''), COALESCE(CAST(service_id AS TEXT),''),
		subject, summary, COALESCE(before,''), COALESCE(after,'') FROM event WHERE id > ? ORDER BY id LIMIT ?`, func(rows *sql.Rows) error {
		var e model.Event
		var t, kind, before, after string
		if err := rows.Scan(&e.ID, &t, &kind, &e.DeviceID, &e.LinkID, &e.ServiceID, &e.Subject, &e.Summary, &before, &after); err != nil {
			return err
		}
		e.TS, e.Kind = parseTS(t), model.EventKind(kind)
		if before != "" {
			_ = json.Unmarshal([]byte(before), &e.Before)
		}
		if after != "" {
			_ = json.Unmarshal([]byte(after), &e.After)
		}
		out = append(out, e)
		return nil
	}, id, limit)
	return out, err
}

// CountLogs counts entries for a subject in [from, now): the logs package
// uses it to see a port flapping.
func (s *Store) CountLogs(ctx context.Context, subject string, actions []string, from time.Time) (int, error) {
	where, args := in("action", actions, []string{"subject = ?", "ts >= ?"}, []any{subject, ts(from)})
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM log_entry WHERE `+strings.Join(where, " AND "), args...).Scan(&n) //nolint:gosec // built from constants
	return n, err
}

// LoginFailures is one address that kept failing to sign in (decision 0081).
type LoginFailures struct {
	Remote  string
	N       int
	Devices []string // the devices tried, by ID
	Names   []string // what was tried: device names, else the sender's host name or address
	Actors  []string // user names tried
	Last    time.Time
}

// FailedLogins lists the addresses with at least minN failed sign-ins or SSH
// attempts that happened since from (the entries LogSummary counts as failed
// logins), most first.
func (s *Store) FailedLogins(ctx context.Context, from time.Time, minN int) ([]LoginFailures, error) {
	byRemote := map[string]*LoginFailures{}
	var order []string
	err := s.each(ctx, "failed logins", `SELECT l.remote, COALESCE(l.device_id, ''),
		COALESCE(NULLIF(d.name, ''), NULLIF(d.hostname, ''), NULLIF(l.host, ''), l.host_ip), l.actor, count(*), max(l.ts)
		FROM log_entry l LEFT JOIN device d ON d.id = l.device_id
		WHERE l.ts >= ? AND l.outcome = 'failure' AND l.category IN ('login', 'access') AND l.remote <> ''
		GROUP BY 1, 2, 3, 4 ORDER BY 1, 3, 4`, func(rows *sql.Rows) error {
		var remote, dev, name, actor, last string
		var n int
		if err := rows.Scan(&remote, &dev, &name, &actor, &n, &last); err != nil {
			return err
		}
		f := byRemote[remote]
		if f == nil {
			f = &LoginFailures{Remote: remote}
			byRemote[remote] = f
			order = append(order, remote)
		}
		f.N += n
		if t := parseTS(last); t.After(f.Last) {
			f.Last = t
		}
		if dev != "" && !slices.Contains(f.Devices, dev) {
			f.Devices = append(f.Devices, dev)
		}
		if name != "" && !slices.Contains(f.Names, name) {
			f.Names = append(f.Names, name)
		}
		if actor != "" && !slices.Contains(f.Actors, actor) {
			f.Actors = append(f.Actors, actor)
		}
		return nil
	}, ts(from))
	if err != nil {
		return nil, err
	}
	var out []LoginFailures
	for _, r := range order {
		if f := byRemote[r]; f.N >= minN {
			out = append(out, *f)
		}
	}
	slices.SortStableFunc(out, func(a, b LoginFailures) int { return b.N - a.N })
	return out, nil
}

// SaveEventsOnce inserts each event unless one of the same kind and subject
// was stored within quiet before it, and returns the stored ones.
func (s *Store) SaveEventsOnce(ctx context.Context, evs []model.Event, quiet time.Duration) ([]model.Event, error) {
	if len(evs) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: events once: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var add []model.Event
	for _, e := range evs {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM event WHERE subject = ? AND kind = ? AND ts > ?`,
			e.Subject, string(e.Kind), ts(e.TS.Add(-quiet))).Scan(&n); err != nil {
			return nil, fmt.Errorf("store: events once: %w", err)
		}
		if n == 0 {
			add = append(add, e)
		}
	}
	out, err := insertEvents(ctx, tx, add)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// PruneLogs removes entries older than before, then the oldest beyond maxRows
// (0 = no cap). Rackward's own records (sign-ins, changes, events) and what
// others sent are counted apart, so a flood of messages can't push the audit
// trail out (decision 0131).
func (s *Store) PruneLogs(ctx context.Context, before time.Time, maxRows int) (int64, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM log_entry WHERE ts < ?`, ts(before))
	if err != nil {
		return 0, fmt.Errorf("store: prune logs: %w", err)
	}
	n, _ := r.RowsAffected()
	if maxRows <= 0 {
		return n, nil
	}
	for _, own := range []bool{true, false} {
		r, err = s.db.ExecContext(ctx, `DELETE FROM log_entry WHERE id IN
			(SELECT id FROM log_entry WHERE (origin = 'rackward') = ? ORDER BY ts DESC, id DESC LIMIT -1 OFFSET ?)`, own, maxRows)
		if err != nil {
			return n, fmt.Errorf("store: prune logs: %w", err)
		}
		m, _ := r.RowsAffected()
		n += m
	}
	return n, nil
}

// LogSender is a syslog sender seen recently.
type LogSender struct {
	Addr     string    `json:"addr"`
	Host     string    `json:"host"`
	DeviceID string    `json:"device_id,omitempty"`
	Last     time.Time `json:"last"`
	Count    int       `json:"count"`
}

// LogSenders lists the syslog senders with an entry since since, newest first.
func (s *Store) LogSenders(ctx context.Context, since time.Time) ([]LogSender, error) {
	out := []LogSender{}
	err := s.each(ctx, "log senders", `SELECT source, max(host), COALESCE(max(device_id),''), max(ts), count(*) FROM log_entry
		WHERE origin = 'syslog' AND ts >= ? GROUP BY source ORDER BY max(ts) DESC LIMIT 200`, func(rows *sql.Rows) error {
		var x LogSender
		var t string
		if err := rows.Scan(&x.Addr, &x.Host, &x.DeviceID, &t, &x.Count); err != nil {
			return err
		}
		x.Last = parseTS(t)
		out = append(out, x)
		return nil
	}, ts(since))
	return out, err
}

func splitNonEmpty(s string) []string {
	out := []string{}
	for _, x := range strings.Split(s, ",") {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
