package unifi

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Wire types: only the fields the parser reads. The fixture scrubber decodes
// raw captures into these and re-encodes them, which drops every other field
// (geo info, WAN details, SSIDs, ids …) before anything reaches testdata/.
// `scrub` tags mark identifying strings that the scrubber replaces.

type envelope[T any] struct {
	Meta struct {
		RC  string `json:"rc"`
		Msg string `json:"msg,omitempty"`
	} `json:"meta"`
	Data []T `json:"data"`
}

// Self is api/self.
type Self = envelope[wireSelf]

type wireSelf struct {
	Name    string `json:"name" scrub:"name"`
	IsSuper bool   `json:"is_super"`
}

// Devices is stat/device.
type Devices = envelope[wireDevice]

type wireDevice struct {
	MAC       string `json:"mac"`
	IP        string `json:"ip,omitempty"`
	LanIP     string `json:"lan_ip,omitempty"`
	Name      string `json:"name,omitempty" scrub:"name"`
	Model     string `json:"model,omitempty"`
	Shortname string `json:"shortname,omitempty"`
	Type      string `json:"type,omitempty"`
	Serial    string `json:"serial,omitempty" scrub:"serial"`
	Version   string `json:"version,omitempty"`
	// Upgradable / UpgradeToFirmware: the controller has newer firmware for it (M19).
	Upgradable        bool        `json:"upgradable,omitempty"`
	UpgradeToFirmware string      `json:"upgrade_to_firmware,omitempty"`
	State             int         `json:"state"`
	PortTable         []wirePort  `json:"port_table,omitempty"`
	EthernetTable     []wireEth   `json:"ethernet_table,omitempty"`
	LLDPTable         []wireLLDP  `json:"lldp_table,omitempty"`
	Uplink            *wireUplink `json:"uplink,omitempty"`
	// A gateway's WAN ports (M16): their address, mask and state.
	WAN1 *wireWAN `json:"wan1,omitempty"`
	WAN2 *wireWAN `json:"wan2,omitempty"`
	// An AP's radios (M23): settings, and what each runs now.
	RadioTable      []wireRadio     `json:"radio_table,omitempty"`
	RadioTableStats []wireRadioStat `json:"radio_table_stats,omitempty"`
	// What it uses now (decision 0156): percentages, and seconds since it started; strings or numbers.
	Stats *struct {
		CPU    json.RawMessage `json:"cpu,omitempty"`
		Mem    json.RawMessage `json:"mem,omitempty"`
		Uptime json.RawMessage `json:"uptime,omitempty"`
	} `json:"system-stats,omitempty"`
}

// wireRadio is a radio's settings: channel and tx_power may be "auto" or
// null; max_txpower is the radio's ceiling.
type wireRadio struct {
	Radio       string          `json:"radio"`
	Channel     json.RawMessage `json:"channel,omitempty"`
	HT          json.RawMessage `json:"ht,omitempty"`
	TxPower     json.RawMessage `json:"tx_power,omitempty"`
	MaxTxPower  json.RawMessage `json:"max_txpower,omitempty"`
	AntennaGain json.RawMessage `json:"antenna_gain,omitempty"`
}

// wireRadioStat is what a radio runs now: channel, transmit power (dBm),
// clients, channel use (%).
type wireRadioStat struct {
	Radio   string          `json:"radio"`
	Channel json.RawMessage `json:"channel,omitempty"`
	TxPower json.RawMessage `json:"tx_power,omitempty"`
	NumSta  int             `json:"num_sta"`
	CuTotal json.RawMessage `json:"cu_total,omitempty"`
}

type wireWAN struct {
	IP      string `json:"ip,omitempty"`
	Netmask string `json:"netmask,omitempty"`
	Gateway string `json:"gateway,omitempty"`
	Ifname  string `json:"ifname,omitempty"`
	Up      bool   `json:"up"`
}

type wirePort struct {
	PortIdx      int             `json:"port_idx"`
	Name         string          `json:"name,omitempty" scrub:"label"`
	Ifname       string          `json:"ifname,omitempty"`
	Media        string          `json:"media,omitempty"`
	Speed        int             `json:"speed"`
	Up           bool            `json:"up"`
	Enable       bool            `json:"enable"`
	IsUplink     bool            `json:"is_uplink"`
	MAC          string          `json:"mac,omitempty"`
	PoEPower     json.RawMessage `json:"poe_power,omitempty"`
	AggregatedBy json.RawMessage `json:"aggregated_by,omitempty"`
	LagMember    bool            `json:"lag_member,omitempty"`
	// Port VLANs (M16): the port's own settings, or a port profile's.
	wireVLANs
	PortconfID  string `json:"portconf_id,omitempty"`
	NetworkName string `json:"network_name,omitempty"` // gateways: "lan" | "wan"
}

