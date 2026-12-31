package router

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// pfSense raw files (the REST API package, v2).
const (
	PfVersion   = "version.json"    // system/version
	PfHostname  = "hostname.json"   // system/hostname
	PfIfaces    = "interfaces.json" // status/interfaces
	PfVLANs     = "vlans.json"      // interface/vlans
	PfGateways  = "gateways.json"   // status/gateways
	PfARP       = "arp.json"        // diagnostics/arp_table
	PfLeases    = "leases.json"     // status/dhcp_server/leases
	PfForwards  = "forwards.json"   // firewall/nat/port_forwards
	PfWireGuard = "wireguard.json"  // vpn/wireguard/peers (configured peers; no live status)
	PfOpenVPN   = "openvpn.json"    // status/openvpn/servers
)

// pfEndpoints are the only requests sent: GETs. The hint names the REST API
// privilege each needs (System › User Manager › the user's privileges).
var pfEndpoints = []endpoint{
	{file: PfVersion, paths: []string{"/api/v2/system/version"}, required: true, part: "system",
		hint: "api-v2-system-version-get"},
	{file: PfHostname, paths: []string{"/api/v2/system/hostname"}, part: "hostname",
		hint: "api-v2-system-hostname-get"},
	{file: PfIfaces, paths: []string{"/api/v2/status/interfaces"}, required: true, part: "interfaces",
		hint: "api-v2-status-interfaces-get"},
	{file: PfVLANs, paths: []string{"/api/v2/interface/vlans"}, part: "vlans", hint: "api-v2-interface-vlans-get"},
	{file: PfGateways, paths: []string{"/api/v2/status/gateways"}, part: "gateways", hint: "api-v2-status-gateways-get"},
	{file: PfARP, paths: []string{"/api/v2/diagnostics/arp_table"}, part: "arp table",
		hint: "api-v2-diagnostics-arp_table-get"},
	{file: PfLeases, paths: []string{"/api/v2/status/dhcp_server/leases"}, part: "dhcp leases",
		hint: "api-v2-status-dhcp_server-leases-get"},
	{file: PfForwards, paths: []string{"/api/v2/firewall/nat/port_forwards"}, part: "forwards",
		hint: "api-v2-firewall-nat-port_forwards-get"},
	{file: PfWireGuard, paths: []string{"/api/v2/vpn/wireguard/peers"}, part: "wireguard",
		hint: "api-v2-vpn-wireguard-peers-get"},
	{file: PfOpenVPN, paths: []string{"/api/v2/status/openvpn/servers"}, part: "openvpn",
		hint: "api-v2-status-openvpn-servers-get"},
}

// PfSense reads one pfSense firewall through the REST API package.
type PfSense struct {
	common
	base string
	hc   *http.Client
	now  func() time.Time
}

// NewPfSense builds the collector from its config entry.
func NewPfSense(c config.PfSense, log *slog.Logger) (*PfSense, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	key := c.APIKey
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second, Auth: func(r *http.Request) { r.Header.Set("X-API-Key", key) }})
	if err != nil {
		return nil, err
	}
	return &PfSense{common: common{name: c.Name, kind: KindPfSense, host: u.Hostname()}, base: u.String(), hc: hc,
		now: time.Now}, nil
}

// Collect implements collector.Collector.
func (c *PfSense) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Fetch implements collector.Fetcher.
func (c *PfSense) Fetch(ctx context.Context) (collector.Raw, error) {
	raw, missing, err := getAll(ctx, c.hc, c.base, pfEndpoints, PfSenseWireType)
	if err != nil {
		return nil, fmt.Errorf("pfsense: %w", err)
	}
	stamp(raw, c.host, c.now(), missing)
	return raw, nil
}

// Parse implements collector.Fetcher.
func (c *PfSense) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParsePfSense(c.name, raw)
}

