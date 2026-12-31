package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/faceplate"
)

// ErrNoDevice is returned when a write names a device that doesn't exist.
var ErrNoDevice = errors.New("no such device")

// FaceplateOverride returns a device's saved faceplate choice, or nil.
func (s *Store) FaceplateOverride(ctx context.Context, deviceID string) (*faceplate.Override, error) {
	var (
		o       faceplate.Override
		layout  sql.NullString
		updated string
		parts   string
	)
	err := s.db.QueryRowContext(ctx, `SELECT device_id, model, layout, parts, updated_at FROM faceplate_override
		WHERE device_id = ?`, deviceID).Scan(&o.DeviceID, &o.Model, &layout, &parts, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: faceplate override: %w", err)
	}
	if layout.Valid {
		var l faceplate.Layout
		if err := json.Unmarshal([]byte(layout.String), &l); err != nil {
			return nil, fmt.Errorf("store: faceplate override %s: %w", deviceID, err)
		}
		if err := l.Validate(); err != nil {
			return nil, fmt.Errorf("store: faceplate override %s: %w", deviceID, err)
		}
		o.Layout = &l
	}
	o.Parts = readParts(parts)
	o.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return &o, nil
}

// FaceplateLayoutDevices lists the devices with a saved layout of their own:
// the ones whose ports get their positions' names (decision 0083).
func (s *Store) FaceplateLayoutDevices(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT device_id FROM faceplate_override WHERE layout IS NOT NULL ORDER BY device_id`)
	if err != nil {
		return nil, fmt.Errorf("store: faceplate layouts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SaveFaceplateOverride stores a device's faceplate choice. An override with
// no model and no layout deletes the row. Returns ErrNoDevice for an unknown device.
func (s *Store) SaveFaceplateOverride(ctx context.Context, o faceplate.Override) error {
	return saveFaceplateOverride(ctx, s.db, o)
}

func saveFaceplateOverride(ctx context.Context, db execer, o faceplate.Override) error {
	if o.Model == "" && o.Layout == nil {
		_, err := db.ExecContext(ctx, `DELETE FROM faceplate_override WHERE device_id = ?`, o.DeviceID)
		if err != nil {
			return fmt.Errorf("store: delete faceplate override: %w", err)
		}
		return nil
	}
	var layout any
	if o.Layout != nil {
		b, err := json.Marshal(o.Layout)
		if err != nil {
			return err
		}
		layout = string(b)
	}
	if len(o.Parts) > 0 {
		if err := cleanGear(o.Model, o.Parts); err != nil {
			return err
		}
	}
	res, err := db.ExecContext(ctx, `INSERT INTO faceplate_override (device_id, model, layout, parts)
		SELECT id, ?, ?, ? FROM device WHERE id = ?
		ON CONFLICT (device_id) DO UPDATE SET model = excluded.model, layout = excluded.layout, parts = excluded.parts,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, o.Model, layout, partsText(o.Parts), o.DeviceID)
	if err != nil {
		return fmt.Errorf("store: save faceplate override: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoDevice
	}
	return nil
}

// CacheGet returns a devicetype_cache entry (faceplates.online).
func (s *Store) CacheGet(ctx context.Context, key string) (data []byte, fetched time.Time, ok bool, err error) {
	var d, f string
	err = s.db.QueryRowContext(ctx, `SELECT data, fetched_at FROM devicetype_cache WHERE key = ?`, key).Scan(&d, &f)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("store: cache %s: %w", key, err)
	}
	fetched, _ = time.Parse(time.RFC3339Nano, f)
	return []byte(d), fetched, true, nil
}

// CachePut stores a devicetype_cache entry; data must be JSON.
func (s *Store) CachePut(ctx context.Context, key string, data []byte, fetched time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO devicetype_cache (key, data, fetched_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET data = excluded.data, fetched_at = excluded.fetched_at`,
		key, string(data), fetched.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: cache %s: %w", key, err)
	}
	return nil
}
