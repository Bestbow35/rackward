package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Power (M21, decision 0036): readings (power_info, written by SaveCycle),
// their hourly rollups (power_rollup, written by SaveCycle) and what feeds
// what (power_feed, written only by the API).

// savePower rewrites the readings and adds the fresh ones to their hour's
// rollup.
func savePower(ctx context.Context, tx *sql.Tx, next *diff.State) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM power_info`); err != nil {
		return fmt.Errorf("store: power: %w", err)
	}
	for _, p := range next.Power {
		if _, err := tx.ExecContext(ctx, `INSERT INTO power_info (key, source, read_at, data) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, p.Key(), p.Source, ts(p.ReadAt), js(p)); err != nil {
			return fmt.Errorf("store: power reading: %w", err)
		}
		if !p.Fresh || p.Watts == nil && p.LoadPct == nil {
			continue
		}
		var w, maxW, load any
		ws, ls := 0, 0
		if p.Watts != nil {
			w, maxW, ws = *p.Watts, *p.Watts, 1
		} else {
			w = 0.0
		}
		if p.LoadPct != nil {
			load, ls = *p.LoadPct, 1
		} else {
			load = 0.0
		}
		hour := ts(p.ReadAt.UTC().Truncate(time.Hour))
		if _, err := tx.ExecContext(ctx, `INSERT INTO power_rollup (subject, hour, samples, w_samples, sum_w, max_w, l_samples, sum_load)
			VALUES (?, ?, 1, ?, ?, ?, ?, ?)
			ON CONFLICT (subject, hour) DO UPDATE SET samples = samples + 1, w_samples = w_samples + excluded.w_samples,
				sum_w = sum_w + excluded.sum_w,
				max_w = CASE WHEN excluded.max_w IS NULL THEN max_w WHEN max_w IS NULL OR excluded.max_w > max_w THEN excluded.max_w ELSE max_w END,
				l_samples = l_samples + excluded.l_samples, sum_load = sum_load + excluded.sum_load`,
			p.Key(), hour, ws, w, maxW, ls, load); err != nil {
			return fmt.Errorf("store: power rollup: %w", err)
		}
	}
	return nil
}

