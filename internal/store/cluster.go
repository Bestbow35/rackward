package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
)

// Kubernetes clusters (decision 0139): their apps and what uses what, as of the last read, rewritten whole by SaveCycle.

func saveClusters(ctx context.Context, tx *sql.Tx, next *diff.State) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM cluster_info`); err != nil {
		return fmt.Errorf("store: clusters: %w", err)
	}
	for _, c := range next.Clusters {
		if _, err := tx.ExecContext(ctx, `INSERT INTO cluster_info (source, read_at, data) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING`, c.Source, ts(c.ReadAt), js(c)); err != nil {
			return fmt.Errorf("store: cluster: %w", err)
		}
	}
	return nil
}

func (s *Store) loadClusters(ctx context.Context) ([]diff.ClusterState, error) {
	var out []diff.ClusterState
	err := s.each(ctx, "clusters", `SELECT data FROM cluster_info ORDER BY source`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var c diff.ClusterState
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}
