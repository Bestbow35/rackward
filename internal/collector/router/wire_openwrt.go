package router

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// OpenWrtWireType returns the type an OpenWrt raw file is decoded into (the
// fixture scrubber re-encodes captures through it, and Fetch does the same,
// so nothing unread is kept), or nil.
func OpenWrtWireType(file string) any {
	switch file {
	case OwBoard:
		return &owBoard{}
	case OwIfaces:
		return &owIfaceDump{}
	case OwDevices:
		return &map[string]owDevice{}
	case OwNetwork, OwFirewall, OwDHCP:
		return &owUCI{}
	case OwLeases:
		return &owLeases{}
	case OwHints:
		return &map[string]owHint{}
	case OwARP:
		return &[]owARP{}
	case OwWireGuard:
		return &map[string]owWG{}
	case OwUPnP:
		return &owUPnP{}
	case OwUPnPCfg:
		return &owUCI{}
	}
	return nil
}

type owBoard struct {
	Hostname string `json:"hostname" scrub:"host"`
	Model    string `json:"model,omitempty"`
	Release  struct {
		Distribution string `json:"distribution,omitempty"`
		Version      string `json:"version,omitempty"`
		Revision     string `json:"revision,omitempty"`
		Target       string `json:"target,omitempty"`
	} `json:"release"`
}

type owIfaceDump struct {
	Interface []owIface `json:"interface"`
}

type owIface struct {
	Interface string    `json:"interface"`
	Up        bool      `json:"up"`
	Autostart *bool     `json:"autostart,omitempty"` // false = not started on purpose
	Proto     string    `json:"proto,omitempty"`
	Device    string    `json:"device,omitempty"`
	L3Device  string    `json:"l3_device,omitempty"`
	IPv4      []owAddr  `json:"ipv4-address,omitempty"`
	Route     []owRoute `json:"route,omitempty"`
}

type owAddr struct {
	Address string `json:"address"`
	Mask    int    `json:"mask"`
}

type owRoute struct {
	Target  string `json:"target"`
	Mask    int    `json:"mask"`
	Nexthop string `json:"nexthop,omitempty"`
}

type owDevice struct {
	Type          string   `json:"type,omitempty"`
	DevType       string   `json:"devtype,omitempty"`
	Up            bool     `json:"up"`
	Carrier       *bool    `json:"carrier,omitempty"`
	Present       *bool    `json:"present,omitempty"`
	MAC           string   `json:"macaddr,omitempty"`
	Speed         string   `json:"speed,omitempty"`
	BridgeMembers []string `json:"bridge-members,omitempty"`
	Statistics    *owStats `json:"statistics,omitempty"`
}

// owStats are a device's traffic counters, read for VPN tunnels.
type owStats struct {
	RxBytes uint64 `json:"rx_bytes"`
	TxBytes uint64 `json:"tx_bytes"`
}

// owUCI is a `uci get` answer: sections by name. Only the options Rackward
// reads are kept (no keys or passwords).
type owUCI struct {
	Values map[string]uciSection `json:"values"`
}

// sections in their config order.
func (u *owUCI) sections() []uciSection {
	out := slices.Collect(maps.Values(u.Values))
	slices.SortStableFunc(out, func(a, b uciSection) int { return a.Index - b.Index })
	return out
}

