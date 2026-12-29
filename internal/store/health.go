package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// healthDetail is what the detail column holds: everything of a health item
// that has no column of its own.
type healthDetail struct {
	Reasons     []string        `json:"reasons,omitempty"`
	UsedPct     *float64        `json:"used_pct,omitempty"`
	LifeLeftPct *float64        `json:"life_left_pct,omitempty"`
	TempC       *float64        `json:"temp_c,omitempty"`
	LastScrub   *string         `json:"last_scrub,omitempty"`
	LastSuccess *string         `json:"last_success,omitempty"`
	NotBefore   *string         `json:"not_before,omitempty"` // cert (M11)
	NotAfter    *string         `json:"not_after,omitempty"`
	Full        *model.Forecast `json:"full,omitempty"` // decision 0133
	Detail      map[string]any  `json:"detail,omitempty"`
	Yields      bool            `json:"yields,omitempty"` // decision 0156
	Was         string          `json:"was,omitempty"`    // decision 0190
}

func loadHealth(ctx context.Context, s *Store, st *diff.State) error {
	return s.each(ctx, "health", `SELECT device_id, kind, name, status, COALESCE(detail, '{}'), source,
		COALESCE(since, updated_at), COALESCE(read_at, updated_at) FROM health ORDER BY device_id, kind, name`,
		func(rows *sql.Rows) error {
			var h diff.HealthItem
			var kind, status, detail, since, read string
			if err := rows.Scan(&h.DeviceID, &kind, &h.Name, &status, &detail, &h.Source, &since, &read); err != nil {
				return err
			}
			h.Kind, h.Status = model.HealthKind(kind), model.HealthStatus(status)
			var d healthDetail
			_ = json.Unmarshal([]byte(detail), &d)
			h.Reasons, h.UsedPct, h.LifeLeftPct, h.TempC, h.Detail, h.Full = d.Reasons, d.UsedPct, d.LifeLeftPct, d.TempC, d.Detail, d.Full
			h.Yields, h.Was = d.Yields, model.HealthStatus(d.Was)
			if d.LastScrub != nil {
				t := parseTS(*d.LastScrub)
				h.LastScrub = &t
			}
			if d.LastSuccess != nil {
				t := parseTS(*d.LastSuccess)
				h.LastSuccess = &t
			}
			if d.NotBefore != nil {
				t := parseTS(*d.NotBefore)
				h.NotBefore = &t
			}
			if d.NotAfter != nil {
				t := parseTS(*d.NotAfter)
				h.NotAfter = &t
			}
			h.Since, h.ReadAt = parseTS(since), parseTS(read)
			st.Health = append(st.Health, h)
			return nil
		})
}

func saveHealth(ctx context.Context, tx *sql.Tx, items []diff.HealthItem, known map[string]bool) error {
	keep := map[string]bool{}
	for i := range items {
		h := &items[i]
		if !known[h.DeviceID] {
			continue
		}
		d := healthDetail{Reasons: h.Reasons, UsedPct: h.UsedPct, LifeLeftPct: h.LifeLeftPct, TempC: h.TempC, Detail: h.Detail, Full: h.Full, Yields: h.Yields, Was: string(h.Was)}
		if h.LastScrub != nil {
			x := ts(*h.LastScrub)
			d.LastScrub = &x
		}
		if h.LastSuccess != nil {
			x := ts(*h.LastSuccess)
			d.LastSuccess = &x
		}
		if h.NotBefore != nil {
			x := ts(*h.NotBefore)
			d.NotBefore = &x
		}
		if h.NotAfter != nil {
			x := ts(*h.NotAfter)
			d.NotAfter = &x
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO health (device_id, kind, name, status, detail, source, since, read_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (device_id, kind, name) DO UPDATE SET
			status = excluded.status, detail = excluded.detail, source = excluded.source, since = excluded.since,
			read_at = excluded.read_at,
			updated_at = CASE WHEN health.status IS NOT excluded.status OR health.detail IS NOT excluded.detail
			    OR health.source IS NOT excluded.source THEN strftime('%Y-%m-%dT%H:%M:%fZ', 'now') ELSE health.updated_at END
			RETURNING id`,
			h.DeviceID, string(h.Kind), h.Name, string(h.Status), js(d), h.Source, ts(h.Since), ts(h.ReadAt)).Scan(&id); err != nil {
			return fmt.Errorf("store: health %s %s: %w", h.DeviceID, h.Key(), err)
		}
		keep[fmt.Sprint(id)] = true
	}
	return deleteMissing(ctx, tx, "health", keep)
}
