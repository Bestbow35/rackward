package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Bestbow35/rackward/internal/model"
)

// StorageAreas lists the NAS datasets, shares and volumes read last
// (decision 0046). Written by SaveCycle.
func (s *Store) StorageAreas(ctx context.Context) ([]model.StorageArea, error) {
	var out []model.StorageArea
	err := s.each(ctx, "storage areas", `SELECT data FROM storage_area ORDER BY key`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var a model.StorageArea
		if err := json.Unmarshal([]byte(data), &a); err != nil {
			return err
		}
		out = append(out, a)
		return nil
	})
	return out, err
}
