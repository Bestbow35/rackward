package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
)

// Wi-Fi (M23, decision 0038): access points' radios and clients as of their
// last read (wifi_info), rewritten whole by SaveCycle.

func saveWiFi(ctx context.Context, tx *sql.Tx, next *diff.State) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM wifi_info`); err != nil {
		return fmt.Errorf("store: wifi: %w", err)
	}
	for _, w := range next.WiFi {
		if _, err := tx.ExecContext(ctx, `INSERT INTO wifi_info (key, source, read_at, data) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, w.Key(), w.Source, ts(w.ReadAt), js(w)); err != nil {
			return fmt.Errorf("store: wifi ap: %w", err)
		}
	}
	return nil
}

func (s *Store) loadWiFi(ctx context.Context) ([]diff.WiFiState, error) {
	var out []diff.WiFiState
	err := s.each(ctx, "wifi", `SELECT data FROM wifi_info ORDER BY key`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var w diff.WiFiState
		if err := json.Unmarshal([]byte(data), &w); err != nil {
			return err
		}
		out = append(out, w)
		return nil
	})
	return out, err
}
