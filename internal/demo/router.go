package demo

import (
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// buildRouter is what the demo's gateway reports as a router (M13): its
// networks and VLANs, the WAN gateway, DHCP leases, port forwards and
// WireGuard peers. Its record shares the gateway's MAC, so it merges into
// gw-01. The WAN uses a documentation address (RFC 5737), never a real one.
func buildRouter(s *collector.Snapshot, st state, _ bool) {
	s.Devices = append(s.Devices, model.Device{Key: "rtr", Kind: model.KindRouter, Name: "gw-01", OS: "UniFi OS",
		MgmtIP: "10.10.0.1", MACs: []string{devMAC(nGateway)}, MayBeGuest: true, Status: model.StatusUp})
	s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: "rtr", Name: "Port 9", MAC: portMAC(nGateway, 9),
		Kind: model.IfRJ45, OperUp: true, SpeedMbps: 2500})

	at := st.at.UTC()
	in := func(d time.Duration) *time.Time { t := at.Add(d).Truncate(time.Minute); return &t }
	ri := model.RouterInfo{DeviceKey: "rtr", Kind: Kind, Source: s.Collector,
		Networks: []model.Network{
			{Name: "WAN", Interface: "Port 9", Role: model.RoleWAN, Address: "203.0.113.10", CIDR: "203.0.113.0/24",
				Gateway: "203.0.113.1", Up: true},
			{Name: "LAN", Interface: "br0", Role: model.RoleLAN, Address: "10.10.0.1", CIDR: "10.10.0.0/16", Up: true,
				DHCPStart: "10.10.20.100", DHCPEnd: "10.10.20.250"},
			{Name: "Cameras", Interface: "br0.30", Role: model.RoleLAN, VLAN: 30, Parent: "br0", Address: "10.30.0.1",
				CIDR: "10.30.0.0/24", Up: true, DHCPStart: "10.30.0.100", DHCPEnd: "10.30.0.200"},
			{Name: "Guest", Interface: "br0.40", Role: model.RoleLAN, VLAN: 40, Parent: "br0", Address: "10.40.0.1",
				CIDR: "10.40.0.0/24", Up: true, DHCPStart: "10.40.0.100", DHCPEnd: "10.40.0.200"},
			{Name: "wg0", Interface: "wg0", Role: model.RoleVPN, Address: "10.99.0.1", CIDR: "10.99.0.0/24", Up: true},
		},
		Forwards: []model.Forward{
			{Name: "proxy https", Interface: "WAN", Protocol: "tcp", ExtPort: "443", IntIP: "10.10.1.12", IntPort: "443", Enabled: true},
			{Name: "plex", Interface: "WAN", Protocol: "tcp", ExtPort: "32400", IntIP: "10.10.1.13", Enabled: true},
			{Name: "old game server", Interface: "WAN", Protocol: "udp", ExtPort: "27015", IntIP: "10.10.20.90", Enabled: false},
		},
		Peers: []model.VPNPeer{
			{Kind: "wireguard", Tunnel: "wg0", Name: "phone", ID: "DEMOPEERAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
				Endpoint: "198.51.100.23:51820", Addresses: []string{"10.99.0.2/32"}, Connected: true,
				LastSeen: in(-40 * time.Second), RxBytes: 18_400_000, TxBytes: 2_100_000},
			{Kind: "wireguard", Tunnel: "wg0", Name: "laptop", ID: "DEMOPEERBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
				Addresses: []string{"10.99.0.3/32"}, LastSeen: in(-26 * time.Hour)},
		},
	}
	// M17: a WireGuard server, UPnP on with a console's mapping, and while
	// build-01 runs someone forwards SSH to it (exposure_new, then _gone).
	ri.VPNServers = []model.VPNServer{{Kind: "wireguard", Name: "wg0", Interface: "WAN", Protocol: "udp", Port: "51820", Enabled: true}}
	ri.UPnP = &model.UPnP{Enabled: true, Mappings: []model.UPnPMapping{{Protocol: "udp", ExtPort: "3074", IntIP: "10.10.20.52",
		IntPort: "3074", Description: "console-01 (game chat)"}}}
	if st.vmRunning {
		ri.Forwards = append(ri.Forwards, model.Forward{Name: "build-01 ssh", Interface: "WAN", Protocol: "tcp", ExtPort: "2222",
			IntIP: "10.10.1.22", IntPort: "22", Enabled: true})
	}
	for _, c := range clients {
		ri.Leases = append(ri.Leases, model.Lease{Network: "LAN", IP: c.ip, MAC: clientMAC(c.n), Hostname: c.name,
			Expires: in(time.Duration(c.n) * 47 * time.Minute)})
	}
	for _, g := range guests {
		if g.ip != "" && g.running(st) {
			ri.Leases = append(ri.Leases, model.Lease{Network: "LAN", IP: g.ip, MAC: guestMAC(g.vmid), Hostname: g.name, Static: true})
		}
	}
	s.Routers = []model.RouterInfo{ri}
	s.HealthRead = append(s.HealthRead, "rtr")
	s.Health = append(s.Health, model.Health{DeviceKey: "rtr", Kind: model.HealthGateway, Name: "WAN_DHCP",
		Status: model.HealthOK, Detail: map[string]any{"address": "203.0.113.1", "loss_pct": 0.0, "delay_ms": 3.8}})
}
