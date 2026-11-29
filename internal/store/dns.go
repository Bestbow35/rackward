package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/model"
)

// DNSServers returns what every DNS / DHCP server reported (M15), ordered by
// source. deviceID filters to one server's device ("" = all).
func (s *Store) DNSServers(ctx context.Context, deviceID string) ([]model.DNSServer, error) {
	q := `SELECT source, kind, COALESCE(device_id,''), data FROM dns_server`
	var args []any
	if deviceID != "" {
		q += ` WHERE device_id = ?`
		args = append(args, deviceID)
	}
	var out []model.DNSServer
	err := s.each(ctx, "dns servers", q+` ORDER BY source`, func(rows *sql.Rows) error {
		x, err := scanDNS(rows)
		if err != nil {
			return err
		}
		out = append(out, x)
		return nil
	}, args...)
	return out, err
}

func scanDNS(rows *sql.Rows) (model.DNSServer, error) {
	var x model.DNSServer
	var source, kind, dev, data string
	if err := rows.Scan(&source, &kind, &dev, &data); err != nil {
		return x, err
	}
	if err := json.Unmarshal([]byte(data), &x); err != nil {
		return x, fmt.Errorf("dns server %s: %w", source, err)
	}
	x.Source, x.Kind, x.DeviceID = source, kind, dev
	return x, nil
}
