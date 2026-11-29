package router

// OPNsenseWireType returns the type an OPNsense raw file is decoded into
// (Fetch and the fixture scrubber re-encode through it), or nil.
func OPNsenseWireType(file string) any {
	switch file {
	case OpnSystem:
		return &opnSystem{}
	case OpnIfaces:
		return &[]opnIface{}
	case OpnVLANs:
		return &opnRows[opnVLAN]{}
	case OpnGateways:
		return &opnGateways{}
	case OpnARP:
		return &[]opnARP{}
	case OpnLeases:
		return &opnRows[opnLease]{}
	case OpnForwards:
		return &opnRows[opnForward]{}
	case OpnWireGuard:
		return &opnRows[opnWGRow]{}
	case OpnOpenVPN:
		return &opnRows[opnOVPNRow]{}
	}
	return nil
}

type opnSystem struct {
	Name     string   `json:"name" scrub:"host"` // "fw.example.lan"
	Versions []string `json:"versions"`          // "OPNsense 25.7.4-amd64", the kernel, OpenSSL
}

// opnRows is a search answer.
type opnRows[T any] struct {
	Rows []T `json:"rows"`
}

type opnIface struct {
	Identifier  string `json:"identifier"` // "wan", "lan", "opt1"; "" = not assigned
	Description string `json:"description,omitempty" scrub:"label"`
	Device      string `json:"device"` // "igb0", "vlan01", "wg0"
	Status      string `json:"status,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
	MAC         string `json:"macaddr,omitempty"`
	Addr4       string `json:"addr4,omitempty"` // "10.0.0.1/24"
	IPv4        []struct {
		IPAddr string `json:"ipaddr"` // "10.0.0.1/24"
	} `json:"ipv4,omitempty"`
	VLANTag  flexInt  `json:"vlan_tag,omitempty"`
	Gateways []string `json:"gateways,omitempty"`
}

type opnVLAN struct {
	VLANIf string  `json:"vlanif"` // "vlan01"
	If     string  `json:"if"`     // its parent: "igb1"
	Tag    flexInt `json:"tag"`
	Descr  string  `json:"descr,omitempty" scrub:"label"`
}

type opnGateways struct {
	Items []struct {
		Name    string `json:"name" scrub:"label"`
		Address string `json:"address,omitempty"` // "~" when none
		Status  string `json:"status"`            // none (= online) | down | loss | delay | delay+loss | force_down
		Loss    string `json:"loss,omitempty"`    // "0.0 %" | "~"
		Delay   string `json:"delay,omitempty"`   // "1.2 ms" | "~"
		Monitor string `json:"monitor,omitempty"`
	} `json:"items"`
}

type opnARP struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Intf     string `json:"intf,omitempty"`
	Hostname string `json:"hostname,omitempty" scrub:"name"`
	Expired  bool   `json:"expired,omitempty"`
}

// opnLease takes the union of the dnsmasq, Kea and ISC lease rows.
type opnLease struct {
	Address   string   `json:"address"`
	HWAddr    string   `json:"hwaddr,omitempty"` // dnsmasq, Kea
	MAC       string   `json:"mac,omitempty"`    // ISC
	Hostname  string   `json:"hostname,omitempty" scrub:"name"`
	Expire    flexInt  `json:"expire,omitempty"` // dnsmasq / Kea: Unix time
	Ends      string   `json:"ends,omitempty"`   // ISC: "2026/11/25 10:00:00" (UTC)
	IfDescr   string   `json:"if_descr,omitempty" scrub:"label"`
	LeaseType string   `json:"lease_type,omitempty"` // dynamic | static
	Type      string   `json:"type,omitempty"`       // ISC: dynamic | static
	Reserved  []string `json:"is_reserved,omitempty"`
}

type opnForward struct {
	Interface string `json:"interface,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
	SrcNet    string `json:"source.network,omitempty"`
	DstNet    string `json:"destination.network,omitempty"`
	DstPort   string `json:"destination.port,omitempty"`
	Target    string `json:"target,omitempty"`
	LocalPort string `json:"local-port,omitempty"`
	Descr     string `json:"descr,omitempty" scrub:"label"`
	Disabled  string `json:"disabled,omitempty"` // "0" | "1"
}

type opnWGRow struct {
	Type       string  `json:"type"` // interface | peer
	If         string  `json:"if,omitempty"`
	IfName     string  `json:"ifname,omitempty"`
	Name       string  `json:"name,omitempty" scrub:"label"`
	PublicKey  string  `json:"public-key,omitempty" scrub:"serial"`
	Endpoint   string  `json:"endpoint,omitempty"`
	AllowedIPs strList `json:"allowed-ips,omitempty"`
	Handshake  flexInt `json:"latest-handshake,omitempty"`
	Rx         flexInt `json:"transfer-rx,omitempty"`
	Tx         flexInt `json:"transfer-tx,omitempty"`
}

type opnOVPNRow struct {
	ID             string  `json:"id,omitempty"`
	Description    string  `json:"description,omitempty" scrub:"label"`
	CommonName     string  `json:"common_name,omitempty" scrub:"name"`
	RealAddress    string  `json:"real_address,omitempty"`
	VirtualAddress string  `json:"virtual_address,omitempty"`
	ConnectedSince string  `json:"connected_since,omitempty"`
	BytesRx        flexInt `json:"bytes_received,omitempty"`
	BytesTx        flexInt `json:"bytes_sent,omitempty"`
}

