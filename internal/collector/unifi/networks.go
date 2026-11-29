package unifi

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind of the RouterInfo a UniFi site reports (M16, decision 0031).
const RouterKind = "unifi"

// sites holds what rest/networkconf and rest/portconf say: which network has
// which VLAN, and port profiles' VLAN settings.
type site struct {
	nets     []wireNetwork
	byID     map[string]*wireNetwork
	def      *wireNetwork // the default network (untagged, VLAN 1)
	profiles map[string]wireVLANs
}

// carriesVLAN: a network switch ports tag or leave untagged (not a WAN or VPN).
func carriesVLAN(n *wireNetwork) bool {
	switch n.Purpose {
	case "corporate", "guest", "vlan-only":
		return n.Enabled == nil || *n.Enabled
	}
	return false
}

// vlan is the 802.1Q ID a network rides on: its own, or 1 for the default
// (untagged) network.
func (s *site) vlan(n *wireNetwork) int {
	if n == nil || !carriesVLAN(n) {
		return 0
	}
	if n.VLANEnabled {
		if v := rawInt(n.VLAN); v > 0 && v < 4095 {
			return v
		}
	}
	if n == s.def {
		return 1
	}
	return 0
}

func readSite(raw collector.Raw) (*site, error) {
	b, ok := raw[FileNetworks]
	if !ok {
		return nil, nil
	}
	var nets Networks
	if err := json.Unmarshal(b, &nets); err != nil {
		return nil, fmt.Errorf("unifi %s: %w", FileNetworks, err)
	}
	s := &site{nets: nets.Data, byID: map[string]*wireNetwork{}, profiles: map[string]wireVLANs{}}
	for i := range s.nets {
		n := &s.nets[i]
		s.byID[n.ID] = n
		if carriesVLAN(n) && !n.VLANEnabled && (s.def == nil || n.AttrNoDelete) {
			s.def = n
		}
	}
	if b, ok := raw[FilePortProfiles]; ok {
		var pp PortProfiles
		if err := json.Unmarshal(b, &pp); err != nil {
			return nil, fmt.Errorf("unifi %s: %w", FilePortProfiles, err)
		}
		for _, p := range pp.Data {
			s.profiles[p.ID] = p.wireVLANs
		}
	}
	return s, nil
}

// portVLANs resolves a switch port's untagged (native) VLAN and tagged ones
// from its own settings, else its profile's. ok is false for a port that
// carries no VLANs (a gateway's WAN port, a disabled port).
func (s *site) portVLANs(p *wirePort) (native int, tagged []int, ok bool) {
	if p.NetworkName == "wan" {
		return 0, nil, false
	}
	v := p.wireVLANs
	if pr, has := s.profiles[p.PortconfID]; has && p.PortconfID != "" {
		if v.Forward == "" || v.Forward == "all" {
			v.Forward = pr.Forward
		}
		if v.NativeNetwork == "" {
			v.NativeNetwork = pr.NativeNetwork
		}
		if v.TaggedMgmt == "" {
			v.TaggedMgmt = pr.TaggedMgmt
		}
		if v.Excluded == nil {
			v.Excluded = pr.Excluded
		}
		if v.Tagged == nil {
			v.Tagged = pr.Tagged
		}
	}
	if v.Forward == "disabled" || v.TaggedMgmt == "disabled" {
		return 0, nil, false
	}
	nat := s.def
	if v.NativeNetwork != "" {
		nat = s.byID[v.NativeNetwork] // unknown ID or "none": no untagged VLAN
	}
	native = s.vlan(nat)

	all := func(except []string) []int {
		var out []int
		for i := range s.nets {
			n := &s.nets[i]
			if id := s.vlan(n); id > 0 && id != native && !slices.Contains(except, n.ID) {
				out = append(out, id)
			}
		}
		return out
	}
	switch {
	case v.TaggedMgmt == "block_all" || v.Forward == "native":
	case v.TaggedMgmt == "custom":
		tagged = all(v.Excluded)
	case v.TaggedMgmt == "" && v.Forward == "customize":
		for _, id := range v.Tagged {
			if x := s.vlan(s.byID[id]); x > 0 && x != native && !slices.Contains(tagged, x) {
				tagged = append(tagged, x)
			}
		}
	default: // auto, or forward all
		tagged = all(nil)
	}
	slices.Sort(tagged)
	return native, slices.Compact(tagged), true
}

