package omada

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Wire types: only the fields the parser reads. Fetch re-encodes every answer
// through them, so what else the controller sends (VPN keys, portal logins,
// Wi-Fi settings) is never kept, not even in a recording. `scrub` tags mark
// identifying strings that the fixture scrubber replaces.

// answer is what every call returns; a refusal is HTTP 200 with an errorCode.
type answer struct {
	ErrorCode int             `json:"errorCode"`
	Msg       string          `json:"msg"`
	Result    json.RawMessage `json:"result"`
}

// page is the result of a call that answers in pages.
type page struct {
	TotalRows int               `json:"totalRows"`
	Data      []json.RawMessage `json:"data"`
}

// Info is /api/info, the one call that needs no login.
type Info struct {
	Version  string `json:"controllerVer"`
	OmadacID string `json:"omadacId" scrub:"serial"`
}

// Site is one of the controller's sites. A recording holds only the one read.
type Site struct {
	ID      string `json:"siteId" scrub:"serial"`
	Name    string `json:"name" scrub:"name"`
	Primary bool   `json:"primary,omitempty"`
}

// Device is one switch, access point or gateway the site has.
type Device struct {
	MAC          string   `json:"mac"`
	Name         string   `json:"name,omitempty" scrub:"name"`
	Type         string   `json:"type"` // ap | gateway | switch | olt
	Model        string   `json:"model,omitempty"`
	ModelName    string   `json:"modelName,omitempty"`
	ModelVersion string   `json:"modelVersion,omitempty"`
	Serial       string   `json:"sn,omitempty" scrub:"serial"`
	Firmware     string   `json:"firmwareVersion,omitempty"`
	IP           string   `json:"ip,omitempty"`
	IPv6         []string `json:"ipv6List,omitempty"`
	Status       *int     `json:"status,omitempty"` // 0 disconnected, 1 connected, 2 pending, 3 heartbeat missed, 4 isolated
	CPU          *float64 `json:"cpuUtil,omitempty"`
	Mem          *float64 `json:"memUtil,omitempty"`
	Uptime       string   `json:"uptime,omitempty"` // "3 days 00:44:09"
	UplinkMAC    string   `json:"uplinkDeviceMac,omitempty"`
	UplinkPort   text     `json:"uplinkDevicePort,omitempty"`
}

// SwitchPort is one port of one of the site's switches.
type SwitchPort struct {
	SwitchMAC  string    `json:"switchMac"`
	Port       int       `json:"port"`
	Standard   *stdPort  `json:"standardPort,omitempty"`
	Name       string    `json:"portName,omitempty" scrub:"label"`
	Type       int       `json:"type,omitempty"` // 1 copper, 2 combo, 3 SFP
	Disabled   bool      `json:"disable,omitempty"`
	Status     *portStat `json:"portStatus,omitempty"`
	LAG        *lag      `json:"lagSetting,omitempty"`
	NativeID   string    `json:"nativeNetworkId,omitempty" scrub:"serial"`
	NativeVLAN int       `json:"nativeBridgeVlan,omitempty"`
	Tags       *int      `json:"networkTagsSetting,omitempty"` // 0 every network, 1 none, 2 those chosen
	ProfileID  string    `json:"profileId,omitempty" scrub:"serial"`
	Override   bool      `json:"profileOverrideEnable,omitempty"`
}

type stdPort struct {
	Unit int `json:"unit"`
	Slot int `json:"slot"`
	Port int `json:"port"`
}

type portStat struct {
	Link     int      `json:"linkStatus"` // 1 = up
	Speed    int      `json:"linkSpeed,omitempty"`
	PoE      bool     `json:"poe,omitempty"`
	PoEPower *float64 `json:"poePower,omitempty"`
}

type lag struct {
	ID    int `json:"id,omitempty"`
	LagID int `json:"lagId,omitempty"` // its older name
}

func (l *lag) num() int {
	if l == nil {
		return 0
	}
	if l.ID > 0 {
		return l.ID
	}
	return l.LagID
}

// Neighbor is one line of a switch's LLDP table.
type Neighbor struct {
	Port     int    `json:"portId"`
	Standard string `json:"standardPort,omitempty"`
	ID       string `json:"deviceId,omitempty" scrub:"name"`
	PeerPort string `json:"neighborPortId,omitempty" scrub:"label"`
	Name     string `json:"systemName,omitempty" scrub:"name"`
}

