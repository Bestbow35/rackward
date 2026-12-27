package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// ServicePort is a port a user added to a device (decision 0125).
type ServicePort struct {
	DeviceID string
	Port     int
	Added    time.Time
}

// ServicePorts returns every port added by hand, by device and port.
func (s *Store) ServicePorts(ctx context.Context) ([]ServicePort, error) {
	var out []ServicePort
	err := s.each(ctx, "service ports", `SELECT device_id, port, created_at FROM service_port ORDER BY device_id, port`,
		func(rows *sql.Rows) error {
			var p ServicePort
			var at string
			if err := rows.Scan(&p.DeviceID, &p.Port, &at); err != nil {
				return err
			}
			p.Added = parseTS(at)
			out = append(out, p)
			return nil
		})
	return out, err
}

// AddServicePort remembers a port to look at. One that is there already
// counts as added now, so it's looked at again.
func (s *Store) AddServicePort(ctx context.Context, device string, port int, now time.Time) error {
	// Asking for a port takes back having removed the service there.
	if err := s.RestoreService(ctx, device, port, ""); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO service_port (device_id, port, created_at) VALUES (?, ?, ?)
		ON CONFLICT (device_id, port) DO UPDATE SET created_at = excluded.created_at`, device, port, ts(now)); err != nil {
		return fmt.Errorf("store: add service port: %w", err)
	}
	return nil
}

// RemoveServicePort forgets one. A service found there stays (DeleteService
// removes both).
func (s *Store) RemoveServicePort(ctx context.Context, device string, port int) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM service_port WHERE device_id = ? AND port = ?`, device, port)
	if err != nil {
		return fmt.Errorf("store: remove service port: %w", err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// WithServicePorts is st with the ports added by hand among its port hints,
// for checks.Targets. st itself isn't changed.
func WithServicePorts(st *diff.State, ports []ServicePort) *diff.State {
	if len(ports) == 0 {
		return st
	}
	out := *st
	out.Services = slices.Clone(st.Services)
	for _, p := range ports {
		out.Services = append(out.Services, model.Service{DeviceID: p.DeviceID, Port: p.Port, Source: ServiceManual})
	}
	return &out
}
