package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/updates"
)

// What the user said to leave alone (decision 0135).

// RemovedService is a service removed by hand: discovery leaves its port alone, or with Host that name (decision 0143).
type RemovedService struct {
	DeviceID string
	Port     int
	Host     string
	Name     string
	Removed  time.Time
}

// RemovedServices returns them, by device and port.
func (s *Store) RemovedServices(ctx context.Context) ([]RemovedService, error) {
	var out []RemovedService
	err := s.each(ctx, "removed services", `SELECT device_id, port, host, name, removed_at FROM service_removed ORDER BY device_id, port, host`,
		func(rows *sql.Rows) error {
			var r RemovedService
			var at string
			if err := rows.Scan(&r.DeviceID, &r.Port, &r.Host, &r.Name, &at); err != nil {
				return err
			}
			r.Removed = parseTS(at)
			out = append(out, r)
			return nil
		})
	return out, err
}

// RestoreService lets discovery find a removed service again. host: it was a name.
func (s *Store) RestoreService(ctx context.Context, device string, port int, host string) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM service_removed WHERE device_id = ? AND port = ? AND host = ?`, device, port, host)
	if err != nil {
		return fmt.Errorf("store: restore service: %w", err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const (
	ignoredBackup = "backup"
	ignoredUpdate = "update"
)

// ignoredBackups are the keys (backup.Item.Key) that need no backup.
func (s *Store) ignoredBackups(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.each(ctx, "ignored backups", `SELECT key FROM ignored WHERE kind = '`+ignoredBackup+`'`, func(rows *sql.Rows) error {
		var k string
		if err := rows.Scan(&k); err != nil {
			return err
		}
		out[k] = true
		return nil
	})
	return out, err
}

// IgnoreBackup says that key (backup.Item.Key) needs no backup, or that it does.
func (s *Store) IgnoreBackup(ctx context.Context, key string, on bool) error {
	if !on {
		return s.unignore(ctx, ignoredBackup, key)
	}
	return s.ignore(ctx, ignoredBackup, key, "{}")
}

// IgnoredUpdates are the updates not wanted, by updates.Item.Key.
func (s *Store) IgnoredUpdates(ctx context.Context) (map[string]updates.Ignore, error) {
	out := map[string]updates.Ignore{}
	err := s.each(ctx, "ignored updates", `SELECT key, known FROM ignored WHERE kind = '`+ignoredUpdate+`'`, func(rows *sql.Rows) error {
		var k, known string
		if err := rows.Scan(&k, &known); err != nil {
			return err
		}
		var ig updates.Ignore
		if err := json.Unmarshal([]byte(known), &ig); err != nil {
			return err
		}
		out[k] = ig
		return nil
	})
	return out, err
}

// IgnoreUpdate stores what of key isn't wanted; nil = all of it is again.
func (s *Store) IgnoreUpdate(ctx context.Context, key string, ig *updates.Ignore) error {
	if ig == nil {
		return s.unignore(ctx, ignoredUpdate, key)
	}
	b, err := json.Marshal(ig)
	if err != nil {
		return fmt.Errorf("store: ignore update: %w", err)
	}
	return s.ignore(ctx, ignoredUpdate, key, string(b))
}

func (s *Store) ignore(ctx context.Context, kind, key, known string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO ignored (kind, key, known, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (kind, key) DO UPDATE SET known = excluded.known, created_at = excluded.created_at`,
		kind, key, known, ts(time.Now())); err != nil {
		return fmt.Errorf("store: ignore %s: %w", kind, err)
	}
	return nil
}

func (s *Store) unignore(ctx context.Context, kind, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM ignored WHERE kind = ? AND key = ?`, kind, key); err != nil {
		return fmt.Errorf("store: stop ignoring %s: %w", kind, err)
	}
	return nil
}