// routerInfo is the site's networks, leases, reservations and forwards, on
// the gateway (gwKey, "" for a site without a UniFi gateway).
func (s *site) routerInfo(name, gwKey string, gw *wireDevice, clients []wireClient, raw collector.Raw) (model.RouterInfo, error) {
	ri := model.RouterInfo{DeviceKey: gwKey, Kind: RouterKind, Source: name, Networks: []model.Network{},
		Leases: []model.Lease{}, Forwards: []model.Forward{}, Peers: []model.VPNPeer{}}
	for i := range s.nets {
		n := &s.nets[i]
		if n.Enabled != nil && !*n.Enabled {
			continue
		}
		nw := model.Network{Name: n.Name, Up: true}
		pf, perr := netip.ParsePrefix(n.IPSubnet)
		if perr == nil {
			nw.Address, nw.CIDR = pf.Addr().String(), pf.Masked().String()
		}
		switch {
		case carriesVLAN(n):
			nw.Role, nw.VLAN = model.RoleLAN, s.vlan(n)
			if n.DHCPEnabled {
				nw.DHCPStart, nw.DHCPEnd = n.DHCPStart, n.DHCPStop
			}
		case n.Purpose == "wan":
			nw.Role = model.RoleWAN
			var w *wireWAN
			if gw != nil {
				w = gw.WAN1
				if n.WANNetworkgroup == "WAN2" {
					w = gw.WAN2
				}
			}
			if w == nil || (w.IP == "" && !w.Up) {
				continue // configured, nothing plugged in (like OpenWrt's idle wan6: decision 0028)
			}
			nw.Interface, nw.Up, nw.Gateway = w.Ifname, w.Up, w.Gateway
			if a, err := netip.ParseAddr(w.IP); err == nil {
				nw.Address = a.String()
				if bits := maskBits(w.Netmask); bits > 0 {
					nw.CIDR = netip.PrefixFrom(a, bits).Masked().String()
				}
			}
		case strings.Contains(n.Purpose, "vpn"):
			if v, ok := vpnServer(n); ok {
				ri.VPNServers = append(ri.VPNServers, v)
			}
			if perr != nil {
				continue // a site-to-site tunnel without a subnet of its own
			}
			nw.Role = model.RoleVPN
		default:
			if perr != nil {
				continue
			}
			nw.Role = model.RoleOther
		}
		ri.Networks = append(ri.Networks, nw)
	}

	netName := func(id, fallback string) string {
		if n := s.byID[id]; n != nil {
			return n.Name
		}
		return fallback
	}
	seen := map[string]bool{}
	for _, c := range clients {
		mac := model.MustMAC(c.MAC)
		host := c.Hostname
		if host == "" {
			host = c.Name
		}
		if c.UseFixedIP && ip(c.FixedIP) != "" {
			l := model.Lease{Network: netName(c.NetworkID, c.Network), IP: ip(c.FixedIP), MAC: mac, Hostname: host, Static: true}
			if !seen[l.Key()] {
				seen[l.Key()] = true
				ri.Leases = append(ri.Leases, l)
			}
		}
		// A dynamic lease: UniFi doesn't say when it ends.
		reserved := c.UseFixedIP && ip(c.FixedIP) == ip(c.IP)
		if c.DHCPEndTime != nil && ip(c.IP) != "" && !reserved {
			l := model.Lease{Network: netName(c.NetworkID, c.Network), IP: ip(c.IP), MAC: mac, Hostname: host}
			if !seen[l.Key()] {
				seen[l.Key()] = true
				ri.Leases = append(ri.Leases, l)
			}
		}
	}
	if b, ok := raw[FileUsers]; ok {
		var users Users
		if err := json.Unmarshal(b, &users); err != nil {
			return ri, fmt.Errorf("unifi %s: %w", FileUsers, err)
		}
		for _, u := range users.Data {
			if !u.UseFixedIP || ip(u.FixedIP) == "" {
				continue
			}
			host := u.Hostname
			if host == "" {
				host = u.Name
			}
			l := model.Lease{Network: netName(u.NetworkID, ""), IP: ip(u.FixedIP), MAC: model.MustMAC(u.MAC), Hostname: host,
				Static: true}
			if !seen[l.Key()] {
				seen[l.Key()] = true
				ri.Leases = append(ri.Leases, l)
			}
		}
	}
	if b, ok := raw[FileForwards]; ok {
		var fw PortForwards
		if err := json.Unmarshal(b, &fw); err != nil {
			return ri, fmt.Errorf("unifi %s: %w", FileForwards, err)
		}
		for _, f := range fw.Data {
			x := model.Forward{Name: f.Name, Interface: f.Interface, Protocol: proto(f.Proto), ExtPort: f.DstPort,
				IntIP: ip(f.Fwd), IntPort: f.FwdPort, Enabled: f.Enabled}
			if x.IntPort == x.ExtPort {
				x.IntPort = ""
			}
			if d := ip(f.DestinationIP); d != "" {
				x.ExtIP = d
			}
			if f.SrcLimiting && f.Src != "" && f.Src != "any" {
				x.FromNet = f.Src
			}
			ri.Forwards = append(ri.Forwards, x)
		}
	} else {
		ri.Missing = append(ri.Missing, "forwards: rest/portforward not readable")
	}
	if b, ok := raw[FileSettings]; ok {
		var st Settings
		if err := json.Unmarshal(b, &st); err != nil {
			return ri, fmt.Errorf("unifi %s: %w", FileSettings, err)
		}
		for _, x := range st.Data {
			if x.Key == "usg" && x.UPnPEnabled != nil {
				// UniFi doesn't list the mappings UPnP opened (no endpoint for them).
				ri.UPnP = &model.UPnP{Enabled: *x.UPnPEnabled, Mappings: []model.UPnPMapping{}, MappingsUnknown: *x.UPnPEnabled}
			}
		}
	}
	slices.SortFunc(ri.VPNServers, func(a, b model.VPNServer) int { return strings.Compare(a.Key(), b.Key()) })
	slices.SortFunc(ri.Networks, func(a, b model.Network) int { return strings.Compare(a.Key(), b.Key()) })
	slices.SortFunc(ri.Leases, func(a, b model.Lease) int { return strings.Compare(a.Key(), b.Key()) })
	slices.SortFunc(ri.Forwards, func(a, b model.Forward) int { return strings.Compare(a.Key(), b.Key()) })
	return ri, nil
}

