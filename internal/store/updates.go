package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
)

// Versions returns what every device, container and app runs now (M19). A
// device that is gone keeps its place and notes, but it runs nothing: the
// first entry of one that was found twice was listed under Updates for good.
func (s *Store) Versions(ctx context.Context) ([]diff.VersionState, error) {
	return s.versions(ctx, `WHERE device_id IN (SELECT id FROM device WHERE present = 1)`)
}

// versions reads the stored versions. The state has those of gone devices too:
// one that comes back is compared with what it ran.
func (s *Store) versions(ctx context.Context, where string) ([]diff.VersionState, error) {
	var out []diff.VersionState
	err := s.each(ctx, "versions", `SELECT key, device_id, kind, name, version, digest, since FROM version_state `+where+` ORDER BY key`,
		func(rows *sql.Rows) error {
			var v diff.VersionState
			var since string
			if err := rows.Scan(&v.Key, &v.DeviceID, &v.Kind, &v.Name, &v.Version, &v.Digest, &since); err != nil {
				return err
			}
			v.Since = parseTS(since)
			out = append(out, v)
			return nil
		})
	return out, err
}

// Cached is one online lookup as fetched (M19): its JSON, the error if it
// failed, and when.
type Cached struct {
	Key       string
	Data      string
	Error     string
	FetchedAt time.Time
}

// ReleaseCache returns every cached online lookup.
func (s *Store) ReleaseCache(ctx context.Context) (map[string]Cached, error) {
	out := map[string]Cached{}
	err := s.each(ctx, "release cache", `SELECT key, data, error, fetched_at FROM release_cache`, func(rows *sql.Rows) error {
		var c Cached
		var at string
		if err := rows.Scan(&c.Key, &c.Data, &c.Error, &at); err != nil {
			return err
		}
		c.FetchedAt = parseTS(at)
		out[c.Key] = c
		return nil
	})
	return out, err
}

// PutReleaseCache stores lookups (replacing the same keys) and drops cached
// keys older than before that weren't refreshed.
func (s *Store) PutReleaseCache(ctx context.Context, cs []Cached, before time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: release cache: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range cs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO release_cache (key, data, error, fetched_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET data = excluded.data, error = excluded.error, fetched_at = excluded.fetched_at`,
			c.Key, c.Data, c.Error, ts(c.FetchedAt)); err != nil {
			return fmt.Errorf("store: release cache: %w", err)
		}
	}
	if !before.IsZero() {
		if _, err := tx.ExecContext(ctx, `DELETE FROM release_cache WHERE fetched_at < ?`, ts(before)); err != nil {
			return fmt.Errorf("store: release cache: %w", err)
		}
	}
	return tx.Commit()
}

// Setting returns a setting changed in the app; ok is false when it never was.
func (s *Store) Setting(ctx context.Context, key string) (value string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT value FROM setting WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: setting %s: %w", key, err)
	}
	return value, true, nil
}

// SetSetting stores a setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO setting (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return fmt.Errorf("store: setting %s: %w", key, err)
	}
	return nil
}
