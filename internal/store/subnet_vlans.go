package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// The VLAN someone says a subnet is on, and which addresses are virtual
// (decision 0206). Written only by the API; a scan reads both and changes
// neither.

// SetSubnetVLAN says which VLAN a subnet is on; vlan 0 takes it back, so what
// the sources report shows again.
func (s *Store) SetSubnetVLAN(ctx context.Context, cidr string, vlan int, by string, now time.Time) error {
	p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	switch {
	case err != nil:
		return fmt.Errorf("%w: %q is not a subnet, like 10.0.20.0/24", ErrInvalid, cidr)
	case vlan < 0 || vlan > 4094:
		return fmt.Errorf("%w: a VLAN is a number from 1 to 4094", ErrInvalid)
	}
	key := p.Masked().String()
	if vlan == 0 {
		_, err = s.db.ExecContext(ctx, `DELETE FROM subnet_vlan WHERE cidr = ?`, key)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO subnet_vlan (cidr, vlan, updated_at, updated_by) VALUES (?, ?, ?, ?)
			ON CONFLICT (cidr) DO UPDATE SET vlan = excluded.vlan, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			key, vlan, ts(now), by)
	}
	if err != nil {
		return fmt.Errorf("store: subnet VLAN: %w", err)
	}
	return nil
}

// loadAddressMarks reads the subnet VLANs and the virtual addresses.
func (s *Store) loadAddressMarks(ctx context.Context) (vlans map[string]int, virtual map[string]bool, err error) {
	vlans, virtual = map[string]int{}, map[string]bool{}
	err = s.each(ctx, "subnet VLANs", `SELECT cidr, vlan FROM subnet_vlan`, func(rows *sql.Rows) error {
		var cidr string
		var vlan int
		if err := rows.Scan(&cidr, &vlan); err != nil {
			return err
		}
		vlans[cidr] = vlan
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	err = s.each(ctx, "virtual addresses", `SELECT ip FROM ip_record WHERE virtual <> 0`, func(rows *sql.Rows) error {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return err
		}
		virtual[ip] = true
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return vlans, virtual, nil
}
