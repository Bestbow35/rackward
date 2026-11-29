package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// Source is a collector added in the UI (decision 0015). Fields are its
// non-secret settings; Secrets maps a field to its sealed value. The store
// never sees a plain secret.
type Source struct {
	Name    string
	Kind    string
	Fields  map[string]any
	Secrets map[string]string
	Enabled bool
}

// Sources lists the UI-added sources.
func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	var out []Source
	err := s.each(ctx, "sources", `SELECT name, kind, fields, secrets, enabled FROM source ORDER BY kind, name`,
		func(rows *sql.Rows) error {
			var x Source
			var fields, secrets string
			var enabled int
			if err := rows.Scan(&x.Name, &x.Kind, &fields, &secrets, &enabled); err != nil {
				return err
			}
			_ = json.Unmarshal([]byte(fields), &x.Fields)
			_ = json.Unmarshal([]byte(secrets), &x.Secrets)
			x.Enabled = enabled == 1
			out = append(out, x)
			return nil
		})
	return out, err
}

// AddSource stores a new UI-added source.
func (s *Store) AddSource(ctx context.Context, x Source) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO source (name, kind, fields, secrets, enabled) VALUES (?, ?, ?, ?, ?)`,
		x.Name, x.Kind, js(nonNilMap(x.Fields)), js(nonNilStrMap(x.Secrets)), b2i(x.Enabled))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrExists
	}
	return err
}

// UpdateSource replaces a UI-added source's settings, secrets and state.
func (s *Store) UpdateSource(ctx context.Context, x Source) error {
	res, err := s.db.ExecContext(ctx, `UPDATE source SET fields = ?, secrets = ?, enabled = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`,
		js(nonNilMap(x.Fields)), js(nonNilStrMap(x.Secrets)), b2i(x.Enabled), x.Name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSource removes a UI-added source.
func (s *Store) DeleteSource(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM source WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AlertTarget is a notification target added in the UI; URL is sealed.
type AlertTarget struct {
	Name    string
	URL     string // sealed
	Service string
}

// AlertTargets lists the UI-added targets.
func (s *Store) AlertTargets(ctx context.Context) ([]AlertTarget, error) {
	var out []AlertTarget
	err := s.each(ctx, "alert targets", `SELECT name, url, service FROM alert_target ORDER BY name`, func(rows *sql.Rows) error {
		var t AlertTarget
		if err := rows.Scan(&t.Name, &t.URL, &t.Service); err != nil {
			return err
		}
		out = append(out, t)
		return nil
	})
	return out, err
}

// SaveAlertTarget adds or replaces a UI-added target.
func (s *Store) SaveAlertTarget(ctx context.Context, t AlertTarget) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO alert_target (name, url, service) VALUES (?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET url = excluded.url, service = excluded.service,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, t.Name, t.URL, t.Service)
	return err
}

// DeleteAlertTarget removes a UI-added target.
func (s *Store) DeleteAlertTarget(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM alert_target WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func nonNilStrMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