// wireVLANs are a port's (or a port profile's) VLAN settings. Older networks
// use forward = all | native | customize | disabled (+ tagged_networkconf_ids);
// newer ones native_networkconf_id + tagged_vlan_mgmt = auto | block_all |
// custom (+ excluded_networkconf_ids).
type wireVLANs struct {
	Forward       string   `json:"forward,omitempty"`
	NativeNetwork string   `json:"native_networkconf_id,omitempty"`
	TaggedMgmt    string   `json:"tagged_vlan_mgmt,omitempty"`
	Excluded      []string `json:"excluded_networkconf_ids,omitempty"`
	Tagged        []string `json:"tagged_networkconf_ids,omitempty"`
}

type wireEth struct {
	MAC     string `json:"mac"`
	Name    string `json:"name,omitempty"`
	NumPort int    `json:"num_port,omitempty"`
	PortIdx int    `json:"port_idx,omitempty"`
}

type wireLLDP struct {
	ChassisID     string   `json:"chassis_id"`
	PortID        string   `json:"port_id"`
	LocalPortIdx  int      `json:"local_port_idx"`
	LocalPortName string   `json:"local_port_name,omitempty"`
	IsWired       bool     `json:"is_wired"`
	MgmtIPs       []string `json:"mgmt_ips,omitempty"`
	SysName       string   `json:"system_name,omitempty" scrub:"name"`
	PortDesc      string   `json:"port_description,omitempty" scrub:"label"`
}

type wireUplink struct {
	UplinkMAC        string `json:"uplink_mac,omitempty"`
	UplinkRemotePort int    `json:"uplink_remote_port,omitempty"`
	PortIdx          int    `json:"port_idx,omitempty"`
	Name             string `json:"name,omitempty"`
	Type             string `json:"type,omitempty"` // wire | wireless
	// A wireless uplink (decision 0152): the radio and channel, how well this AP hears the one it is on (dBm), and its own
	// rates (kbit/s): tx is towards that AP.
	Radio   string          `json:"radio,omitempty"`
	Channel int             `json:"channel,omitempty"`
	Signal  json.RawMessage `json:"signal,omitempty"`
	TxRate  int             `json:"tx_rate,omitempty"`
	RxRate  int             `json:"rx_rate,omitempty"`
}

// Clients is stat/sta.
type Clients = envelope[wireClient]

type wireClient struct {
	MAC      string `json:"mac"`
	Name     string `json:"name,omitempty" scrub:"name"`
	Hostname string `json:"hostname,omitempty" scrub:"host"`
	IP       string `json:"ip,omitempty"`
	IsWired  bool   `json:"is_wired"`
	SwMAC    string `json:"sw_mac,omitempty"`
	SwPort   int    `json:"sw_port,omitempty"`
	VLAN     int    `json:"vlan,omitempty"`
	OUI      string `json:"oui,omitempty"`
	// DHCP (M16): the network it's on and its reservation. dhcpend_time is
	// there only for clients that got their address by DHCP through the
	// gateway; its value isn't a time (a duration), so only its presence is used.
	Network     string `json:"network,omitempty" scrub:"label"`
	NetworkID   string `json:"network_id,omitempty"`
	UseFixedIP  bool   `json:"use_fixedip,omitempty"`
	FixedIP     string `json:"fixed_ip,omitempty"`
	DHCPEndTime *int64 `json:"dhcpend_time,omitempty"`
	// Wi-Fi (M23): the AP it's on, how well the AP hears it (dBm), the
	// radio and channel, the rates (kbit/s) and the controller's score.
	ApMAC        string          `json:"ap_mac,omitempty"`
	Signal       json.RawMessage `json:"signal,omitempty"`
	Noise        json.RawMessage `json:"noise,omitempty"`
	Radio        string          `json:"radio,omitempty"`
	Channel      int             `json:"channel,omitempty"`
	TxRate       int             `json:"tx_rate,omitempty"`
	RxRate       int             `json:"rx_rate,omitempty"`
	Satisfaction json.RawMessage `json:"satisfaction,omitempty"`
}

// Networks is rest/networkconf (M16): the site's networks (LANs, VLANs, VPNs,
// WANs) with their subnets and DHCP ranges. Passwords and keys aren't read.
type Networks = envelope[wireNetwork]

