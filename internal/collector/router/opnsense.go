package router

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// OPNsense raw files.
const (
	OpnSystem    = "system.json"     // diagnostics/system/system_information
	OpnIfaces    = "interfaces.json" // interfaces/overview/export
	OpnVLANs     = "vlans.json"      // interfaces/vlan_settings/search_item
	OpnGateways  = "gateways.json"   // routes/gateway/status
	OpnARP       = "arp.json"        // diagnostics/interface/get_arp
	OpnLeases    = "leases.json"     // dnsmasq, Kea or ISC leases search
	OpnForwards  = "forwards.json"   // firewall/d_nat/search_rule (26.1+)
	OpnWireGuard = "wireguard.json"  // wireguard/service/show
	OpnOpenVPN   = "openvpn.json"    // openvpn/service/search_sessions
)

// opnEndpoints are the only requests sent: GETs. The hint names the
// privilege (System › Access › Groups) each one needs.
var opnEndpoints = []endpoint{
	{file: OpnSystem, paths: []string{"/api/diagnostics/system/system_information"}, required: true, part: "system",
		hint: "Dashboard (all)"},
	{file: OpnIfaces, paths: []string{"/api/interfaces/overview/export"}, required: true, part: "interfaces",
		hint: "Status: Interfaces"},
	{file: OpnVLANs, paths: []string{"/api/interfaces/vlan_settings/search_item"}, part: "vlans",
		hint: "Interfaces: Other Types: VLAN"},
	{file: OpnGateways, paths: []string{"/api/routes/gateway/status"}, part: "gateways",
		hint: "Status: Gateways"},
	{file: OpnARP, paths: []string{"/api/diagnostics/interface/get_arp"}, part: "arp table",
		hint: "Diagnostics: ARP Table"},
	{file: OpnLeases, paths: []string{"/api/dnsmasq/leases/search", "/api/kea/leases4/search", "/api/dhcpv4/leases/search_lease"},
		part: "dhcp leases", hint: "Status: DHCP leases (or Services: Dnsmasq / Kea)"},
	{file: OpnForwards, paths: []string{"/api/firewall/d_nat/search_rule"}, part: "forwards",
		hint: "Firewall: NAT: Port Forward"},
	{file: OpnWireGuard, paths: []string{"/api/wireguard/service/show"}, part: "wireguard",
		hint: "VPN: WireGuard"},
	{file: OpnOpenVPN, paths: []string{"/api/openvpn/service/search_sessions"}, part: "openvpn",
		hint: "Status: OpenVPN"},
}

// OPNsense reads one OPNsense firewall.
type OPNsense struct {
	common
	base string
	hc   *http.Client
	now  func() time.Time
}

// NewOPNsense builds the collector from its config entry.
func NewOPNsense(c config.OPNsense, log *slog.Logger) (*OPNsense, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	key, secret := c.APIKey, c.APISecret
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second, Auth: func(r *http.Request) { r.SetBasicAuth(key, secret) }})
	if err != nil {
		return nil, err
	}
	return &OPNsense{common: common{name: c.Name, kind: KindOPNsense, host: u.Hostname()}, base: u.String(), hc: hc,
		now: time.Now}, nil
}

// Collect implements collector.Collector.
func (c *OPNsense) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Fetch implements collector.Fetcher.
func (c *OPNsense) Fetch(ctx context.Context) (collector.Raw, error) {
	raw, missing, err := getAll(ctx, c.hc, c.base, opnEndpoints, OPNsenseWireType)
	if err != nil {
		return nil, fmt.Errorf("opnsense: %w", err)
	}
	if cfg, miss := fetchOPNsenseConfig(ctx, c.hc, c.base); cfg != nil {
		raw[OpnConfig] = cfg
	} else if miss != "" {
		missing = append(missing, miss)
	}
	stamp(raw, c.host, c.now(), missing)
	return raw, nil
}

// Parse implements collector.Fetcher.
func (c *OPNsense) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseOPNsense(c.name, raw)
}

