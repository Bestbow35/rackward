package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Private networks (decision 0178), as of the last read, rewritten whole by SaveCycle.

func savePrivateNets(ctx context.Context, tx *sql.Tx, next *diff.State) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM private_net`); err != nil {
		return fmt.Errorf("store: private networks: %w", err)
	}
	for _, p := range next.PrivateNets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO private_net (source, data) VALUES (?, ?) ON CONFLICT DO NOTHING`, p.Source, js(p)); err != nil {
			return fmt.Errorf("store: private network: %w", err)
		}
	}
	return nil
}

func (s *Store) loadPrivateNets(ctx context.Context) ([]model.PrivateNet, error) {
	var out []model.PrivateNet
	err := s.each(ctx, "private networks", `SELECT data FROM private_net ORDER BY source`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var p model.PrivateNet
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return out, err
}
