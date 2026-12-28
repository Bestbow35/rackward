package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/model"
)

// Service sources (service.source).
const (
	ServiceScan   = "scan"   // found by discovery
	ServiceManual = "manual" // from config (services.manual)
	ServiceName   = "name"   // a domain name that leads to a cluster's app (decision 0143) or through a proxy (0169); its Name is the name
)

// Check is a service's check and its running state.
type Check struct {
	ID        int64
	Kind      string // tcp | http | icmp
	Target    string
	IntervalS int
	TimeoutS  int
	Expect    string
	Enabled   bool
	Insecure  bool
	Manual    bool // edited by the user: discovery leaves it alone

	Status        string // unknown | up | down | paused
	Fails         int
	Since         time.Time
	LastTS        time.Time
	LastOK        bool
	LastLatencyMS *float64
	LastDetail    string
}

// Service is a service row with its check.
type Service struct {
	ID        int64
	DeviceID  string // "" = no device (a manual service without one)
	Name      string
	Port      int
	Protocol  string
	URL       string
	Source    string
	FirstSeen time.Time
	LastSeen  time.Time
	Check     Check

	// From the device row (for the check loop and the API).
	DeviceName    string
	DevicePresent bool
	// DeviceMayBeOff: it runs in a guest that is stopped and may be (decision 0141; diff.State.OffOnPurpose, in SQL).
	DeviceMayBeOff bool
}

const serviceSelect = `SELECT s.id, COALESCE(s.device_id,''), s.name, s.port, s.protocol, s.url, s.source,
	s.first_seen, s.last_seen, c.id, c.kind, c.target, c.interval_s, c.timeout_s, c.expect, c.enabled, c.insecure,
	c.manual, c.status, c.fails, c.since, c.last_ts, c.last_ok, c.last_latency_ms, c.last_detail,
	COALESCE(NULLIF(d.name,''), d.hostname, ''), COALESCE(d.present, 1),
	COALESCE(s.device_id, '') IN (WITH RECURSIVE off (id) AS (SELECT g.id FROM guest_fine_off f JOIN device g ON g.id = f.device_id
		WHERE g.present = 1 AND g.status = 'down' UNION SELECT c.id FROM device c JOIN off ON c.parent_device_id = off.id) SELECT id FROM off)
	FROM service s JOIN "check" c ON c.id = s.check_id LEFT JOIN device d ON d.id = s.device_id`

func scanService(rows interface{ Scan(...any) error }) (Service, error) {
	var v Service
	var first, last, since, lastTS string
	var enabled, insecure, manual, lastOK, present, mayBeOff int
	var lat sql.NullFloat64
	err := rows.Scan(&v.ID, &v.DeviceID, &v.Name, &v.Port, &v.Protocol, &v.URL, &v.Source, &first, &last,
		&v.Check.ID, &v.Check.Kind, &v.Check.Target, &v.Check.IntervalS, &v.Check.TimeoutS, &v.Check.Expect,
		&enabled, &insecure, &manual, &v.Check.Status, &v.Check.Fails, &since, &lastTS, &lastOK, &lat,
		&v.Check.LastDetail, &v.DeviceName, &present, &mayBeOff)
	if err != nil {
		return v, err
	}
	v.FirstSeen, v.LastSeen = parseOptTS(first), parseOptTS(last)
	v.Check.Since, v.Check.LastTS = parseOptTS(since), parseOptTS(lastTS)
	v.Check.Enabled, v.Check.Insecure, v.Check.Manual = enabled == 1, insecure == 1, manual == 1
	v.Check.LastOK, v.DevicePresent, v.DeviceMayBeOff = lastOK == 1, present == 1, mayBeOff == 1
	if lat.Valid {
		v.Check.LastLatencyMS = &lat.Float64
	}
	return v, nil
}

func parseOptTS(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	return parseTS(s)
}

func optTS(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return ts(t)
}

// Services returns every service with its check, ordered by device name, port.
func (s *Store) Services(ctx context.Context) ([]Service, error) {
	var out []Service
	err := s.each(ctx, "services", serviceSelect+` ORDER BY lower(COALESCE(NULLIF(d.name,''), d.hostname, s.name)), s.port, s.id`,
		func(rows *sql.Rows) error {
			v, err := scanService(rows)
			if err == nil {
				out = append(out, v)
			}
			return err
		})
	return out, err
}