func (s *Store) loadPower(ctx context.Context) ([]diff.PowerState, error) {
	var out []diff.PowerState
	err := s.each(ctx, "power", `SELECT data FROM power_info ORDER BY key`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var p diff.PowerState
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return out, err
}

// Power returns every reading as of its last read.
func (s *Store) Power(ctx context.Context) ([]diff.PowerState, error) { return s.loadPower(ctx) }

// PowerRollup is one reading's hour.
type PowerRollup struct {
	Subject  string    `json:"subject"`
	Hour     time.Time `json:"hour"`
	Samples  int       `json:"samples"`
	WSamples int       `json:"w_samples"`
	SumW     float64   `json:"sum_w"`
	MaxW     *float64  `json:"max_w,omitempty"`
	LSamples int       `json:"l_samples"`
	SumLoad  float64   `json:"sum_load"`
}

// PowerRollups returns every reading's hours from since on, oldest first.
func (s *Store) PowerRollups(ctx context.Context, since time.Time) ([]PowerRollup, error) {
	var out []PowerRollup
	err := s.each(ctx, "power rollups", `SELECT subject, hour, samples, w_samples, sum_w, max_w, l_samples, sum_load
		FROM power_rollup WHERE hour >= ? ORDER BY hour, subject`, func(rows *sql.Rows) error {
		var r PowerRollup
		var hour string
		var maxW sql.NullFloat64
		if err := rows.Scan(&r.Subject, &hour, &r.Samples, &r.WSamples, &r.SumW, &maxW, &r.LSamples, &r.SumLoad); err != nil {
			return err
		}
		r.Hour = parseTS(hour)
		if maxW.Valid {
			r.MaxW = &maxW.Float64
		}
		out = append(out, r)
		return nil
	}, ts(since.UTC().Truncate(time.Hour)))
	return out, err
}

// PrunePowerRollups drops hours older than before.
func (s *Store) PrunePowerRollups(ctx context.Context, before time.Time) (int64, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM power_rollup WHERE hour < ?`, ts(before))
	if err != nil {
		return 0, fmt.Errorf("store: prune power rollups: %w", err)
	}
	return r.RowsAffected()
}

// PowerFeed: a device or rack item plugged into a UPS, PDU or plug.
type PowerFeed struct {
	ID         int64  `json:"id"`
	Feed       string `json:"feed"`             // the feeding reading's key: "ups:<device>/<name>"
	Outlet     string `json:"outlet,omitempty"` // one of its outlets, if known
	DeviceID   string `json:"device_id,omitempty"`
	RackItemID int64  `json:"rack_item_id,omitempty"`
}

// PowerFeeds lists what feeds what.
func (s *Store) PowerFeeds(ctx context.Context) ([]PowerFeed, error) {
	out := []PowerFeed{}
	err := s.each(ctx, "power feeds", `SELECT id, feed, outlet, COALESCE(device_id, ''), COALESCE(rack_item_id, 0)
		FROM power_feed ORDER BY feed, id`, func(rows *sql.Rows) error {
		var f PowerFeed
		if err := rows.Scan(&f.ID, &f.Feed, &f.Outlet, &f.DeviceID, &f.RackItemID); err != nil {
			return err
		}
		out = append(out, f)
		return nil
	})
	return out, err
}

// validFeed: a feed is a UPS, PDU or plug reading's key.
func validFeed(f string) bool {
	kind, rest, ok := strings.Cut(f, ":")
	return ok && rest != "" && len(f) <= 300 && (kind == model.PowerUPS || kind == model.PowerPDU || kind == model.PowerPlug)
}

// SetPowerFeeds replaces what one feed powers, in one transaction. A rack
// item linked to a device is stored as that device; the feed can't power
// itself.
func (s *Store) SetPowerFeeds(ctx context.Context, feed string, targets []PowerFeed) error {
	if !validFeed(feed) {
		return fmt.Errorf("%w: %q is not a UPS, PDU or plug", ErrInvalid, feed)
	}
	if len(targets) > 500 {
		return fmt.Errorf("%w: at most 500 things on one feed", ErrInvalid)
	}
	_, rest, _ := strings.Cut(feed, ":")
	feedDev, _, _ := strings.Cut(rest, "/")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM power_feed WHERE feed = ?`, feed); err != nil {
		return fmt.Errorf("store: power feeds: %w", err)
	}
	now := ts(time.Now())
	seen := map[string]bool{}
	for _, t := range targets {
		if len(t.Outlet) > 80 {
			return fmt.Errorf("%w: outlet: at most 80 characters", ErrInvalid)
		}
		dev, item := t.DeviceID, t.RackItemID
		if item != 0 {
			var linked sql.NullString
			err := tx.QueryRowContext(ctx, `SELECT device_id FROM rack_item WHERE id = ?`, item).Scan(&linked)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: rack item %d", ErrNotFound, item)
			}
			if err != nil {
				return err
			}
			if linked.Valid && linked.String != "" {
				dev, item = linked.String, 0
			}
		}
		if dev != "" {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM device WHERE id = ?`, dev).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%w: device %s", ErrNotFound, dev)
			}
			if dev == feedDev {
				return fmt.Errorf("%w: a UPS, PDU or plug can't power itself", ErrInvalid)
			}
		}
		if dev == "" && item == 0 {
			return fmt.Errorf("%w: each entry needs a device or a rack item", ErrInvalid)
		}
		k := fmt.Sprintf("%s|%d", dev, item)
		if seen[k] {
			continue
		}
		seen[k] = true
		var devArg, itemArg any
		if dev != "" {
			devArg = dev
		} else {
			itemArg = item
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO power_feed (feed, outlet, device_id, rack_item_id, created_at)
			VALUES (?, ?, ?, ?, ?)`, feed, strings.TrimSpace(t.Outlet), devArg, itemArg, now); err != nil {
			return fmt.Errorf("store: power feed: %w", err)
		}
	}
	return tx.Commit()
}
