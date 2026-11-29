package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Media stack state (M6b, decision 0012). Written only by the media loop
// (SaveMedia), one transaction per round.

// MediaIssue is a health message of a media app.
type MediaIssue struct {
	Level   string `json:"level"`
	Source  string `json:"source,omitempty"`
	Message string `json:"message"`
}

// MediaStat is one figure shown on a stage.
type MediaStat struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Bad   bool   `json:"bad,omitempty"`
}

// MediaApp is one app (a pipeline stage) with its last reading.
type MediaApp struct {
	Name      string
	Kind      string
	URL       string
	Version   string
	Status    string // up | down
	Health    string // ok | degraded | down
	Error     string
	Fails     int // consecutive rounds it didn't answer
	Since     time.Time
	CheckedAt time.Time
	DeviceID  string // the device its address belongs to
	ServiceID int64  // the checked service on that device and port
	// Aliases: other addresses apps reach it at (a router's port forward…),
	// learnt from their settings; AliasServices: checked services at those.
	Aliases       []string
	AliasServices []int64
	Issues        []MediaIssue
	Stats         []MediaStat
}

// MediaEdge is a link between two stages, from the apps' own configuration
// (or from files seen by both).
type MediaEdge struct {
	From     string
	To       string
	Role     string
	Detail   string
	LastSeen time.Time
}

// MediaStep is one stage a request went through.
type MediaStep struct {
	Stage string    `json:"stage"`
	App   string    `json:"app,omitempty"`
	At    time.Time `json:"at"`
}

// MediaRequest is a request followed through the pipeline.
type MediaRequest struct {
	App         string // the Seerr app
	ID          int
	Type        string // movie | tv
	Title       string
	Year        int
	Stage       string
	StageApp    string
	Since       time.Time // in this stage since
	Stuck       bool
	Blocked     string // the down app holding it up
	Reason      string
	Progress    float64 // 0..1 while downloading, -1 otherwise
	Detail      string
	RequestedAt time.Time
	AvailableAt time.Time
	Steps       []MediaStep
	UpdatedAt   time.Time
}

// Key is the request's stable key.
func (r MediaRequest) Key() string { return fmt.Sprintf("%s/%d", r.App, r.ID) }

// MediaState is the whole media pipeline.
type MediaState struct {
	At       time.Time
	Apps     []MediaApp
	Edges    []MediaEdge
	Requests []MediaRequest
}