// Client is one device the site sees.
type Client struct {
	MAC      string `json:"mac"`
	Name     string `json:"name,omitempty" scrub:"name"`
	HostName string `json:"hostName,omitempty" scrub:"host"`
	System   string `json:"systemName,omitempty" scrub:"host"`
	Vendor   string `json:"vendor,omitempty"`
	IP       string `json:"ip,omitempty"`
	Active   *bool  `json:"active,omitempty"`
	Wireless bool   `json:"wireless"`
	// ConnectedTo: ap | switch | gateway.
	ConnectedTo string `json:"connectDevType,omitempty"`
	SwitchMAC   string `json:"switchMac,omitempty"`
	GatewayMAC  string `json:"gatewayMac,omitempty"`
	Port        int    `json:"port,omitempty"`
	Standard    string `json:"standardPort,omitempty"`
	LAG         int    `json:"lagId,omitempty"`
	VLAN        int    `json:"vid,omitempty"`
	APMAC       string `json:"apMac,omitempty"`
	Radio       *int   `json:"radioId,omitempty"` // 0 = 2.4 GHz, 1 and 2 = 5 GHz, 3 = 6 GHz
	Channel     int    `json:"channel,omitempty"`
	RSSI        int    `json:"rssi,omitempty"`
	SNR         *int   `json:"snr,omitempty"`
	TxRate      int64  `json:"txRate,omitempty"` // kbit/s
	RxRate      int64  `json:"rxRate,omitempty"`
}

// Topology is how the controller says its devices are cabled: a tree, each
// device with its uplink and the devices below it.
type Topology struct {
	Nodes []Node `json:"topologyArray"`
}

// Node is one device of the tree.
type Node struct {
	MAC          string    `json:"mac,omitempty"`
	Type         string    `json:"type,omitempty"`
	Disconnected bool      `json:"disconnected,omitempty"`
	Wired        *wired    `json:"wiredUpInfo,omitempty"`
	Wireless     *wireless `json:"wirelessUpInfo,omitempty"`
	Below        []Node    `json:"successors,omitempty"`
}

type wired struct {
	Port   *topoPort `json:"port,omitempty"`       // on this device
	Uplink *topoPort `json:"upLinkPort,omitempty"` // on the device above it
}

type topoPort struct {
	Port     text   `json:"port,omitempty"`
	Name     string `json:"name,omitempty" scrub:"label"`
	LAG      text   `json:"lagId,omitempty"`
	Standard string `json:"standardPort,omitempty"`
}

type wireless struct {
	Channel int  `json:"channel,omitempty"`
	Radio   *int `json:"meshRadioId,omitempty"`
	RSSI    int  `json:"rssi,omitempty"`
	Tx      int  `json:"tx,omitempty"` // Mbit/s
	Rx      int  `json:"rx,omitempty"`
}

// Network is one LAN network (a VLAN) of the site.
type Network struct {
	ID       string     `json:"id" scrub:"serial"`
	Name     string     `json:"name" scrub:"name"`
	Primary  bool       `json:"primary,omitempty"`
	Purpose  int        `json:"purpose"` // 0 a VLAN only, 1 an interface with a subnet
	VLAN     int        `json:"vlan,omitempty"`
	VLANType int        `json:"vlanType,omitempty"` // 1: many VLANs, in VLANs
	VLANs    string     `json:"vlans,omitempty"`    // "200,300-310"
	Subnet   string     `json:"gatewaySubnet,omitempty"`
	DHCP     *dhcp      `json:"dhcpSettings,omitempty"`
	Server   *dhcpOnSwi `json:"dhcpServer,omitempty"`
}

type dhcp struct {
	Enabled bool        `json:"enable"`
	Pools   []dhcpRange `json:"ipRangePool,omitempty"`
}

type dhcpRange struct {
	Start string `json:"ipaddrStart"`
	End   string `json:"ipaddrEnd"`
}

// dhcpOnSwi is a network whose DHCP server is a switch.
type dhcpOnSwi struct {
	Gateway string `json:"gateway,omitempty"`
	Netmask string `json:"netmask,omitempty"`
	Ranges  []struct {
		Start string `json:"startIp"`
		End   string `json:"endIp"`
	} `json:"range,omitempty"`
}

// Profile is a switch port profile: which networks a port with it carries.
type Profile struct {
	ID       string   `json:"id" scrub:"serial"`
	NativeID string   `json:"nativeNetworkId,omitempty" scrub:"serial"`
	TagIDs   []string `json:"tagNetworkIds,omitempty" scrub:"serial"`
}

// Forward is a port forward of the gateway.
type Forward struct {
	Name     string   `json:"name,omitempty" scrub:"name"`
	Enabled  bool     `json:"status"`
	Protocol int      `json:"protocol"` // 0 all, 1 TCP, 2 UDP
	ExtPort  string   `json:"externalPort,omitempty"`
	IntIP    string   `json:"forwardIp,omitempty"`
	IntPort  string   `json:"forwardPort,omitempty"`
	DMZ      bool     `json:"dMZ,omitempty"`
	From     int      `json:"from,omitempty"` // 1: only Limited
	Limited  []string `json:"limitedAddresses,omitempty"`
	WANIPs   []struct {
		IP string `json:"ip"`
	} `json:"wanIps,omitempty"`
}

