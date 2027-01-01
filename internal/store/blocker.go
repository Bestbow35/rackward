package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// What CrowdSec blocks (decision 0211), as of the last read, rewritten whole by SaveCycle.

func saveBlockers(ctx context.Context, tx *sql.Tx, next *diff.State) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM blocker`); err != nil {
		return fmt.Errorf("store: blocked addresses: %w", err)
	}
	for _, p := range next.Blockers {
		if _, err := tx.ExecContext(ctx, `INSERT INTO blocker (source, data) VALUES (?, ?) ON CONFLICT DO NOTHING`, p.Source, js(p)); err != nil {
			return fmt.Errorf("store: blocked addresses: %w", err)
		}
	}
	return nil
}

func (s *Store) loadBlockers(ctx context.Context) ([]model.Blocker, error) {
	var out []model.Blocker
	err := s.each(ctx, "blocked addresses", `SELECT data FROM blocker ORDER BY source`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var p model.Blocker
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return out, err
}