// LoadMedia reads the stored pipeline.
func (s *Store) LoadMedia(ctx context.Context) (*MediaState, error) {
	st := &MediaState{}
	err := s.each(ctx, "media apps", `SELECT name, kind, url, version, status, health, error, fails, since, checked_at,
		COALESCE(device_id,''), COALESCE(service_id,0), aliases, alias_services, issues, stats FROM media_app ORDER BY name`,
		func(rows *sql.Rows) error {
			var a MediaApp
			var since, checked, aliases, aliasSvcs, issues, stats string
			if err := rows.Scan(&a.Name, &a.Kind, &a.URL, &a.Version, &a.Status, &a.Health, &a.Error, &a.Fails, &since, &checked,
				&a.DeviceID, &a.ServiceID, &aliases, &aliasSvcs, &issues, &stats); err != nil {
				return err
			}
			_ = json.Unmarshal([]byte(aliases), &a.Aliases)
			_ = json.Unmarshal([]byte(aliasSvcs), &a.AliasServices)
			a.Since, a.CheckedAt = parseOptTS(since), parseOptTS(checked)
			_ = json.Unmarshal([]byte(issues), &a.Issues)
			_ = json.Unmarshal([]byte(stats), &a.Stats)
			if a.CheckedAt.After(st.At) {
				st.At = a.CheckedAt
			}
			st.Apps = append(st.Apps, a)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "media edges", `SELECT from_app, to_app, role, detail, last_seen FROM media_edge ORDER BY from_app, to_app, role`,
		func(rows *sql.Rows) error {
			var e MediaEdge
			var seen string
			if err := rows.Scan(&e.From, &e.To, &e.Role, &e.Detail, &seen); err != nil {
				return err
			}
			e.LastSeen = parseOptTS(seen)
			st.Edges = append(st.Edges, e)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "media requests", `SELECT app, id, type, title, year, stage, stage_app, since, stuck, blocked, reason,
		progress, detail, requested_at, available_at, steps, updated_at FROM media_request ORDER BY requested_at DESC, id DESC`,
		func(rows *sql.Rows) error {
			var r MediaRequest
			var since, req, avail, steps, upd string
			var stuck int
			if err := rows.Scan(&r.App, &r.ID, &r.Type, &r.Title, &r.Year, &r.Stage, &r.StageApp, &since, &stuck, &r.Blocked,
				&r.Reason, &r.Progress, &r.Detail, &req, &avail, &steps, &upd); err != nil {
				return err
			}
			r.Since, r.RequestedAt, r.AvailableAt, r.UpdatedAt = parseOptTS(since), parseOptTS(req), parseOptTS(avail), parseOptTS(upd)
			r.Stuck = stuck == 1
			_ = json.Unmarshal([]byte(steps), &r.Steps)
			st.Requests = append(st.Requests, r)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return st, nil
}

// SaveMedia writes a round in one transaction: the pipeline (replacing what
// was stored) and its events. Requests no longer in the state are removed.
func (s *Store) SaveMedia(ctx context.Context, st *MediaState, events []model.Event) ([]model.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{`DELETE FROM media_app`, `DELETE FROM media_edge`, `DELETE FROM media_request`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return nil, fmt.Errorf("store: media: %w", err)
		}
	}
	for _, a := range st.Apps {
		dev, svc := any(nil), any(nil)
		if a.DeviceID != "" {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, a.DeviceID).Scan(&n); err == nil && n > 0 {
				dev = a.DeviceID
			}
		}
		if a.ServiceID != 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM service WHERE id = ?`, a.ServiceID).Scan(&n); err == nil && n > 0 {
				svc = a.ServiceID
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_app (name, kind, url, version, status, health, error, fails, since,
			checked_at, device_id, service_id, aliases, alias_services, issues, stats)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			a.Name, a.Kind, a.URL, a.Version, a.Status, a.Health, a.Error, a.Fails, optTS(a.Since), optTS(a.CheckedAt),
			dev, svc, js(nonNilSlice(a.Aliases)), js(nonNilSlice(a.AliasServices)), js(nonNilSlice(a.Issues)),
			js(nonNilSlice(a.Stats))); err != nil {
			return nil, fmt.Errorf("store: media app %s: %w", a.Name, err)
		}
	}
	for _, e := range st.Edges {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_edge (from_app, to_app, role, detail, last_seen)
			VALUES (?, ?, ?, ?, ?)`, e.From, e.To, e.Role, e.Detail, optTS(e.LastSeen)); err != nil {
			return nil, fmt.Errorf("store: media edge: %w", err)
		}
	}
	for _, r := range st.Requests {
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_request (app, id, type, title, year, stage, stage_app, since, stuck,
			blocked, reason, progress, detail, requested_at, available_at, steps, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.App, r.ID, r.Type, r.Title, r.Year, r.Stage, r.StageApp, optTS(r.Since), b2i(r.Stuck), r.Blocked, r.Reason,
			r.Progress, r.Detail, optTS(r.RequestedAt), optTS(r.AvailableAt), js(nonNilSlice(r.Steps)), optTS(r.UpdatedAt)); err != nil {
			return nil, fmt.Errorf("store: media request %s: %w", r.Key(), err)
		}
	}
	saved, err := insertEvents(ctx, tx, events)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit: %w", err)
	}
	return saved, nil
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// MediaSource is a media app added in the UI. SealedKey is the encrypted
// API key (internal/secret); the store never sees the plain key.
type MediaSource struct {
	Name      string
	Kind      string
	URL       string
	SealedKey string
	Insecure  bool
	Enabled   bool
	UpdatedAt time.Time
}

// MediaSources lists the UI-added media apps.
func (s *Store) MediaSources(ctx context.Context) ([]MediaSource, error) {
	var out []MediaSource
	err := s.each(ctx, "media sources", `SELECT name, kind, url, api_key, insecure, enabled, updated_at FROM media_source
		ORDER BY name`, func(rows *sql.Rows) error {
		var m MediaSource
		var insecure, enabled int
		var upd string
		if err := rows.Scan(&m.Name, &m.Kind, &m.URL, &m.SealedKey, &insecure, &enabled, &upd); err != nil {
			return err
		}
		m.Insecure, m.Enabled, m.UpdatedAt = insecure == 1, enabled == 1, parseOptTS(upd)
		out = append(out, m)
		return nil
	})
	return out, err
}

// ErrExists: a media app with that name already exists.
var ErrExists = errors.New("store: already exists")

// AddMediaSource stores a new UI-added app.
func (s *Store) AddMediaSource(ctx context.Context, m MediaSource) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO media_source (name, kind, url, api_key, insecure, enabled)
		VALUES (?, ?, ?, ?, ?, ?)`, m.Name, m.Kind, m.URL, m.SealedKey, b2i(m.Insecure), b2i(m.Enabled))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrExists
	}
	return err
}

// UpdateMediaSource replaces a UI-added app's settings (and key, if SealedKey
// is set; "" keeps the stored one).
func (s *Store) UpdateMediaSource(ctx context.Context, m MediaSource, keepKey bool) error {
	q := `UPDATE media_source SET url = ?, insecure = ?, enabled = ?, api_key = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`
	args := []any{m.URL, b2i(m.Insecure), b2i(m.Enabled), m.SealedKey, m.Name}
	if keepKey {
		q = `UPDATE media_source SET url = ?, insecure = ?, enabled = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`
		args = []any{m.URL, b2i(m.Insecure), b2i(m.Enabled), m.Name}
	}
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMediaSource removes a UI-added app.
func (s *Store) DeleteMediaSource(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM media_source WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