// VPN is a VPN server or a tunnel to another site.
type VPN struct {
	Name    string `json:"name" scrub:"name"`
	Enabled bool   `json:"status"`
	Type    int    `json:"vpnType"` // 0 L2TP, 1 PPTP, 2 IPsec, 3 OpenVPN, 4 WireGuard, 5 SSL VPN
}

// WireGuard is a WireGuard interface of the gateway, without its keys.
type WireGuard struct {
	Name    string `json:"name" scrub:"name"`
	Enabled bool   `json:"status"`
	Port    int    `json:"listenPort,omitempty"`
	LocalIP string `json:"localIp,omitempty"`
}

// UPnP is the gateway's UPnP setting.
type UPnP struct {
	Enabled bool `json:"enable"`
}

// GatewayPort is a port of the gateway with its state.
type GatewayPort struct {
	Port     int      `json:"port"`
	Name     string   `json:"name,omitempty" scrub:"label"`
	Label    string   `json:"portDesc,omitempty" scrub:"label"`
	MAC      string   `json:"mac,omitempty"`
	Mode     int      `json:"mode"`                   // 0 WAN, 1 LAN
	Physical int      `json:"physicalType,omitempty"` // 0 copper, 1 SFP, 2 SFP+
	Status   int      `json:"status"`                 // 1 = connected
	Internet int      `json:"internetState,omitempty"`
	Speed    int      `json:"speed,omitempty"`
	PoE      bool     `json:"poe,omitempty"`
	PoEPower *float64 `json:"poePower,omitempty"`
	IP       string   `json:"ip,omitempty"`
	IPv4     *struct {
		IP      string `json:"ip,omitempty"`
		Netmask string `json:"netmask,omitempty"`
		Gateway string `json:"gateway,omitempty"`
	} `json:"wanPortIpv4Config,omitempty"`
}

// Lease is one line of the gateway's DHCP list.
type Lease struct {
	IP      string `json:"ipAddress"`
	MAC     string `json:"macAddress"`
	Name    string `json:"name,omitempty" scrub:"host"`
	Network string `json:"netName,omitempty" scrub:"name"`
	Static  int    `json:"status"` // 1 = a reservation
}

// Radios are the radios of one access point as they run now.
type Radios struct {
	W2G  *radio `json:"wp2g,omitempty"`
	W5G  *radio `json:"wp5g,omitempty"`
	W5G1 *radio `json:"wp5g1,omitempty"`
	W5G2 *radio `json:"wp5g2,omitempty"`
	W6G  *radio `json:"wp6g,omitempty"`
}

type radio struct {
	Channel text     `json:"actualChannel,omitempty"` // "36" or "36 / 5180MHz"
	Width   text     `json:"bandWidth,omitempty"`     // "80MHz"
	Power   *float64 `json:"txPower,omitempty"`       // dBm
	Tx      *float64 `json:"txUtil,omitempty"`
	Rx      *float64 `json:"rxUtil,omitempty"`
	Other   *float64 `json:"interUtil,omitempty"`
	Busy    *float64 `json:"busyUtil,omitempty"`
}

// text is a value one controller version sends as a string and another as a number.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*t = text(s)
		return nil
	}
	*t = text(strings.Trim(string(b), `"`))
	return nil
}

// num is the leading number of a text ("36 / 5180MHz" is 36), 0 without one.
func (t text) num() int {
	s := strings.TrimSpace(string(t))
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	v, _ := strconv.Atoi(s[:n])
	return v
}

// WireType returns the type a raw file is kept in, nil for one the parser doesn't read.
func WireType(file string) any {
	switch file {
	case FileInfo:
		return &Info{}
	case FileSite:
		return &Site{}
	case FileDevices:
		return &[]Device{}
	case FilePorts:
		return &[]SwitchPort{}
	case FileClients:
		return &[]Client{}
	case FileTopology:
		return &Topology{}
	case FileNetworks:
		return &[]Network{}
	case FileProfiles:
		return &[]Profile{}
	case FileForwards:
		return &[]Forward{}
	case FileVPNServers, FileVPNSites:
		return &[]VPN{}
	case FileWireGuard:
		return &[]WireGuard{}
	case FileUPnP:
		return &UPnP{}
	case FileWAN:
		return &[]GatewayPort{}
	case FileLeases:
		return &[]Lease{}
	}
	switch {
	case strings.HasPrefix(file, dirLLDP):
		return &[]Neighbor{}
	case strings.HasPrefix(file, dirRadios):
		return &Radios{}
	}
	return nil
}
