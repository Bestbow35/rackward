package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// NeedsLogin is the AppVersion.Error of an app that tells its version only
// after a login, and has no widget on Home to borrow one from.
const NeedsLogin = "login"

// AppVersion is what a web app said it runs (decision 0147), written by the
// app version loop only.
type AppVersion struct {
	ServiceID int64
	App       string // slug (home.Apps)
	Version   string // "" = it never said
	Since     time.Time
	ReadAt    time.Time
	Error     string // why the last read said nothing; Version is then from before

	// From the service's row.
	DeviceID string
	Port     int
}

// AppVersions lists what every web app runs, by device, app and port.
func (s *Store) AppVersions(ctx context.Context) ([]AppVersion, error) {
	var out []AppVersion
	err := s.each(ctx, "app versions", `SELECT v.service_id, v.app, v.version, v.since, v.read_at, v.error, COALESCE(s.device_id, ''), s.port
		FROM app_version v JOIN service s ON s.id = v.service_id ORDER BY s.device_id, v.app, s.port, s.id`, func(rows *sql.Rows) error {
		var v AppVersion
		var since, read string
		if err := rows.Scan(&v.ServiceID, &v.App, &v.Version, &since, &read, &v.Error, &v.DeviceID, &v.Port); err != nil {
			return err
		}
		if since != "" {
			v.Since = parseTS(since)
		}
		v.ReadAt = parseTS(read)
		out = append(out, v)
		return nil
	})
	return out, err
}

// SaveAppVersions stores what was read and the events about it, and forgets
// the services in drop. A service that was removed meanwhile is left out.
func (s *Store) SaveAppVersions(ctx context.Context, rows []AppVersion, drop []int64, evs []model.Event) ([]model.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: app versions: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_version WHERE service_id = ?`, id); err != nil {
			return nil, fmt.Errorf("store: app versions: %w", err)
		}
	}
	for _, v := range rows {
		since := ""
		if !v.Since.IsZero() {
			since = ts(v.Since)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO app_version (service_id, app, version, since, read_at, error)
			SELECT id, ?, ?, ?, ?, ? FROM service WHERE id = ?`, v.App, v.Version, since, ts(v.ReadAt), v.Error, v.ServiceID); err != nil {
			return nil, fmt.Errorf("store: app versions: %w", err)
		}
	}
	saved, err := insertEvents(ctx, tx, evs)
	if err != nil {
		return nil, err
	}
	return saved, tx.Commit()
}
