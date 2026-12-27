package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
)

// What machines use (decision 0156): their last reading (usage_info),
// rewritten whole by SaveCycle.

func saveUsage(ctx context.Context, tx *sql.Tx, next *diff.State) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM usage_info`); err != nil {
		return fmt.Errorf("store: usage: %w", err)
	}
	for _, u := range next.Usage {
		if _, err := tx.ExecContext(ctx, `INSERT INTO usage_info (key, source, read_at, data) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, u.Key(), u.Source, ts(u.ReadAt), js(u)); err != nil {
			return fmt.Errorf("store: usage of a machine: %w", err)
		}
	}
	return nil
}

func (s *Store) loadUsage(ctx context.Context) ([]diff.UsageState, error) {
	var out []diff.UsageState
	err := s.each(ctx, "usage", `SELECT data FROM usage_info ORDER BY key`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var u diff.UsageState
		if err := json.Unmarshal([]byte(data), &u); err != nil {
			return err
		}
		out = append(out, u)
		return nil
	})
	return out, err
}