type uciSection struct {
	Type  string `json:".type"`
	Index int    `json:".index"`
	// network: interface / device / bridge-vlan / wireguard_<iface> peers
	Proto       strList `json:"proto,omitempty"` // an interface's protocol, a redirect's protocols
	Device      strList `json:"device,omitempty"`
	IfName      strList `json:"ifname,omitempty"`
	Name        uciText `json:"name,omitempty" scrub:"name"`
	VID         uciText `json:"vid,omitempty"`
	VLAN        uciText `json:"vlan,omitempty"`
	PublicKey   uciText `json:"public_key,omitempty" scrub:"serial"`
	Description uciText `json:"description,omitempty" scrub:"label"`
	AllowedIPs  strList `json:"allowed_ips,omitempty"`
	ListenPort  uciText `json:"listen_port,omitempty"` // a WireGuard interface's port (M17)
	Disabled    uciText `json:"disabled,omitempty"`
	// upnpd (M17): "enabled" (21.02+) or the older "enable_upnp" / "enable_natpmp".
	EnableUPnP   uciText `json:"enable_upnp,omitempty"`
	EnableNATPMP uciText `json:"enable_natpmp,omitempty"`
	// firewall: zone / redirect
	Network  strList `json:"network,omitempty"`
	Masq     uciText `json:"masq,omitempty"`
	Src      uciText `json:"src,omitempty"`
	SrcDPort uciText `json:"src_dport,omitempty"`
	SrcDIP   uciText `json:"src_dip,omitempty"`
	SrcIP    uciText `json:"src_ip,omitempty"`
	DestIP   strList `json:"dest_ip,omitempty"`
	DestPort uciText `json:"dest_port,omitempty"`
	Target   uciText `json:"target,omitempty"`
	Enabled  uciText `json:"enabled,omitempty"`
	// dhcp: dhcp / host
	Interface strList `json:"interface,omitempty"`
	Start     uciText `json:"start,omitempty"`
	Limit     uciText `json:"limit,omitempty"`
	Ignore    uciText `json:"ignore,omitempty"`
	MAC       strList `json:"mac,omitempty"`
}

type owLeases struct {
	DHCP []owLease `json:"dhcp_leases"`
}

type owLease struct {
	Expires  *flexInt `json:"expires,omitempty"` // seconds left; false / missing = never
	Hostname string   `json:"hostname,omitempty" scrub:"name"`
	MAC      string   `json:"macaddr,omitempty"`
	IPAddr   string   `json:"ipaddr,omitempty"`
}

type owHint struct {
	Name string `json:"name,omitempty" scrub:"name"`
}

type owARP struct {
	IP     string `json:"ip"`
	MAC    string `json:"mac"`
	Device string `json:"device"`
}

type owWG struct {
	Peers []owWGPeer `json:"peers"`
}

type owWGPeer struct {
	PublicKey  string  `json:"public_key" scrub:"serial"`
	Endpoint   string  `json:"endpoint,omitempty"`
	AllowedIPs strList `json:"allowed_ips,omitempty"`
	Handshake  flexInt `json:"latest_handshake,omitempty"`
	Rx         flexInt `json:"transfer_rx,omitempty"`
	Tx         flexInt `json:"transfer_tx,omitempty"`
}

// owUPnP is luci.upnp get_status (M17): the mappings miniupnpd holds.
type owUPnP struct {
	Rules []owUPnPRule `json:"rules"`
}

type owUPnPRule struct {
	Proto    string  `json:"proto"`
	ExtPort  flexInt `json:"extport"`
	IntAddr  string  `json:"intaddr"`
	IntPort  flexInt `json:"intport"`
	Expires  flexInt `json:"expires,omitempty"` // seconds left, 0 = permanent
	Descr    string  `json:"descr,omitempty" scrub:"label"`
	HostHint string  `json:"host_hint,omitempty" scrub:"host"`
}

// strList is a uci option: one string or a list of them.
type strList []string

func (l *strList) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*l = strList{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*l = many
	return nil
}

// uciText is a uci option Rackward reads as one text. Any option can be
// written as a list; its values are then joined with spaces, as uci itself
// does, so an unusual one never costs the rest of the file (issue 88).
type uciText string

func (t *uciText) UnmarshalJSON(b []byte) error {
	var l strList
	if err := l.UnmarshalJSON(b); err != nil {
		return err
	}
	*t = uciText(strings.Join(l, " "))
	return nil
}

// first is the first value, or "".
func (l strList) first() string {
	if len(l) == 0 {
		return ""
	}
	return l[0]
}

// list splits space separated values ("tcp udp", "lan guest") as uci does.
func (l strList) list() []string { return splitList(l) }

// flexInt accepts a number, a numeric string or false (0).
type flexInt int64

func (n *flexInt) UnmarshalJSON(b []byte) error {
	var f float64
	if json.Unmarshal(b, &f) == nil {
		*n = flexInt(f)
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil && s != "" {
			return err
		}
		*n = flexInt(v)
		return nil
	}
	var t bool
	if json.Unmarshal(b, &t) == nil {
		*n = 0
		return nil
	}
	return json.Unmarshal(b, new(int64))
}

// sortedKeys returns a map's keys in order.
func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