type wireNetwork struct {
	ID              string          `json:"_id"`
	Name            string          `json:"name,omitempty" scrub:"label"`
	Purpose         string          `json:"purpose,omitempty"` // corporate | guest | vlan-only | wan | remote-user-vpn | site-vpn …
	Enabled         *bool           `json:"enabled,omitempty"`
	VLANEnabled     bool            `json:"vlan_enabled,omitempty"`
	VLAN            json.RawMessage `json:"vlan,omitempty"`
	IPSubnet        string          `json:"ip_subnet,omitempty"` // the gateway's address + prefix: "10.0.0.1/24"
	DHCPEnabled     bool            `json:"dhcpd_enabled,omitempty"`
	DHCPStart       string          `json:"dhcpd_start,omitempty"`
	DHCPStop        string          `json:"dhcpd_stop,omitempty"`
	AttrNoDelete    bool            `json:"attr_no_delete,omitempty"` // the default network
	WANNetworkgroup string          `json:"wan_networkgroup,omitempty"`
	// VPN servers (M17): what kind, where it listens, the remote peer.
	VPNType     string          `json:"vpn_type,omitempty"` // wireguard-server | openvpn-server | l2tp-server | ipsec-vpn | wireguard …
	LocalPort   json.RawMessage `json:"local_port,omitempty"`
	WGInterface string          `json:"wireguard_interface,omitempty"`
	IPsecPeer   string          `json:"ipsec_peer_ip,omitempty"`
}

// Settings is rest/setting (M17): only the gateway's UPnP settings are read;
// every other setting (some hold secrets) is dropped as it arrives.
type Settings = envelope[wireSetting]

type wireSetting struct {
	Key         string `json:"key"`
	UPnPEnabled *bool  `json:"upnp_enabled,omitempty"`
	NATPMP      *bool  `json:"upnp_nat_pmp_enabled,omitempty"`
}

// PortProfiles is rest/portconf (M16): port profiles' VLAN settings.
type PortProfiles = envelope[wirePortProfile]

type wirePortProfile struct {
	ID   string `json:"_id"`
	Name string `json:"name,omitempty" scrub:"label"`
	wireVLANs
}

// Users is rest/user (M16): known clients, online or not; read for DHCP
// reservations (fixed IPs) of clients that aren't connected now.
type Users = envelope[wireUser]

type wireUser struct {
	MAC        string `json:"mac"`
	Name       string `json:"name,omitempty" scrub:"name"`
	Hostname   string `json:"hostname,omitempty" scrub:"host"`
	UseFixedIP bool   `json:"use_fixedip,omitempty"`
	FixedIP    string `json:"fixed_ip,omitempty"`
	NetworkID  string `json:"network_id,omitempty"`
}

// PortForwards is rest/portforward (M16): the gateway's port forwards.
type PortForwards = envelope[wireForward]

type wireForward struct {
	Name          string `json:"name,omitempty" scrub:"label"`
	Enabled       bool   `json:"enabled"`
	DstPort       string `json:"dst_port,omitempty"`
	DestinationIP string `json:"destination_ip,omitempty"` // "any" or an address
	Fwd           string `json:"fwd,omitempty"`            // the internal address
	FwdPort       string `json:"fwd_port,omitempty"`
	Proto         string `json:"proto,omitempty"` // tcp | udp | tcp_udp
	Interface     string `json:"pfwd_interface,omitempty"`
	Src           string `json:"src,omitempty"` // "any" or a source address / range
	SrcLimiting   bool   `json:"src_limiting_enabled,omitempty"`
}

// V2Devices is v2/api/site/<site>/device: device lists grouped by app.
type V2Devices map[string][]wireV2Device

type wireV2Device struct {
	MAC         string `json:"mac"`
	IP          string `json:"ip,omitempty"`
	Name        string `json:"name,omitempty" scrub:"name"`
	Model       string `json:"model,omitempty"`
	ProductLine string `json:"product_line,omitempty"`
	Type        string `json:"type,omitempty"`
	UplinkMAC   string `json:"uplink_mac,omitempty"`
	State       int    `json:"state"`
	IsWired     bool   `json:"is_wired,omitempty"`
}

// rawInt reads a JSON number (or numeric string); false / null / absent → 0.
func rawInt(m json.RawMessage) int {
	s := strings.Trim(string(m), `"`)
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func rawFloat(m json.RawMessage) float64 {
	s := strings.Trim(string(m), `"`)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

// WireType returns a pointer to the wire type for a raw file, or nil if the
// parser doesn't read that file. Used by the fixture scrubber.
func WireType(file string) any {
	switch file {
	case FileSelf:
		return &Self{}
	case FileDevices:
		return &Devices{}
	case FileClients:
		return &Clients{}
	case FileV2:
		return &V2Devices{}
	case FileNetworks:
		return &Networks{}
	case FilePortProfiles:
		return &PortProfiles{}
	case FileUsers:
		return &Users{}
	case FileForwards:
		return &PortForwards{}
	case FileSettings:
		return &Settings{}
	case FileSystem:
		return &System{}
	case FileInfo:
		return &Info{}
	}
	return nil
}

// rawNum reads a JSON number (or numeric string); ok=false when it's absent,
// null, "auto" or not a number.
func rawNum(m json.RawMessage) (float64, bool) {
	s := strings.Trim(string(m), `"`)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}