// vpnServer is the VPN server a VPN network runs (M17): a remote-access
// server (WireGuard, OpenVPN, L2TP) or a site-to-site tunnel.
func vpnServer(n *wireNetwork) (model.VPNServer, bool) {
	v := model.VPNServer{Name: n.Name, Interface: n.WGInterface, Protocol: "udp", Enabled: n.Enabled == nil || *n.Enabled}
	if p := rawInt(n.LocalPort); p > 0 {
		v.Port = strconv.Itoa(p)
	}
	switch t := n.VPNType; {
	case strings.HasPrefix(t, "wireguard"):
		v.Kind = "wireguard"
	case strings.HasPrefix(t, "openvpn"):
		v.Kind = "openvpn"
	case strings.HasPrefix(t, "l2tp"):
		v.Kind, v.Port = "l2tp", "500,4500"
	case strings.HasPrefix(t, "ipsec") || (t == "" && n.Purpose == "site-vpn"):
		v.Kind, v.Port = "ipsec", "500,4500"
	default:
		return v, false
	}
	if v.Interface == "" {
		v.Interface = "wan"
	}
	if n.Purpose == "site-vpn" {
		v.Peer = ip(n.IPsecPeer)
	}
	return v, true
}

func proto(p string) string {
	switch p {
	case "tcp_udp":
		return "tcp/udp"
	case "", "all":
		return "any"
	}
	return p
}

// maskBits turns "255.255.254.0" into 23 (0 for anything that isn't a mask).
func maskBits(m string) int {
	a, err := netip.ParseAddr(m)
	if err != nil || !a.Is4() {
		return 0
	}
	b := a.As4()
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	n := 0
	for v&0x80000000 != 0 {
		n++
		v <<= 1
	}
	if v != 0 {
		return 0
	}
	return n
}
