package snmp

import (
	"context"

	"github.com/gosnmp/gosnmp"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
)

// ARP reads only a device's ARP table (IPv4), for a source that knows
// everything else already (EdgeOS, decision 0186). Hosts on the provider's
// side are in it: the caller knows its networks.
func ARP(ctx context.Context, cfg config.SNMP) ([]collector.Seen, error) {
	host, port, err := splitTarget(cfg.Target)
	if err != nil {
		return nil, err
	}
	g, err := params(cfg)
	if err != nil {
		return nil, err
	}
	g.Target, g.Port, g.Context = host, port, ctx
	if err := g.Connect(); err != nil {
		return nil, err
	}
	defer func() { _ = g.Conn.Close() }()
	w := Walk{}
	for _, root := range []string{ipNetToMediaPhysAddress, ipNetToMediaType} {
		if err := g.BulkWalk(walkRoot(root), func(p gosnmp.SnmpPDU) error {
			if v, ok := fromPDU(p); ok {
				w[p.Name] = v
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return arp(w, nil), nil
}