// PfSenseWireType returns the type a pfSense raw file is decoded into, or nil.
func PfSenseWireType(file string) any {
	switch file {
	case PfVersion:
		return &pfOne[pfVersion]{}
	case PfHostname:
		return &pfOne[pfHostname]{}
	case PfIfaces:
		return &pfList[pfIface]{}
	case PfVLANs:
		return &pfList[pfVLAN]{}
	case PfGateways:
		return &pfList[pfGateway]{}
	case PfARP:
		return &pfList[pfARP]{}
	case PfLeases:
		return &pfList[pfLease]{}
	case PfForwards:
		return &pfList[pfForward]{}
	case PfWireGuard:
		return &pfList[pfWGPeer]{}
	case PfOpenVPN:
		return &pfList[pfOVPNServer]{}
	}
	return nil
}

// pfList / pfOne are the REST API's envelope ({code, status, message, data}).
type pfList[T any] struct {
	Data []T `json:"data"`
}

type pfOne[T any] struct {
	Data T `json:"data"`
}

type pfVersion struct {
	Version string `json:"version"` // "2.7.2-RELEASE"
	Base    string `json:"base,omitempty"`
	Patch   string `json:"patch,omitempty"`
}

type pfHostname struct {
	Hostname string `json:"hostname" scrub:"host"`
}

type pfIface struct {
	Name    string `json:"name"` // wan | lan | opt1
	Descr   string `json:"descr,omitempty" scrub:"label"`
	HWIf    string `json:"hwif,omitempty"` // igb0, igb1.20
	MAC     string `json:"macaddr,omitempty"`
	Enable  *bool  `json:"enable,omitempty"`
	Status  string `json:"status,omitempty"` // up | down | no carrier
	IPAddr  string `json:"ipaddr,omitempty"`
	Subnet  string `json:"subnet,omitempty"` // bits: "24"
	Gateway string `json:"gateway,omitempty"`
	Media   string `json:"media,omitempty"` // "1000baseT <full-duplex>"
}

type pfVLAN struct {
	If     string  `json:"if"`
	Tag    flexInt `json:"tag"`
	VLANIf string  `json:"vlanif"`
	Descr  string  `json:"descr,omitempty" scrub:"label"`
}

type pfGateway struct {
	Name      string   `json:"name" scrub:"label"`
	SrcIP     string   `json:"srcip,omitempty"`
	MonitorIP string   `json:"monitorip,omitempty"`
	Delay     *float64 `json:"delay,omitempty"`
	Loss      *float64 `json:"loss,omitempty"`
	Status    string   `json:"status"` // online | down | loss | delay | highloss | highdelay | none
	Substatus string   `json:"substatus,omitempty"`
}

type pfARP struct {
	Hostname  string `json:"hostname,omitempty" scrub:"name"`
	IPAddress string `json:"ip_address"`
	MAC       string `json:"mac_address"`
	Interface string `json:"interface,omitempty"`
	Expires   string `json:"expires,omitempty"`
}

type pfLease struct {
	IP           string `json:"ip"`
	MAC          string `json:"mac,omitempty"`
	Hostname     string `json:"hostname,omitempty" scrub:"name"`
	If           string `json:"if,omitempty"`
	Ends         string `json:"ends,omitempty"`          // "2026/11/25 10:00:00" (UTC); "" for static
	ActiveStatus string `json:"active_status,omitempty"` // active | expired | static
}

type pfForward struct {
	Interface       string `json:"interface,omitempty"`
	Protocol        string `json:"protocol,omitempty"`
	Source          string `json:"source,omitempty"`
	Destination     string `json:"destination,omitempty"`
	DestinationPort string `json:"destination_port,omitempty"`
	Target          string `json:"target,omitempty"`
	LocalPort       string `json:"local_port,omitempty"`
	Disabled        bool   `json:"disabled,omitempty"`
	Descr           string `json:"descr,omitempty" scrub:"label"`
}

type pfWGPeer struct {
	Enabled    bool   `json:"enabled"`
	Tun        string `json:"tun"`
	Endpoint   string `json:"endpoint,omitempty"`
	Port       string `json:"port,omitempty"`
	Descr      string `json:"descr,omitempty" scrub:"label"`
	PublicKey  string `json:"publickey" scrub:"serial"`
	AllowedIPs []struct {
		Address string `json:"address"`
		Mask    int    `json:"mask"`
	} `json:"allowedips,omitempty"`
}

type pfOVPNServer struct {
	Name  string  `json:"name,omitempty" scrub:"label"`
	VPNID flexInt `json:"vpnid,omitempty"`
	Conns []struct {
		CommonName  string  `json:"common_name" scrub:"name"`
		RealAddress string  `json:"real_address,omitempty"`
		VirtualAddr string  `json:"virtual_addr,omitempty"`
		ConnectTime string  `json:"connect_time,omitempty"`
		BytesRecv   flexInt `json:"bytes_recv,omitempty"`
		BytesSent   flexInt `json:"bytes_sent,omitempty"`
	} `json:"conns,omitempty"`
}