// ServiceByID returns one service.
func (s *Store) ServiceByID(ctx context.Context, id int64) (Service, error) {
	v, err := scanService(s.db.QueryRowContext(ctx, serviceSelect+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// Discovered is one service discovery found (checks.Found, without the import).
type Discovered struct {
	DeviceID string
	Name     string
	Port     int
	Protocol string // http | https | tcp
	Kind     string // http | tcp
	Target   string
	Insecure bool
	// Claim: a container's host. When the container has no service at this
	// port yet but its host has a scanned one (found before the container was
	// known), that service moves to the container, history and all (M14).
	Claim string
}

// SaveDiscovered records services discovery found open at now. New ones get
// a check (interval/timeout given); known ones get last_seen and, unless the
// user edited the check, the current target/kind (a guest's IP can change).
// Discovery never deletes a service: a port that stopped answering is what the
// check is for. It returns the IDs of new services.
func (s *Store) SaveDiscovered(ctx context.Context, found []Discovered, now time.Time, intervalS, timeoutS int) ([]int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var added []int64
	for _, f := range found {
		var id, checkID int64
		// The device may have been removed while it was being probed.
		if there, err := exists(ctx, tx, `SELECT count(*) FROM device WHERE id = ?`, f.DeviceID); err != nil {
			return nil, fmt.Errorf("store: find device: %w", err)
		} else if !there {
			continue
		}
		// Removed by the user, maybe while it was being probed.
		if gone, err := exists(ctx, tx, `SELECT count(*) FROM service_removed WHERE device_id = ? AND port = ? AND host = ''`,
			f.DeviceID, f.Port); err != nil {
			return nil, fmt.Errorf("store: removed services: %w", err)
		} else if gone {
			continue
		}
		err := tx.QueryRowContext(ctx, `SELECT id, check_id FROM service WHERE device_id = ? AND port = ?
			AND source NOT IN ('manual', 'name')`, f.DeviceID, f.Port).Scan(&id, &checkID)
		if errors.Is(err, sql.ErrNoRows) && f.Claim != "" {
			err = tx.QueryRowContext(ctx, `SELECT id, check_id FROM service WHERE device_id = ? AND port = ?
				AND source = ?`, f.Claim, f.Port, ServiceScan).Scan(&id, &checkID)
			if err == nil {
				if _, err := tx.ExecContext(ctx, `UPDATE service SET device_id = ?,
					updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, f.DeviceID, id); err != nil {
					return nil, fmt.Errorf("store: move service %d: %w", id, err)
				}
			}
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if err := tx.QueryRowContext(ctx, `INSERT INTO "check" (kind, target, interval_s, timeout_s, insecure)
				VALUES (?, ?, ?, ?, ?) RETURNING id`, f.Kind, f.Target, intervalS, timeoutS, b2i(f.Insecure)).Scan(&checkID); err != nil {
				return nil, fmt.Errorf("store: new check: %w", err)
			}
			if err := tx.QueryRowContext(ctx, `INSERT INTO service (device_id, name, port, protocol, source, check_id,
				first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, f.DeviceID, f.Name, f.Port,
				f.Protocol, ServiceScan, checkID, ts(now), ts(now)).Scan(&id); err != nil {
				return nil, fmt.Errorf("store: new service: %w", err)
			}
			added = append(added, id)
		case err != nil:
			return nil, fmt.Errorf("store: find service: %w", err)
		default:
			if _, err := tx.ExecContext(ctx, `UPDATE service SET name = ?, protocol = ?, last_seen = ?,
				updated_at = CASE WHEN name IS NOT ? OR protocol IS NOT ? THEN strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
				ELSE updated_at END WHERE id = ?`, f.Name, f.Protocol, ts(now), f.Name, f.Protocol, id); err != nil {
				return nil, fmt.Errorf("store: service %d: %w", id, err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE "check" SET kind = ?, target = ?, insecure = ?,
				updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
				WHERE id = ? AND manual = 0 AND (kind IS NOT ? OR target IS NOT ? OR insecure IS NOT ?)`,
				f.Kind, f.Target, b2i(f.Insecure), checkID, f.Kind, f.Target, b2i(f.Insecure)); err != nil {
				return nil, fmt.Errorf("store: check %d: %w", checkID, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit: %w", err)
	}
	return added, nil
}

// OnPort: the service is what answers at that port of the device. A name's port is where its proxy listens.
func (v *Service) OnPort(device string, port int) bool {
	return v.DeviceID == device && v.Port == port && v.Source != ServiceName
}

// SaveNames records the names that answered at now (decisions 0143, 0169), one service per device and name. A known one gets
// last_seen and, unless the user edited the check, the current target.
func (s *Store) SaveNames(ctx context.Context, found []Discovered, now time.Time, intervalS, timeoutS int) ([]int64, error) {
	var added []int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, f := range found {
			// The app may have been removed, or its name by the user, while it was asked.
			if there, err := exists(ctx, tx, `SELECT count(*) FROM device WHERE id = ? AND NOT EXISTS
				(SELECT 1 FROM service_removed WHERE device_id = device.id AND host = ?)`, f.DeviceID, f.Name); err != nil {
				return fmt.Errorf("store: name: %w", err)
			} else if !there {
				continue
			}
			var id, checkID int64
			err := tx.QueryRowContext(ctx, `SELECT id, check_id FROM service WHERE device_id = ? AND name = ? AND source = ?`,
				f.DeviceID, f.Name, ServiceName).Scan(&id, &checkID)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				if err := tx.QueryRowContext(ctx, `INSERT INTO "check" (kind, target, interval_s, timeout_s, insecure)
					VALUES (?, ?, ?, ?, ?) RETURNING id`, f.Kind, f.Target, intervalS, timeoutS, b2i(f.Insecure)).Scan(&checkID); err != nil {
					return fmt.Errorf("store: name's check: %w", err)
				}
				if err := tx.QueryRowContext(ctx, `INSERT INTO service (device_id, name, port, protocol, source, check_id,
					first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, f.DeviceID, f.Name, f.Port, f.Protocol,
					ServiceName, checkID, ts(now), ts(now)).Scan(&id); err != nil {
					return fmt.Errorf("store: name: %w", err)
				}
				added = append(added, id)
			case err != nil:
				return fmt.Errorf("store: name: %w", err)
			default:
				if _, err := tx.ExecContext(ctx, `UPDATE service SET port = ?, protocol = ?, last_seen = ? WHERE id = ?`,
					f.Port, f.Protocol, ts(now), id); err != nil {
					return fmt.Errorf("store: name %d: %w", id, err)
				}
				if _, err := tx.ExecContext(ctx, `UPDATE "check" SET kind = ?, target = ?, insecure = ?,
					updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
					WHERE id = ? AND manual = 0 AND (kind IS NOT ? OR target IS NOT ? OR insecure IS NOT ?)`,
					f.Kind, f.Target, b2i(f.Insecure), checkID, f.Kind, f.Target, b2i(f.Insecure)); err != nil {
					return fmt.Errorf("store: name's check %d: %w", checkID, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return added, nil
}

// ManualService is a service from config (services.manual), keyed by name.
type ManualService struct {
	Name      string
	DeviceID  string // "" = none
	Kind      string
	Target    string
	Port      int
	IntervalS int
	TimeoutS  int
	Expect    string
	Insecure  bool
}

// SyncManualServices makes the manual services match the config: adds,
// updates (the config is the truth for them) and removes the rest.
func (s *Store) SyncManualServices(ctx context.Context, list []ManualService) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	keep := map[string]bool{}
	for _, m := range list {
		keep[m.Name] = true
		var dev any
		if m.DeviceID != "" {
			dev = m.DeviceID
		}
		var id, checkID int64
		err := tx.QueryRowContext(ctx, `SELECT id, check_id FROM service WHERE source = 'manual' AND name = ?`, m.Name).Scan(&id, &checkID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if err := tx.QueryRowContext(ctx, `INSERT INTO "check" (kind, target, interval_s, timeout_s, expect, insecure, manual)
				VALUES (?, ?, ?, ?, ?, ?, 1) RETURNING id`, m.Kind, m.Target, m.IntervalS, m.TimeoutS, m.Expect,
				b2i(m.Insecure)).Scan(&checkID); err != nil {
				return fmt.Errorf("store: manual check %s: %w", m.Name, err)
			}
			now := ts(time.Now())
			if _, err := tx.ExecContext(ctx, `INSERT INTO service (device_id, name, port, protocol, source, check_id,
				first_seen, last_seen) VALUES (?, ?, ?, ?, 'manual', ?, ?, ?)`, dev, m.Name, m.Port, m.Kind, checkID,
				now, now); err != nil {
				return fmt.Errorf("store: manual service %s: %w", m.Name, err)
			}
		case err != nil:
			return fmt.Errorf("store: manual service %s: %w", m.Name, err)
		default:
			if _, err := tx.ExecContext(ctx, `UPDATE service SET device_id = ?, port = ?, protocol = ? WHERE id = ?`,
				dev, m.Port, m.Kind, id); err != nil {
				return fmt.Errorf("store: manual service %s: %w", m.Name, err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE "check" SET kind = ?, target = ?, interval_s = ?, timeout_s = ?,
				expect = ?, insecure = ? WHERE id = ?`, m.Kind, m.Target, m.IntervalS, m.TimeoutS, m.Expect,
				b2i(m.Insecure), checkID); err != nil {
				return fmt.Errorf("store: manual check %s: %w", m.Name, err)
			}
		}
	}
	drop, err := manualToDrop(ctx, tx, keep)
	if err != nil {
		return err
	}
	for _, cid := range drop {
		// The check's results and rollups cascade; the service row goes with its check.
		if _, err := tx.ExecContext(ctx, `DELETE FROM service WHERE check_id = ? AND source = 'manual'`, cid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM "check" WHERE id = ?`, cid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// manualToDrop lists the checks of manual services no longer in keep.
func manualToDrop(ctx context.Context, tx *sql.Tx, keep map[string]bool) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name, check_id FROM service WHERE source = 'manual'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var drop []int64
	for rows.Next() {
		var name string
		var cid int64
		if err := rows.Scan(&name, &cid); err != nil {
			return nil, err
		}
		if !keep[name] {
			drop = append(drop, cid)
		}
	}
	return drop, rows.Err()
}

// CheckEdit is a user's change to a service's check (PUT /api/services/{id}).
// Nil fields are left as they are. Any change except Enabled marks the check
// manual, so discovery stops updating its target.
type CheckEdit struct {
	Enabled   *bool
	Kind      *string
	Target    *string
	Expect    *string
	IntervalS *int
	TimeoutS  *int
	Insecure  *bool
	// Reset hands the check back to discovery (manual = 0).
	Reset bool
}

// EditCheck applies e to service id's check.
func (s *Store) EditCheck(ctx context.Context, serviceID int64, e CheckEdit) error {
	var checkID int64
	if err := s.db.QueryRowContext(ctx, `SELECT check_id FROM service WHERE id = ?`, serviceID).Scan(&checkID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	set, args := []string{}, []any{}
	add := func(col string, v any) { set, args = append(set, col+" = ?"), append(args, v) }
	if e.Enabled != nil {
		add("enabled", b2i(*e.Enabled))
		if *e.Enabled {
			add("status", "unknown")
			add("fails", 0)
		} else {
			add("status", "paused")
		}
	}
	edited := false
	if e.Kind != nil {
		add("kind", *e.Kind)
		edited = true
	}
	if e.Target != nil {
		add("target", *e.Target)
		edited = true
	}
	if e.Expect != nil {
		add("expect", *e.Expect)
		edited = true
	}
	if e.IntervalS != nil {
		add("interval_s", *e.IntervalS)
		edited = true
	}
	if e.TimeoutS != nil {
		add("timeout_s", *e.TimeoutS)
		edited = true
	}
	if e.Insecure != nil {
		add("insecure", b2i(*e.Insecure))
		edited = true
	}
	switch {
	case e.Reset:
		add("manual", 0)
	case edited:
		add("manual", 1)
	}
	if len(set) == 0 {
		return nil
	}
	set = append(set, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
	args = append(args, checkID)
	_, err := s.db.ExecContext(ctx, `UPDATE "check" SET `+strings.Join(set, ", ")+` WHERE id = ?`, args...) //nolint:gosec // column names are constants
	return err
}

// Outcome is one check result plus the check's state after it.
type Outcome struct {
	CheckID   int64
	TS        time.Time
	OK        bool
	LatencyMS float64
	Detail    string
	Status    string
	Fails     int
	Since     time.Time
}

// SetCheckStatus sets checks' status without a result (paused / unknown).
func (s *Store) SetCheckStatus(ctx context.Context, ids []int64, status string, now time.Time) error {
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `UPDATE "check" SET status = ?, fails = 0, since = ? WHERE id = ? AND status <> ?`,
			status, ts(now), id, status); err != nil {
			return err
		}
	}
	return nil
}

// SaveCheckResults writes one round of check results in one transaction:
// check_result rows, each check's new state, the hourly rollups the results
// fall in (recomputed, so they're exact), and the round's events. It returns
// the events with their IDs.
func (s *Store) SaveCheckResults(ctx context.Context, outs []Outcome, events []model.Event) ([]model.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	type hourKey struct {
		check int64
		hour  time.Time
	}
	hours := map[hourKey]bool{}
	for _, o := range outs {
		// The service may have been removed while its check ran.
		if there, err := exists(ctx, tx, `SELECT count(*) FROM "check" WHERE id = ?`, o.CheckID); err != nil {
			return nil, fmt.Errorf("store: check %d: %w", o.CheckID, err)
		} else if !there {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO check_result (check_id, ts, ok, latency_ms, detail) VALUES (?, ?, ?, ?, ?)`,
			o.CheckID, ts(o.TS), b2i(o.OK), o.LatencyMS, o.Detail); err != nil {
			return nil, fmt.Errorf("store: check_result: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE "check" SET status = ?, fails = ?, since = ?, last_ts = ?, last_ok = ?,
			last_latency_ms = ?, last_detail = ? WHERE id = ?`, o.Status, o.Fails, optTS(o.Since), ts(o.TS), b2i(o.OK),
			o.LatencyMS, o.Detail, o.CheckID); err != nil {
			return nil, fmt.Errorf("store: check %d: %w", o.CheckID, err)
		}
		hours[hourKey{o.CheckID, o.TS.UTC().Truncate(time.Hour)}] = true
	}
	for k := range hours {
		if err := rollupHour(ctx, tx, k.check, k.hour); err != nil {
			return nil, err
		}
	}
	var live []model.Event // a removed service has nothing to report
	for _, e := range events {
		if e.ServiceID != "" {
			if there, err := exists(ctx, tx, `SELECT count(*) FROM service WHERE id = ?`, e.ServiceID); err != nil {
				return nil, fmt.Errorf("store: service %s: %w", e.ServiceID, err)
			} else if !there {
				continue
			}
		}
		live = append(live, e)
	}
	saved, err := insertEvents(ctx, tx, live)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit: %w", err)
	}
	return saved, nil
}

// exists runs a count query and says whether it found a row.
func exists(ctx context.Context, tx *sql.Tx, query string, args ...any) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, query, args...).Scan(&n)
	return n > 0, err
}

// rollupHour recomputes one check's rollup for the hour starting at h.
func rollupHour(ctx context.Context, tx *sql.Tx, checkID int64, h time.Time) error {
	okN, failN, lat, err := hourResults(ctx, tx, checkID, h)
	if err != nil {
		return fmt.Errorf("store: rollup: %w", err)
	}
	var p95 any
	if v := checks.P95(lat); !math.IsNaN(v) {
		p95 = v
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO check_rollup (check_id, hour, ok_count, fail_count, p95_ms) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (check_id, hour) DO UPDATE SET ok_count = excluded.ok_count, fail_count = excluded.fail_count,
		p95_ms = excluded.p95_ms`, checkID, ts(h), okN, failN, p95)
	return err
}

// insertEvents writes events (inventory or service ones) and returns them with IDs.
func insertEvents(ctx context.Context, tx *sql.Tx, events []model.Event) ([]model.Event, error) {
	out := make([]model.Event, 0, len(events))
	for _, e := range events {
		dev, link, svc := any(nil), any(nil), any(nil)
		if e.DeviceID != "" {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, e.DeviceID).Scan(&n); err == nil && n > 0 {
				dev = e.DeviceID
			}
		}
		if e.LinkID != "" {
			link = e.LinkID
		}
		if e.ServiceID != "" {
			if id, err := strconv.ParseInt(e.ServiceID, 10, 64); err == nil {
				svc = id
			}
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO event (ts, kind, device_id, link_id, service_id, subject, summary, before, after)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, ts(e.TS), string(e.Kind), dev, link, svc, e.Subject, e.Summary,
			jsOrNull(e.Before), jsOrNull(e.After)).Scan(&id); err != nil {
			return nil, fmt.Errorf("store: event: %w", err)
		}
		e.ID = id
		out = append(out, e)
	}
	return out, nil
}

// hourResults counts one check's results in the hour from h, with the ok latencies.
func hourResults(ctx context.Context, tx *sql.Tx, checkID int64, h time.Time) (okN, failN int, lat []float64, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT ok, COALESCE(latency_ms, 0) FROM check_result
		WHERE check_id = ? AND ts >= ? AND ts < ?`, checkID, ts(h), ts(h.Add(time.Hour)))
	if err != nil {
		return 0, 0, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ok int
		var l float64
		if err := rows.Scan(&ok, &l); err != nil {
			return 0, 0, nil, err
		}
		if ok == 1 {
			okN++
			lat = append(lat, l)
		} else {
			failN++
		}
	}
	return okN, failN, lat, rows.Err()
}

// Rollup is one check-hour.
type Rollup struct {
	CheckID int64
	Hour    time.Time
	OK      int
	Fail    int
	P95MS   *float64
}

// Rollups returns every rollup with hour >= since, by check then hour.
func (s *Store) Rollups(ctx context.Context, since time.Time) (map[int64][]Rollup, error) {
	out := map[int64][]Rollup{}
	err := s.each(ctx, "rollups", `SELECT check_id, hour, ok_count, fail_count, p95_ms FROM check_rollup
		WHERE hour >= ? ORDER BY check_id, hour`, func(rows *sql.Rows) error {
		var r Rollup
		var h string
		var p sql.NullFloat64
		if err := rows.Scan(&r.CheckID, &h, &r.OK, &r.Fail, &p); err != nil {
			return err
		}
		r.Hour = parseTS(h)
		if p.Valid {
			r.P95MS = &p.Float64
		}
		out[r.CheckID] = append(out[r.CheckID], r)
		return nil
	}, ts(since.UTC().Truncate(time.Hour)))
	return out, err
}

// CheckResult is one raw result.
type CheckResult struct {
	TS        time.Time
	OK        bool
	LatencyMS *float64
	Detail    string
}

// CheckResults returns a check's newest raw results.
func (s *Store) CheckResults(ctx context.Context, checkID int64, limit int) ([]CheckResult, error) {
	if limit <= 0 || limit > 1000 {
		limit = 50
	}
	var out []CheckResult
	err := s.each(ctx, "check results", `SELECT ts, ok, latency_ms, detail FROM check_result WHERE check_id = ?
		ORDER BY ts DESC, id DESC LIMIT ?`, func(rows *sql.Rows) error {
		var r CheckResult
		var t string
		var ok int
		var l sql.NullFloat64
		if err := rows.Scan(&t, &ok, &l, &r.Detail); err != nil {
			return err
		}
		r.TS, r.OK = parseTS(t), ok == 1
		if l.Valid {
			r.LatencyMS = &l.Float64
		}
		out = append(out, r)
		return nil
	}, checkID, limit)
	return out, err
}

// PruneChecks deletes raw results older than resultsBefore and rollups older
// than rollupsBefore (retention.check_results / check_rollups). Power
// rollups (M21) are kept as long as check rollups.
func (s *Store) PruneChecks(ctx context.Context, resultsBefore, rollupsBefore time.Time) (results, rollups int64, err error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM check_result WHERE ts < ?`, ts(resultsBefore))
	if err != nil {
		return 0, 0, fmt.Errorf("store: prune results: %w", err)
	}
	results, _ = r.RowsAffected()
	r, err = s.db.ExecContext(ctx, `DELETE FROM check_rollup WHERE hour < ?`, ts(rollupsBefore.UTC().Truncate(time.Hour)))
	if err != nil {
		return results, 0, fmt.Errorf("store: prune rollups: %w", err)
	}
	rollups, _ = r.RowsAffected()
	if n, err := s.PrunePowerRollups(ctx, rollupsBefore.UTC().Truncate(time.Hour)); err != nil {
		return results, rollups, err
	} else {
		rollups += n
	}
	if n, err := s.pruneStorageDays(ctx, rollupsBefore); err != nil {
		return results, rollups, err
	} else {
		rollups += n
	}
	return results, rollups, nil
}

// DropServices deletes services that were never there (decision 0135), with
// their checks and cards. A port added by hand is still looked for.
func (s *Store) DropServices(ctx context.Context, ids []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
		var checkID sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT check_id FROM service WHERE id = ? AND source IN (?, ?)`, id, ServiceScan, ServiceName).Scan(&checkID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("store: drop service: %w", err)
		}
		if err := dropService(ctx, tx, id, checkID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dropService deletes a service's row, its card on Home and its check.
func dropService(ctx context.Context, tx *sql.Tx, id int64, checkID sql.NullInt64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM service WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete service: %w", err)
	}
	key := "service:" + strconv.FormatInt(id, 10)
	for _, q := range []string{`DELETE FROM home_tile WHERE key = ?`, `DELETE FROM home_layout_tile WHERE tile_key = ?`,
		`DELETE FROM web_ident WHERE key = ?`} {
		if _, err := tx.ExecContext(ctx, q, key); err != nil {
			return fmt.Errorf("store: delete the service's card: %w", err)
		}
	}
	if checkID.Valid {
		if _, err := tx.ExecContext(ctx, `DELETE FROM "check" WHERE id = ?`, checkID.Int64); err != nil {
			return fmt.Errorf("store: delete check: %w", err)
		}
	}
	return nil
}

// ErrManualService: the service comes from the config (services.manual).
var ErrManualService = errors.New("store: service is defined in the config")

// DeleteService removes a discovered service with its check (results and
// rollups go with it), its card on Home (SQLite may hand its number out again)
// and the port, when it was added by hand. Discovery adds
// it again if the port answers on the device's next probe (RemoveService: it doesn't). Config services can't be removed here.
func (s *Store) DeleteService(ctx context.Context, id int64) error {
	return s.deleteService(ctx, id, time.Time{})
}

// RemoveService deletes a discovered service for good: its port is remembered,
// and discovery leaves it alone until RestoreService (decision 0135).
func (s *Store) RemoveService(ctx context.Context, id int64, now time.Time) error {
	return s.deleteService(ctx, id, now)
}

func (s *Store) deleteService(ctx context.Context, id int64, remember time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var source, device, name string
	var port int
	var checkID sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT source, check_id, COALESCE(device_id,''), port, name FROM service WHERE id = ?`, id).
		Scan(&source, &checkID, &device, &port, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if source == ServiceManual {
		return ErrManualService
	}
	if err := dropService(ctx, tx, id, checkID); err != nil {
		return err
	}
	host := ""
	if source == ServiceName {
		host = name
	} else if _, err := tx.ExecContext(ctx, `DELETE FROM service_port WHERE device_id = ? AND port = ?`, device, port); err != nil {
		return fmt.Errorf("store: delete service port: %w", err)
	}
	if !remember.IsZero() && device != "" && port > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO service_removed (device_id, port, host, name, removed_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (device_id, port, host) DO UPDATE SET name = excluded.name, removed_at = excluded.removed_at`,
			device, port, host, name, ts(remember)); err != nil {
			return fmt.Errorf("store: remember the removed service: %w", err)
		}
	}
	return tx.Commit()
}
