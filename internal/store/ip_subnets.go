package store

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

// Subnet names (decision 0200): what someone calls a subnet. Written only by
// the API: discovery never reads or writes them.

// MaxSubnetName is the longest name of a subnet, in characters.
const MaxSubnetName = 100

// SubnetNames are the names given by hand, by network ("10.0.20.0/24").
func (s *Store) SubnetNames(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cidr, name FROM ip_subnet`)
	if err != nil {
		return nil, fmt.Errorf("store: subnet names: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var cidr, name string
		if err := rows.Scan(&cidr, &name); err != nil {
			return nil, fmt.Errorf("store: subnet names: %w", err)
		}
		out[cidr] = name
	}
	return out, rows.Err()
}

// NameSubnet gives a subnet a name; "" takes it away again.
func (s *Store) NameSubnet(ctx context.Context, cidr, name, by string, now time.Time) error {
	p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	name = strings.TrimSpace(name)
	switch {
	case err != nil || p != p.Masked():
		return fmt.Errorf("%w: %q is not a subnet, like 10.0.20.0/24", ErrInvalid, cidr)
	case !utf8.ValidString(name):
		return fmt.Errorf("%w: not valid UTF-8 text", ErrInvalid)
	case utf8.RuneCountInString(name) > MaxSubnetName:
		return fmt.Errorf("%w: the name is longer than %d characters", ErrInvalid, MaxSubnetName)
	case strings.ContainsAny(name, "\n\r\t"):
		return fmt.Errorf("%w: the name is one line", ErrInvalid)
	}
	if name == "" {
		_, err = s.db.ExecContext(ctx, `DELETE FROM ip_subnet WHERE cidr = ?`, p.String())
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO ip_subnet (cidr, name, updated_at, updated_by) VALUES (?, ?, ?, ?)
			ON CONFLICT (cidr) DO UPDATE SET name = excluded.name, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			p.String(), name, ts(now), by)
	}
	if err != nil {
		return fmt.Errorf("store: name subnet: %w", err)
	}
	return nil
}