// ParsePfSense is the registered parser.
func ParsePfSense(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	var ver pfOne[pfVersion]
	if err := unmarshal(raw, PfVersion, &ver, true); err != nil {
		return nil, err
	}
	in.Vendor, in.OS = "Netgate", "pfSense"
	in.OSVersion = strings.TrimSuffix(ver.Data.Version, "-RELEASE")
	var hn pfOne[pfHostname]
	if err := unmarshal(raw, PfHostname, &hn, false); err != nil {
		return nil, err
	}
	in.Hostname = hn.Data.Hostname

	var ifs pfList[pfIface]
	if err := unmarshal(raw, PfIfaces, &ifs, true); err != nil {
		return nil, err
	}
	var vl pfList[pfVLAN]
	if err := unmarshal(raw, PfVLANs, &vl, false); err != nil {
		return nil, err
	}
	vlans := map[string]pfVLAN{}
	for _, v := range vl.Data {
		vlans[v.VLANIf] = v
	}
	for _, x := range ifs.Data {
		if x.HWIf == "" {
			continue
		}
		p := port{Name: x.HWIf, Label: x.Descr, MAC: x.MAC, Up: x.Status == "up", Kind: bsdKind(x.HWIf),
			SpeedMbps: mediaSpeed(x.Media)}
		if v, ok := vlans[x.HWIf]; ok {
			p.Kind, p.VLAN, p.Parent = model.IfVLAN, int(v.Tag), v.If
		}
		if x.IPAddr != "" && x.IPAddr != "dhcp" {
			p.Addrs = []string{withMask(x.IPAddr, x.Subnet)}
		}
		in.Ports = append(in.Ports, p)
		if x.Enable != nil && !*x.Enable {
			continue
		}
		n := model.Network{Name: x.Descr, Interface: x.HWIf, Up: p.Up, VLAN: p.VLAN, Parent: p.Parent, Role: model.RoleLAN,
			Gateway: x.Gateway}
		if n.Name == "" {
			n.Name = x.Name
		}
		switch {
		case p.Kind == model.IfVirtual:
			n.Role = model.RoleVPN
		case x.Name == "wan" || x.Gateway != "":
			n.Role = model.RoleWAN
		}
		if len(p.Addrs) > 0 {
			n.Address, n.CIDR = addrOf(p.Addrs[0]), cidrOf(p.Addrs[0])
		}
		in.Networks = append(in.Networks, n)
	}

	var gw pfList[pfGateway]
	if _, ok := raw[PfGateways]; ok {
		if err := unmarshal(raw, PfGateways, &gw, false); err != nil {
			return nil, err
		}
		in.GatewaysRead = true
		for _, g := range gw.Data {
			st, why := gatewayStatus(g.Status, g.Loss, g.Delay)
			in.Gateways = append(in.Gateways, gateway{Name: g.Name, Address: g.SrcIP, Monitor: g.MonitorIP, Status: st,
				Reason: why, LossPct: g.Loss, DelayMs: g.Delay})
		}
	}

	var arp pfList[pfARP]
	if err := unmarshal(raw, PfARP, &arp, false); err != nil {
		return nil, err
	}
	for _, a := range arp.Data {
		if strings.Contains(strings.ToLower(a.Expires), "expired") {
			continue
		}
		in.Neighbors = append(in.Neighbors, collector.Seen{MAC: a.MAC, IP: a.IPAddress, Hostname: a.Hostname})
	}

	var ls pfList[pfLease]
	if err := unmarshal(raw, PfLeases, &ls, false); err != nil {
		return nil, err
	}
	for _, l := range ls.Data {
		if l.IP == "" || strings.EqualFold(l.ActiveStatus, "expired") {
			continue
		}
		x := model.Lease{IP: l.IP, MAC: model.MustMAC(l.MAC), Hostname: clean(l.Hostname),
			Static: strings.EqualFold(l.ActiveStatus, "static")}
		if t, err := time.Parse("2006/01/02 15:04:05", l.Ends); err == nil {
			x.Expires = &t
		}
		x.Network = networkOf(in.Networks, x.IP)
		in.Leases = append(in.Leases, x)
	}

	var fw pfList[pfForward]
	if err := unmarshal(raw, PfForwards, &fw, false); err != nil {
		return nil, err
	}
	for _, f := range fw.Data {
		dst := f.Destination
		if strings.EqualFold(dst, "any") || strings.HasSuffix(dst, "ip") { // "wanip": the interface's own address
			dst = ""
		}
		from := f.Source
		if strings.EqualFold(from, "any") {
			from = ""
		}
		in.Forwards = append(in.Forwards, model.Forward{Name: f.Descr, Interface: f.Interface, Protocol: proto(f.Protocol),
			ExtPort: portOnly(f.DestinationPort), ExtIP: dst, FromNet: from, IntIP: f.Target, IntPort: portOnly(f.LocalPort),
			Enabled: !f.Disabled})
	}

	var wg pfList[pfWGPeer]
	if err := unmarshal(raw, PfWireGuard, &wg, false); err != nil {
		return nil, err
	}
	for _, p := range wg.Data {
		if !p.Enabled {
			continue
		}
		// The REST API lists configured peers only, not their state.
		vp := model.VPNPeer{Kind: "wireguard", Tunnel: p.Tun, ID: p.PublicKey, Name: p.Descr, StateUnknown: true}
		if p.Endpoint != "" {
			vp.Endpoint = p.Endpoint
			if p.Port != "" {
				vp.Endpoint += ":" + p.Port
			}
		}
		for _, a := range p.AllowedIPs {
			vp.Addresses = append(vp.Addresses, a.Address+"/"+strconv.Itoa(a.Mask))
		}
		in.Peers = append(in.Peers, vp)
	}
	var ov pfList[pfOVPNServer]
	if err := unmarshal(raw, PfOpenVPN, &ov, false); err != nil {
		return nil, err
	}
	for _, s := range ov.Data {
		tun := s.Name
		if tun == "" {
			tun = "ovpns" + strconv.Itoa(int(s.VPNID))
		}
		for _, c := range s.Conns {
			vp := model.VPNPeer{Kind: "openvpn", Tunnel: tun, ID: c.CommonName, Name: c.CommonName, Endpoint: c.RealAddress,
				Connected: true, RxBytes: int64(c.BytesRecv), TxBytes: int64(c.BytesSent)}
			if c.VirtualAddr != "" {
				vp.Addresses = []string{c.VirtualAddr}
			}
			if t, err := time.Parse("Mon Jan 2 15:04:05 2006", c.ConnectTime); err == nil {
				vp.LastSeen = &t
			}
			in.Peers = append(in.Peers, vp)
		}
	}
	return build(name, KindPfSense, raw, &in), nil
}

// mediaSpeed reads FreeBSD's media line: "1000baseT <full-duplex>",
// "10Gbase-SR", "2500Base-T".
func mediaSpeed(m string) int {
	m = strings.ToLower(m)
	i := strings.Index(m, "base")
	if i <= 0 {
		return 0
	}
	n := m[:i]
	mult := 1
	if strings.HasSuffix(n, "g") {
		n, mult = strings.TrimSuffix(n, "g"), 1000
	}
	v, err := strconv.Atoi(strings.TrimSpace(n))
	if err != nil {
		return 0
	}
	return v * mult
}