// ParseOPNsense is the registered parser.
func ParseOPNsense(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	var sys opnSystem
	if err := unmarshal(raw, OpnSystem, &sys, true); err != nil {
		return nil, err
	}
	in.Hostname, _, _ = strings.Cut(sys.Name, ".")
	in.Vendor, in.OS = "Deciso", "OPNsense"
	if len(sys.Versions) > 0 {
		// "OPNsense 25.7.4-amd64"
		f := strings.Fields(sys.Versions[0])
		if len(f) >= 2 {
			in.OS = f[0]
			in.OSVersion, _, _ = strings.Cut(f[1], "-")
		}
	}
	var ifs []opnIface
	if err := unmarshal(raw, OpnIfaces, &ifs, true); err != nil {
		return nil, err
	}
	var vl opnRows[opnVLAN]
	if err := unmarshal(raw, OpnVLANs, &vl, false); err != nil {
		return nil, err
	}
	parent := map[string]string{}
	for _, v := range vl.Rows {
		parent[v.VLANIf] = v.If
	}
	for _, x := range ifs {
		if x.Device == "" || x.Device == "lo0" || strings.HasPrefix(x.Device, "pflog") || strings.HasPrefix(x.Device, "pfsync") ||
			strings.HasPrefix(x.Device, "enc") {
			continue
		}
		p := port{Name: x.Device, Label: x.Description, MAC: x.MAC, Up: x.Status == "up", Kind: bsdKind(x.Device)}
		if int(x.VLANTag) > 0 {
			p.Kind, p.VLAN, p.Parent = model.IfVLAN, int(x.VLANTag), parent[x.Device]
		}
		for _, a := range x.IPv4 {
			if a.IPAddr != "" {
				p.Addrs = append(p.Addrs, a.IPAddr)
			}
		}
		if len(p.Addrs) == 0 && x.Addr4 != "" {
			p.Addrs = []string{x.Addr4}
		}
		in.Ports = append(in.Ports, p)
		if x.Identifier == "" || (x.Enabled != nil && !*x.Enabled) {
			continue // not assigned / not enabled: a port, not a network
		}
		n := model.Network{Name: x.Description, Interface: x.Device, Up: p.Up, VLAN: p.VLAN, Parent: p.Parent,
			Role: model.RoleLAN}
		if n.Name == "" {
			n.Name = x.Identifier
		}
		switch {
		case strings.HasPrefix(x.Device, "wg") || strings.HasPrefix(x.Device, "ovpn") || strings.HasPrefix(x.Device, "tun"):
			n.Role = model.RoleVPN
		case x.Identifier == "wan" || strings.HasPrefix(x.Identifier, "wan") || len(x.Gateways) > 0:
			n.Role = model.RoleWAN
		}
		if len(p.Addrs) > 0 {
			n.Address, n.CIDR = addrOf(p.Addrs[0]), cidrOf(p.Addrs[0])
		}
		if len(x.Gateways) > 0 {
			n.Gateway = x.Gateways[0]
		}
		in.Networks = append(in.Networks, n)
	}

	var gw opnGateways
	if _, ok := raw[OpnGateways]; ok {
		if err := unmarshal(raw, OpnGateways, &gw, false); err != nil {
			return nil, err
		}
		in.GatewaysRead = true
		for _, g := range gw.Items {
			loss, delay := num(g.Loss), num(g.Delay)
			st, why := gatewayStatus(g.Status, loss, delay)
			addr := g.Address
			if addr == "~" {
				addr = ""
			}
			mon := g.Monitor
			if mon == "~" {
				mon = ""
			}
			in.Gateways = append(in.Gateways, gateway{Name: g.Name, Address: addr, Monitor: mon, Status: st, Reason: why,
				LossPct: loss, DelayMs: delay})
		}
	}

	var arp []opnARP
	if err := unmarshal(raw, OpnARP, &arp, false); err != nil {
		return nil, err
	}
	for _, a := range arp {
		if a.Expired {
			continue
		}
		in.Neighbors = append(in.Neighbors, collector.Seen{MAC: a.MAC, IP: a.IP, Hostname: a.Hostname})
	}

	var ls opnRows[opnLease]
	if err := unmarshal(raw, OpnLeases, &ls, false); err != nil {
		return nil, err
	}
	for _, l := range ls.Rows {
		mac := l.HWAddr
		if mac == "" {
			mac = l.MAC
		}
		x := model.Lease{IP: l.Address, MAC: model.MustMAC(mac), Hostname: clean(l.Hostname), Network: l.IfDescr,
			Static: strings.EqualFold(l.LeaseType, "static") || strings.EqualFold(l.Type, "static") || len(l.Reserved) > 0}
		switch {
		case int64(l.Expire) > 0:
			t := time.Unix(int64(l.Expire), 0).UTC()
			x.Expires = &t
		case l.Ends != "":
			if t, err := time.Parse("2006/01/02 15:04:05", l.Ends); err == nil {
				x.Expires = &t
			}
		}
		if x.Network == "" {
			x.Network = networkOf(in.Networks, x.IP)
		}
		if x.IP != "" {
			in.Leases = append(in.Leases, x)
		}
	}

	var fw opnRows[opnForward]
	if err := unmarshal(raw, OpnForwards, &fw, false); err != nil {
		return nil, err
	}
	for _, f := range fw.Rows {
		dst := f.DstNet
		if strings.EqualFold(dst, "any") || strings.HasSuffix(dst, "ip") { // "wanip": the interface's own address
			dst = ""
		}
		from := f.SrcNet
		if strings.EqualFold(from, "any") {
			from = ""
		}
		in.Forwards = append(in.Forwards, model.Forward{Name: f.Descr, Interface: f.Interface, Protocol: proto(f.Protocol),
			ExtPort: portOnly(f.DstPort), ExtIP: dst, FromNet: from, IntIP: f.Target, IntPort: portOnly(f.LocalPort),
			Enabled: f.Disabled != "1"})
	}

	_, at, _ := readStamp(raw)
	var wg opnRows[opnWGRow]
	if err := unmarshal(raw, OpnWireGuard, &wg, false); err != nil {
		return nil, err
	}
	for _, r := range wg.Rows {
		if r.Type != "peer" || r.PublicKey == "" {
			continue
		}
		tun := r.IfName
		if tun == "" {
			tun = r.If
		}
		vp := model.VPNPeer{Kind: "wireguard", Tunnel: tun, ID: r.PublicKey, Name: r.Name, Endpoint: r.Endpoint,
			Addresses: splitList(r.AllowedIPs), RxBytes: int64(r.Rx), TxBytes: int64(r.Tx)}
		if vp.Endpoint == "(none)" {
			vp.Endpoint = ""
		}
		if r.Handshake > 0 {
			t := time.Unix(int64(r.Handshake), 0).UTC()
			vp.LastSeen = &t
			vp.Connected = !at.IsZero() && at.Sub(t) < wgFresh
		}
		in.Peers = append(in.Peers, vp)
	}
	var ov opnRows[opnOVPNRow]
	if err := unmarshal(raw, OpnOpenVPN, &ov, false); err != nil {
		return nil, err
	}
	for _, r := range ov.Rows {
		if r.CommonName == "" {
			continue // a server or client instance's own row, not a session
		}
		vp := model.VPNPeer{Kind: "openvpn", Tunnel: r.Description, ID: r.CommonName, Name: r.CommonName,
			Endpoint: r.RealAddress, Connected: true, RxBytes: int64(r.BytesRx), TxBytes: int64(r.BytesTx)}
		if vp.Tunnel == "" {
			vp.Tunnel = r.ID
		}
		if r.VirtualAddress != "" {
			vp.Addresses = []string{r.VirtualAddress}
		}
		if t, err := time.Parse("2006-01-02 15:04:05", r.ConnectedSince); err == nil {
			vp.LastSeen = &t
		}
		in.Peers = append(in.Peers, vp)
	}
	snap := build(name, KindOPNsense, raw, &in)
	addConfig(snap, raw, KindOPNsense)
	return snap, nil
}

// bsdKind guesses nothing beyond the FreeBSD naming every OPNsense / pfSense
// interface follows: bridgeN, laggN, wgN, ovpnsN / ovpncN, tunN, vlanN /
// "<nic>.<tag>" / "<nic>_vlan<tag>".
func bsdKind(dev string) model.InterfaceKind {
	switch {
	case strings.HasPrefix(dev, "bridge"):
		return model.IfBridge
	case strings.HasPrefix(dev, "lagg"):
		return model.IfBond
	case strings.HasPrefix(dev, "wg"), strings.HasPrefix(dev, "ovpn"), strings.HasPrefix(dev, "tun"),
		strings.HasPrefix(dev, "gif"), strings.HasPrefix(dev, "gre"), strings.HasPrefix(dev, "ipsec"):
		return model.IfVirtual
	case strings.HasPrefix(dev, "vlan"), strings.Contains(dev, "_vlan"), dotVLAN.MatchString(dev):
		return model.IfVLAN
	}
	return model.IfEthernet
}
