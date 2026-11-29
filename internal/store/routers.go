package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/model"
)

// Routers returns every router's networks, leases, port forwards and VPN
// peers (M13), ordered by source. deviceID filters to one router ("" = all).
func (s *Store) Routers(ctx context.Context, deviceID string) ([]model.RouterInfo, error) {
	q := `SELECT ` + routerCols + ` FROM router`
	var args []any
	if deviceID != "" {
		q += ` WHERE device_id = ?`
		args = append(args, deviceID)
	}
	out := []model.RouterInfo{}
	err := s.each(ctx, "routers", q+` ORDER BY source`, func(rows *sql.Rows) error {
		r, err := scanRouter(rows)
		if err != nil {
			return err
		}
		out = append(out, r)
		return nil
	}, args...)
	return out, err
}

// routerCols are the columns scanRouter reads.
const routerCols = `source, kind, COALESCE(device_id,''), networks, leases, forwards, peers, missing, vpn_servers, COALESCE(upnp,'')`

func scanRouter(rows *sql.Rows) (model.RouterInfo, error) {
	var r model.RouterInfo
	var nets, leases, fwds, peers, missing, servers, upnp string
	if err := rows.Scan(&r.Source, &r.Kind, &r.DeviceID, &nets, &leases, &fwds, &peers, &missing, &servers, &upnp); err != nil {
		return r, err
	}
	if upnp != "" {
		r.UPnP = &model.UPnP{}
		if err := json.Unmarshal([]byte(upnp), r.UPnP); err != nil {
			return r, fmt.Errorf("router %s upnp: %w", r.Source, err)
		}
	}
	for _, x := range []struct {
		what string
		js   string
		into any
	}{{"networks", nets, &r.Networks}, {"leases", leases, &r.Leases}, {"forwards", fwds, &r.Forwards},
		{"peers", peers, &r.Peers}, {"missing", missing, &r.Missing}, {"vpn servers", servers, &r.VPNServers}} {
		if err := json.Unmarshal([]byte(x.js), x.into); err != nil {
			return r, fmt.Errorf("router %s %s: %w", r.Source, x.what, err)
		}
	}
	if len(r.VPNServers) == 0 {
		r.VPNServers = nil // omitted when there are none (model.RouterInfo)
	}
	return r, nil
}
