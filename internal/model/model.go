// Package model holds the plain structs every package shares (plan §4).
// No DB or HTTP logic lives here.
//
// Collectors fill in Key / DeviceKey: an identifier that is unique within one
// snapshot only. Correlation (internal/correlate) merges records from every
// snapshot and assigns the cross-source ID / DeviceID.
package model

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DeviceKind classifies a device (plan §4).
type DeviceKind string

// Device kinds.
const (
	KindSwitch    DeviceKind = "switch"
	KindRouter    DeviceKind = "router"
	KindAP        DeviceKind = "ap"
	KindServer    DeviceKind = "server"
	KindNAS       DeviceKind = "nas"
	KindUnmanaged DeviceKind = "unmanaged"
	KindClient    DeviceKind = "client"
	KindOther     DeviceKind = "other"
)

// GuestKind is set on virtual devices that run on a host.
type GuestKind string

// Guest kinds.
const (
	GuestVM        GuestKind = "vm"
	GuestLXC       GuestKind = "lxc"
	GuestContainer GuestKind = "container"
	// GuestApp is a package the host's own OS runs (a Synology package: M12, decision 0026).
	GuestApp GuestKind = "app"
)

// Status is a device's reachability as its source reports it.
type Status string

// Statuses.
const (
	StatusUp      Status = "up"
	StatusDown    Status = "down"
	StatusUnknown Status = "unknown"
)

// Why a container has no port to check (Device.PortNote).
const (
	PortNoteHostNetwork = "host_network" // on its host's network; its image names no port that is surely its own
	PortNoteShares      = "shares:"      // + the container whose network it uses ("" = not known)
	PortNoteLoopback    = "loopback"     // published on 127.0.0.1 only
	PortNoteUDP         = "udp"          // UDP only
	PortNoteNone        = "no_ports"     // publishes nothing
	PortNoteCluster     = "cluster"      // an app in a Kubernetes cluster: reached through the cluster's nodes, where its ports are checked
)

// Device is a physical or virtual thing with an identity.
type Device struct {
	ID  string `json:"id,omitempty"` // set by correlate
	Key string `json:"key"`          // unique within one snapshot

	Kind      DeviceKind `json:"kind"`
	Name      string     `json:"name,omitempty"`
	Hostname  string     `json:"hostname,omitempty"`
	Vendor    string     `json:"vendor,omitempty"`
	Model     string     `json:"model,omitempty"`      // human model name, when the source gives one
	ModelCode string     `json:"model_code,omitempty"` // vendor code, e.g. UniFi "USPM24P" (resolved in M4)
	Serial    string     `json:"serial,omitempty"`
	OS        string     `json:"os,omitempty"`
	OSVersion string     `json:"os_version,omitempty"`
	MgmtIP    string     `json:"mgmt_ip,omitempty"`

	// ChassisID is the LLDP chassis ID this device advertises, when known.
	ChassisID string `json:"chassis_id,omitempty"`
	// MACs are device-level MAC addresses (base / bridge / system MAC).
	// Per-port MACs live on Interface.MAC.
	MACs []string `json:"macs,omitempty"`

	// Guests: ParentKey is the host's Key in the same snapshot;
	// correlate resolves it to ParentID.
	ParentKey string    `json:"parent_key,omitempty"`
	ParentID  string    `json:"parent_id,omitempty"`
	GuestKind GuestKind `json:"guest_kind,omitempty"`
	GuestID   string    `json:"guest_id,omitempty"`

	// Attached is a connection that isn't a network one (a printer on USB).
	// AttachedIP is the address of the machine it is plugged into, for
	// correlation only, not stored; correlate sets AttachedID to that machine.
	AttachedIP string `json:"attached_ip,omitempty"`
	AttachedID string `json:"attached_id,omitempty"`

	Status Status `json:"status,omitempty"`

	// Image is the image a container runs ("nginx:1.27") and ImageDigest that
	// image's registry digest ("sha256:…", "" when it has none): M14, kept for
	// the update tracker (M19). Empty for everything else.
	Image       string `json:"image,omitempty"`
	ImageDigest string `json:"image_digest,omitempty"`
	// HomeLabels are a container's homepage.* labels, minus any that carry a
	// credential (M36, decision 0072): suggestions for its Home card. Empty
	// for everything else.
	HomeLabels map[string]string `json:"home_labels,omitempty"`
	// PortNote says why a running container's source names no port of it that
	// could be checked (PortNote…, decision 0125). Empty when it names one,
	// and for everything else.
	PortNote string `json:"port_note,omitempty"`
	// Install is how a guest was put there, when its source says (decision 0183).
	Install *Install `json:"install,omitempty"`

	// Observed is true when the record comes from another device's view of it
	// (a controller's client list), not from the device's own API. Observed
	// records never win field conflicts against self-reported ones.
	Observed bool `json:"observed,omitempty"`

	// MayBeGuest marks a self-reported record of an operating system that runs
	// on bare metal or inside a VM alike (a router OS reporting itself: M13,
	// decision 0028). It may merge with the guest that shares its MAC, which a
	// physical device never does. Correlation only; not stored.
	MayBeGuest bool `json:"may_be_guest,omitempty"`

	// Yields marks a record of the operating system alone (node_exporter,
	// decision 0156): what a source that manages the device says about it (its
	// name, its product) counts first. Correlation only; not stored.
	Yields bool `json:"yields,omitempty"`

	// NameRank says how much an observed record's Name is worth (M15,
	// decision 0030): NameChosen for a name someone gave it on purpose (a
	// controller alias, a DHCP reservation), NameLease for a hostname it
	// announced. Self-reported names always win; among observed records the
	// highest rank wins. Correlation only; not stored.
	NameRank int `json:"name_rank,omitempty"`

	Source  string   `json:"source"`
	Sources []string `json:"sources,omitempty"` // set by correlate: every source that saw it
}

// IsGuest reports whether d runs on a host (VM, LXC, container).
func (d *Device) IsGuest() bool { return d.GuestKind != "" }

// InterfaceKind is the physical or logical type of an interface.
type InterfaceKind string

// Interface kinds.
const (
	IfRJ45     InterfaceKind = "rj45"
	IfSFP      InterfaceKind = "sfp"
	IfSFPPlus  InterfaceKind = "sfp+"
	IfSFP28    InterfaceKind = "sfp28"
	IfQSFP     InterfaceKind = "qsfp"
	IfEthernet InterfaceKind = "ethernet" // physical, medium unknown (e.g. a Linux NIC)
	IfBond     InterfaceKind = "bond"
	IfBridge   InterfaceKind = "bridge"
	IfVLAN     InterfaceKind = "vlan"
	IfVirtual  InterfaceKind = "virtual"
	IfWireless InterfaceKind = "wireless"
)

// IsPhysical reports whether the kind is a port a cable can plug into.
func (k InterfaceKind) IsPhysical() bool {
	switch k {
	case IfRJ45, IfSFP, IfSFPPlus, IfSFP28, IfQSFP, IfEthernet:
		return true
	}
	return false
}

// NASPort associates a confirmed NIC address with a one-based LAN jack.
// Port zero only identifies the device. It never names a switch port.
type NASPort struct {
	MAC  string `json:"mac"`
	Port int    `json:"port"`
}

// Fits checks the assignment against all interfaces reported by DSM. A bond
// may share a member's MAC only when DSM places that jack in that very bond.
// A device-only match makes no claim about which physical jack owns the address.
func (p NASPort) Fits(ifs []Interface) bool {
	if p.Port == 0 {
		return true
	}
	name := "eth" + strconv.Itoa(p.Port-1)
	var parent, shared string
	for _, i := range ifs {
		if i.Name == name || i.PortIndex == p.Port {
			if !i.Kind.IsPhysical() || i.Name != name || i.MAC != "" && i.MAC != p.MAC {
				return false
			}
			parent = i.BondParent
		} else if i.MAC == p.MAC {
			if i.Kind != IfBond || i.Name == "" || shared != "" {
				return false
			}
			shared = i.Name
		}
	}
	return shared == "" || shared == parent
}

// Interface is a port or logical interface on a device.
type Interface struct {
	DeviceKey string `json:"device_key"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate

	// Name is stable within the device and is what links refer to.
	// Empty for MAC-only observations (e.g. a controller's client entry).
	Name string `json:"name,omitempty"`
	// Label is a user-editable description (display only, never evidence).
	Label string `json:"label,omitempty"`
	// Aliases are other names the device uses for this port (ifname, altnames);
	// used to resolve neighbours' port IDs.
	Aliases []string `json:"aliases,omitempty"`

	MAC       string        `json:"mac,omitempty"`
	Kind      InterfaceKind `json:"kind,omitempty"`
	PortIndex int           `json:"port_index,omitempty"` // faceplate position, 1-based
	SpeedMbps int           `json:"speed_mbps,omitempty"`
	OperUp    bool          `json:"oper_up"`
	PoEWatts  float64       `json:"poe_watts,omitempty"`

	NativeVLAN  int   `json:"native_vlan,omitempty"`
	TaggedVLANs []int `json:"tagged_vlans,omitempty"`
	// VLANAll: the port passes every VLAN tag, not only TaggedVLANs (a switch
	// port without VLAN filtering: SwitchOS "disabled"/"optional" with no
	// table entry for a VLAN). M16, decision 0031.
	VLANAll bool `json:"vlan_all,omitempty"`

	// BondParent is the Name of the bond / LAG interface this port belongs to.
	BondParent string `json:"bond_parent,omitempty"`
	// Bridge is the bridge this interface is attached to (host bridge for a guest NIC).
	Bridge string `json:"bridge,omitempty"`
	// LACPPartner is the LACP partner system ID (a MAC) seen on this port.
	LACPPartner     string `json:"lacp_partner,omitempty"`
	LACPPartnerPort int    `json:"lacp_partner_port,omitempty"`

	DOM *DOM `json:"dom,omitempty"`

	Source string `json:"source"`
}

// Display is "Name (Label)" when a label adds information, else Name.
func (i *Interface) Display() string {
	if i.Name == "" {
		if i.MAC != "" {
			return "[" + i.MAC + "]"
		}
		return "?"
	}
	if i.Label != "" && i.Label != i.Name {
		return i.Name + " (" + i.Label + ")"
	}
	return i.Name
}

// DOM is SFP digital optical monitoring. Nil fields are unknown.
type DOM struct {
	TxDBm *float64 `json:"tx_dbm,omitempty"`
	RxDBm *float64 `json:"rx_dbm,omitempty"`
	TempC *float64 `json:"temp_c,omitempty"`
	// Module identification (vendor, part number) when the source gives it.
	Vendor string `json:"vendor,omitempty"`
	Part   string `json:"part,omitempty"`
	Type   string `json:"type,omitempty"`
}

// Traffic is how many bytes a port received and sent: all it counted, as a collector
// reads it, or since an earlier scan (Since). It tells the cables of a bond apart (what
// one end sends, the other receives), and isn't stored.
type Traffic struct {
	DeviceKey string    `json:"device_key"`
	Port      string    `json:"port"`
	In        uint64    `json:"in"`
	Out       uint64    `json:"out"`
	Since     time.Time `json:"since,omitzero"`
}

// Neighbor is "my port X sees chassis/port Y" (LLDP, CDP, MNDP).
type Neighbor struct {
	DeviceKey string `json:"device_key"`
	LocalPort string `json:"local_port"` // Interface.Name on the reporting device
	Protocol  string `json:"protocol"`   // lldp | cdp | mndp

	ChassisID string   `json:"chassis_id,omitempty"` // normalised MAC when it is one
	PortID    string   `json:"port_id,omitempty"`
	PortDesc  string   `json:"port_desc,omitempty"`
	SysName   string   `json:"sys_name,omitempty"`
	MgmtIPs   []string `json:"mgmt_ips,omitempty"`

	Source string `json:"source"`
}

// FDBEntry is "MAC m is behind my port X".
type FDBEntry struct {
	DeviceKey string `json:"device_key"`
	Port      string `json:"port"` // Interface.Name (may be a bond / LAG)
	MAC       string `json:"mac"`
	VLAN      int    `json:"vlan,omitempty"`
	Source    string `json:"source"`
	// NoSuchPort: the source also lists the device's ports, and Port isn't one
	// of them (issue 7). It says nothing about a cable.
	NoSuchPort bool `json:"no_such_port,omitempty"`
}

// Address is an IP address on a device (optionally on one interface).
type Address struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Interface string `json:"interface,omitempty"`
	IP        string `json:"ip"`
	PrefixLen int    `json:"prefix_len,omitempty"`
	VLAN      int    `json:"vlan,omitempty"`
	Source    string `json:"source"`
}

// Service is something listening on a device (M5). A collector's Service is a
// hint ("this guest's notes name port 3000 over http"): the check loop's
// discovery confirms it on the device's addresses before anything is checked.
type Service struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Name      string `json:"name,omitempty"`
	Port      int    `json:"port,omitempty"`
	Protocol  string `json:"protocol,omitempty"` // http | https | tcp
	URL       string `json:"url,omitempty"`
	// Addr is where the port answers when that is neither the device's own address nor its host's: an app of a cluster, on
	// one of the cluster's nodes or its load balancer's address (decision 0143).
	Addr string `json:"addr,omitempty"`
	// Inner is a container's own port when its host publishes it under another number: what a reverse proxy on the same
	// Docker network asks (decision 0169). 0 = the same, or not known.
	Inner  int    `json:"inner,omitempty"`
	Source string `json:"source"`
}

// HealthKind is what a health item describes (M7).
type HealthKind string

// Health kinds.
const (
	HealthDisk    HealthKind = "disk"
	HealthPool    HealthKind = "pool"    // ZFS pool (TrueNAS, Proxmox)
	HealthStorage HealthKind = "storage" // a Proxmox storage (dir, NFS, LVM-thin, zfspool…)
	// HealthFilesystem is a guest's or a plain Linux host's own disk, seen from inside (decisions 0091, 0156): Name is where
	// it is mounted.
	HealthFilesystem HealthKind = "filesystem"
	HealthBackup     HealthKind = "backup"  // a backup job's results
	HealthCert       HealthKind = "cert"    // a TLS certificate a proxy serves for a domain (M11)
	HealthGateway    HealthKind = "gateway" // a router's WAN gateway: up, down, losing packets (M13)
	// HealthVPN is a router's VPN tunnel (decision 0040): degraded when it's down, or (from its traffic
	// counters, in diff) up with nothing coming back.
	HealthVPN HealthKind = "vpn"
	// HealthContainer is a container's own health check (Docker HEALTHCHECK: M14).
	HealthContainer HealthKind = "container"
	// HealthDNS is a DNS / DHCP server's own state (M15): ad blocking turned
	// off, a DHCP daemon that doesn't answer its control API.
	HealthDNS HealthKind = "dns"
	// Power (M21, decision 0036). HealthUPS is a UPS's output: ok on mains,
	// degraded on battery (Detail "state" = "on_battery"; diff raises
	// ups_on_battery / ups_on_mains for it). HealthBattery is its battery:
	// degraded when low (ups_low_battery / ups_battery_ok), warning when it
	// needs replacing or failed its self-test. HealthSensor is a server's
	// temperature or fan (Redfish), HealthPSU one of its power supplies.
	HealthUPS     HealthKind = "ups"
	HealthBattery HealthKind = "battery"
	HealthSensor  HealthKind = "sensor"
	HealthPSU     HealthKind = "psu"
	// HealthRestart is whether a system waits for a restart to finish its
	// updates (decision 0156).
	HealthRestart HealthKind = "restart"
	// HealthVPNKey is a machine's key in a private network: when it runs out,
	// the machine has to sign in again (decision 0178). Name: the machine, or
	// VPNKeyOwn.
	HealthVPNKey HealthKind = "vpn_key"
	// HealthPrinter is a printer's queue, errors and supplies, as its print
	// server says them. Name: always "printer".
	HealthPrinter HealthKind = "printer"
)

// VPNKeyOwn names the API key Rackward itself reads a private network with.
const VPNKeyOwn = "Rackward's API key"

// HealthStatus grades a health item. Order matters: worse is higher.
type HealthStatus string

// Health statuses.
const (
	HealthUnknown  HealthStatus = "unknown" // the source gave no verdict
	HealthOK       HealthStatus = "ok"
	HealthWarning  HealthStatus = "warning"  // works, needs a look (nearly full, worn, scrub overdue)
	HealthDegraded HealthStatus = "degraded" // broken or at risk now (pool degraded, SMART failed, backup failed)
)

// Rank orders statuses: unknown 0, ok 1, warning 2, degraded 3.
func (s HealthStatus) Rank() int {
	switch s {
	case HealthOK:
		return 1
	case HealthWarning:
		return 2
	case HealthDegraded:
		return 3
	}
	return 0
}

// Worse returns the worse of two statuses.
func (s HealthStatus) Worse(o HealthStatus) HealthStatus {
	if o.Rank() > s.Rank() {
		return o
	}
	return s
}

// Health is a disk / pool / storage / backup state (M7). The collector sets
// Status and Reasons from the source's own verdict (pool DEGRADED, SMART
// FAILED, last backup failed) and reports the facts; internal/health grades
// the facts against the configured thresholds and may raise Status.
type Health struct {
	DeviceKey string       `json:"device_key,omitempty"`
	DeviceID  string       `json:"device_id,omitempty"` // set by correlate
	Kind      HealthKind   `json:"kind"`
	Name      string       `json:"name"` // unique per device and kind: "sda", "tank", "local", a job ID
	Status    HealthStatus `json:"status"`
	// Reasons say why Status isn't ok, one short phrase each.
	Reasons []string `json:"reasons,omitempty"`

	// Facts graded by internal/health (nil / zero = not reported).
	UsedPct     *float64   `json:"used_pct,omitempty"`      // storage, pool
	LifeLeftPct *float64   `json:"life_left_pct,omitempty"` // SSD endurance left (100 = new)
	TempC       *float64   `json:"temp_c,omitempty"`
	LastScrub   *time.Time `json:"last_scrub,omitempty"`   // pool: last finished scrub
	LastSuccess *time.Time `json:"last_success,omitempty"` // backup: end of the last successful run
	NotBefore   *time.Time `json:"not_before,omitempty"`   // cert: valid from
	NotAfter    *time.Time `json:"not_after,omitempty"`    // cert: expires

	// Full is when it will be full (decision 0133), set by diff from the
	// stored days; nil = not growing, or not known yet.
	Full *Forecast `json:"full,omitempty"`

	// Detail is display-only: model, size, error counters, SMART attributes…
	Detail map[string]any `json:"detail,omitempty"`
	Source string         `json:"source"`

	// Partial: the source read this item, but not all it is judged by (a disk's SMART values). Not stored: diff keeps
	// the last warning then, so it isn't sent again once the rest is read.
	Partial bool `json:"-"`

	// Yields: when another source reports the same item (a Proxmox host's own
	// disk list), that one counts (decision 0156).
	Yields bool `json:"yields,omitempty"`
}

// Key identifies a health item on its device: "<kind>/<name>".
func (h *Health) Key() string { return string(h.Kind) + "/" + h.Name }

// Route is a name a reverse proxy or tunnel answers for, and where it sends
// the requests (M11, decision 0025). Collectors report what the proxy's own
// configuration says; correlate sets DeviceID (the proxy's device, if known).
type Route struct {
	DeviceKey string `json:"device_key,omitempty"` // the proxy's device in the snapshot ("" for a tunnel)
	DeviceID  string `json:"device_id,omitempty"`  // set by correlate
	Proxy     string `json:"proxy"`                // caddy | npm | traefik | cloudflare | kubernetes | gateway:… | pangolin
	Name      string `json:"name,omitempty"`       // the proxy's name for it (Traefik router, tunnel name, Pangolin site)
	Host      string `json:"host"`                 // the domain, lower case ("*.example.com" for a wildcard)
	Path      string `json:"path,omitempty"`       // a path prefix, "" = all
	Backend   string `json:"backend"`              // where requests go: "http://10.0.0.5:3000"; "10.0.0.5:3000" when the source doesn't say what it speaks
	TLS       bool   `json:"tls"`                  // the proxy serves this name over HTTPS
	Enabled   bool   `json:"enabled"`
	Source    string `json:"source"` // collector instance name

	// Login is what a visitor must get past before the app behind it answers (decision 0158): "" = the source doesn't say,
	// LoginNone, or words that fit "asks for …": "a Pangolin sign-in or a PIN".
	Login string `json:"login,omitempty"`
	// Port and Protocol (tcp | udp) are a public port without a name; Host is then empty.
	Port     int    `json:"port,omitempty"`
	Protocol string `json:"protocol,omitempty"`
}

// ProxyKubernetes is the Proxy of a cluster's own names.
const ProxyKubernetes = "kubernetes"

// ProxyGateway begins the Proxy of a cluster's name that a Gateway answers (decision 0192); the Gateways follow, as
// "gateway:network/external,network/internal".
const ProxyGateway = "gateway:"

// OfCluster reports a cluster's own name, from an Ingress, a Knative domain or a Gateway.
func (r *Route) OfCluster() bool {
	return r.Proxy == ProxyKubernetes || strings.HasPrefix(r.Proxy, ProxyGateway)
}

// LoginNone is a Route's Login when its proxy lets everyone through.
const LoginNone = "none"

// Public is what the internet asks for: the name with its path, or "tcp 2222".
func (r *Route) Public() string {
	if r.Host == "" && r.Port > 0 {
		return r.Protocol + " " + strconv.Itoa(r.Port)
	}
	return r.Host + r.Path
}

// Key identifies a route within its source.
func (r *Route) Key() string { return r.Public() + "|" + r.Backend }

// Tunnel reports a route whose public side isn't on this network (Cloudflare Tunnel, Pangolin): the internet reaches it without a
// port forward, and its certificate isn't served here.
func (r *Route) Tunnel() bool { return r.Proxy == "cloudflare" || r.Proxy == "pangolin" }

// ParseBackend is a route's backend as a URL. One without a scheme has only a host and a port.
func ParseBackend(backend string) (*url.URL, error) {
	if !strings.Contains(backend, "://") {
		backend = "//" + backend
	}
	return url.Parse(backend)
}

// Network roles (M13).
const (
	RoleLAN   = "lan"
	RoleWAN   = "wan"
	RoleVPN   = "vpn"
	RoleOther = "other"
)

// RouterInfo is what one router reports about the networks it runs (M13,
// decision 0028). A source that answered replaces its RouterInfo; one that
// failed keeps the last one (like routes).
type RouterInfo struct {
	DeviceKey string `json:"device_key,omitempty"` // the router in the snapshot
	DeviceID  string `json:"device_id,omitempty"`  // set by correlate
	Kind      string `json:"kind"`                 // openwrt | opnsense | pfsense
	Source    string `json:"source"`               // collector instance name

	Networks []Network `json:"networks"`
	Leases   []Lease   `json:"leases"`
	Forwards []Forward `json:"forwards"`
	Peers    []VPNPeer `json:"peers"`
	// VPNServers are the VPN servers it runs (M17): what the internet can
	// connect to. UPnP is its UPnP / NAT-PMP state and the ports devices
	// opened with it; nil = not read (not installed, or the source can't say).
	VPNServers []VPNServer `json:"vpn_servers,omitempty"`
	UPnP       *UPnP       `json:"upnp,omitempty"`
	// Missing lists the parts the router didn't answer for (no permission,
	// not installed): "forwards", "vpn: wireguard". Shown, never guessed.
	Missing []string `json:"missing,omitempty"`
}

// Network is an IP network a router serves or reaches its uplink through
// (M13, decision 0028): a LAN, a VLAN, the WAN, as the router's own
// configuration and status say.
type Network struct {
	Name      string `json:"name"`                // the router's name for it: "lan", "LAN", "opt1 (IoT)"
	Interface string `json:"interface,omitempty"` // the OS device: "br-lan", "eth0.20", "igb0_vlan20"
	Role      string `json:"role"`                // lan | wan | vpn | other
	VLAN      int    `json:"vlan,omitempty"`      // 802.1Q tag, 0 = untagged
	Parent    string `json:"parent,omitempty"`    // the port a VLAN rides on
	Address   string `json:"address,omitempty"`   // the router's own address in it
	CIDR      string `json:"cidr,omitempty"`      // "10.0.20.0/24"
	Gateway   string `json:"gateway,omitempty"`   // wan: the upstream gateway
	Up        bool   `json:"up"`
	DHCPStart string `json:"dhcp_start,omitempty"` // the router's DHCP pool, when it serves one
	DHCPEnd   string `json:"dhcp_end,omitempty"`
}

// Key identifies a network within its source.
func (n *Network) Key() string { return n.Name + "|" + n.Interface }

// Lease is a DHCP lease the router handed out (M13).
type Lease struct {
	Network  string     `json:"network,omitempty"` // Network.Name or the interface it's on
	IP       string     `json:"ip"`
	MAC      string     `json:"mac,omitempty"`
	Hostname string     `json:"hostname,omitempty"`
	Expires  *time.Time `json:"expires,omitempty"` // nil: never (or unknown)
	Static   bool       `json:"static,omitempty"`  // a reservation
}

// Key identifies a lease within its source.
func (l *Lease) Key() string { return l.IP + "|" + l.MAC }

// Forward is a port forward (destination NAT) on a router (M13).
type Forward struct {
	Name      string `json:"name,omitempty"`      // the rule's description
	Interface string `json:"interface,omitempty"` // where it listens: "wan"
	Protocol  string `json:"protocol"`            // tcp | udp | tcp/udp | any
	ExtPort   string `json:"ext_port"`            // "443", "8000-8010"
	ExtIP     string `json:"ext_ip,omitempty"`    // a destination address it's limited to
	FromNet   string `json:"from_net,omitempty"`  // who may use it ("" = anyone)
	IntIP     string `json:"int_ip"`              // where it sends: "10.0.50.12"
	IntPort   string `json:"int_port,omitempty"`  // "" = the same port
	Enabled   bool   `json:"enabled"`
}

// Key identifies a forward within its source.
func (f *Forward) Key() string {
	return f.Interface + "|" + f.Protocol + "|" + f.ExtIP + "|" + f.ExtPort + "|" + f.IntIP + "|" + f.IntPort
}

// VPNPeer is a VPN tunnel's peer or session on a router (M13): a WireGuard
// peer, an OpenVPN client, an IPsec tunnel.
type VPNPeer struct {
	Kind      string   `json:"kind"`                // wireguard | openvpn | ipsec
	Tunnel    string   `json:"tunnel"`              // the router's interface / server: "wg0"
	Name      string   `json:"name,omitempty"`      // the peer's description
	ID        string   `json:"id"`                  // stable within the tunnel: a public key, a common name
	Endpoint  string   `json:"endpoint,omitempty"`  // where it connects from: "203.0.113.9:51820"
	Addresses []string `json:"addresses,omitempty"` // its tunnel address(es) / allowed IPs
	Connected bool     `json:"connected"`
	// StateUnknown: the router lists the peer's configuration only, not whether
	// it's connected (pfSense's WireGuard, OpenWrt without luci-proto-wireguard).
	StateUnknown bool       `json:"state_unknown,omitempty"`
	LastSeen     *time.Time `json:"last_seen,omitempty"` // last handshake / connect time
	RxBytes      int64      `json:"rx_bytes,omitempty"`
	TxBytes      int64      `json:"tx_bytes,omitempty"`
}

// Key identifies a peer within its source.
func (p *VPNPeer) Key() string { return p.Kind + "|" + p.Tunnel + "|" + p.ID }

// VPNServer is a VPN a router accepts connections to (M17, decision 0032).
type VPNServer struct {
	Kind      string `json:"kind"`                // wireguard | openvpn | ipsec | l2tp
	Name      string `json:"name"`                // the router's name for it
	Interface string `json:"interface,omitempty"` // where it listens ("wan")
	Protocol  string `json:"protocol,omitempty"`  // udp | tcp
	Port      string `json:"port,omitempty"`      // "51820"; "" = not known
	Peer      string `json:"peer,omitempty"`      // a site-to-site tunnel: the one remote address it accepts
	Enabled   bool   `json:"enabled"`
}

// Key identifies a VPN server within its source.
func (v *VPNServer) Key() string { return v.Kind + "|" + v.Name }

// UPnP is a router's UPnP IGD / NAT-PMP service (M17): whether it's on, and
// the port mappings devices opened through it.
type UPnP struct {
	Enabled  bool          `json:"enabled"`
	Mappings []UPnPMapping `json:"mappings"`
	// MappingsUnknown: UPnP is on but the source can't list what it opened
	// (UniFi has no endpoint for it).
	MappingsUnknown bool `json:"mappings_unknown,omitempty"`
}

// UPnPMapping is a port a device on the LAN opened by itself.
type UPnPMapping struct {
	Protocol    string     `json:"protocol"` // tcp | udp
	ExtPort     string     `json:"ext_port"`
	IntIP       string     `json:"int_ip"`
	IntPort     string     `json:"int_port,omitempty"`
	Description string     `json:"description,omitempty"`
	Expires     *time.Time `json:"expires,omitempty"`
}

// Key identifies a mapping within its source.
func (m *UPnPMapping) Key() string {
	return m.Protocol + "|" + m.ExtPort + "|" + m.IntIP + "|" + m.IntPort
}

// Name ranks (Device.NameRank, NameHint.Rank): M15, decision 0030.
const (
	NameLease  = 1 // a hostname the device announced (DHCP, mDNS), as a lease or a controller shows it
	NameChosen = 2 // a name someone gave it on purpose: a controller alias, a local DNS record, a DHCP reservation
)

// NameHint names a device another source found (M15, decision 0030): a DNS
// record, a DHCP lease or reservation. It never makes a device of its own and
// never merges two: correlate gives it to the device with that MAC (else the
// one device with that address) when it ranks above the name it has.
type NameHint struct {
	MAC    string `json:"mac,omitempty"`
	IP     string `json:"ip,omitempty"`
	Name   string `json:"name"`
	Rank   int    `json:"rank"`
	Source string `json:"source"`
}

// DNSServer is what a DNS and/or DHCP server reports (M15, decision 0030):
// its local records, upstreams, blocking state, DHCP pools, leases and
// reservations. A source that answered replaces its DNSServer; one that
// failed keeps the last one (like RouterInfo).
type DNSServer struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Kind      string `json:"kind"`                // pihole | adguard | technitium | telltaledns | kea
	Source    string `json:"source"`
	Version   string `json:"version,omitempty"`

	DNS       bool        `json:"dns"` // serves DNS (Kea doesn't)
	Records   []DNSRecord `json:"records"`
	Upstreams []string    `json:"upstreams"`
	// Blocking: "on", "off" or "" (not a blocking resolver, or not read).
	Blocking      string     `json:"blocking,omitempty"`
	BlockingUntil *time.Time `json:"blocking_until,omitempty"` // off only until then

	DHCP   bool       `json:"dhcp"` // serves DHCP
	Pools  []DHCPPool `json:"pools"`
	Leases []Lease    `json:"leases"` // active leases and reservations (Static)

	Missing []string `json:"missing,omitempty"`
}

// DNSRecord is a local record the server answers for itself.
type DNSRecord struct {
	Name    string `json:"name"`
	Type    string `json:"type"`  // A | AAAA | CNAME
	Value   string `json:"value"` // an address, or the CNAME's target
	Enabled bool   `json:"enabled"`
}

// Key identifies a record within its source.
func (r *DNSRecord) Key() string { return r.Type + "|" + r.Name + "|" + r.Value }

// DHCPPool is a range a DHCP server hands out.
type DHCPPool struct {
	Name    string `json:"name,omitempty"`   // a scope / subnet name or ID
	Subnet  string `json:"subnet,omitempty"` // "10.0.0.0/24"
	Start   string `json:"start"`
	End     string `json:"end"`
	Gateway string `json:"gateway,omitempty"`
}

// SourceManual is the Source of devices, interfaces and links the user added
// by hand (M8). Discovery never changes or removes them.
const SourceManual = "manual"

// SourceNASPort marks a discovered device's interface identified by the
// user's confirmation. Unlike a manual device's ports it is rebuilt each cycle.
const SourceNASPort = "nas-port"

// LinkSource is where a link's evidence came from (plan §6).
type LinkSource string

// Link sources.
const (
	LinkLLDP   LinkSource = "lldp"
	LinkLACP   LinkSource = "lacp"
	LinkFDB    LinkSource = "fdb"
	LinkManual LinkSource = "manual"
)

// Link confidence values (plan §4, §6).
const (
	ConfLLDPBoth = 100
	ConfLLDPOne  = 80
	ConfLACP     = 60
	ConfFDB      = 50
	ConfManual   = 100
)

// Endpoint is one end of a link. Interface is empty when the port is unknown
// (e.g. an FDB link to a host whose NIC names nobody reports).
type Endpoint struct {
	DeviceID  string `json:"device_id"`
	Interface string `json:"interface,omitempty"`
	// Bond is the bond / LAG this end's port belongs to, if any.
	Bond string `json:"bond,omitempty"`
}

// Link is one cable between two devices.
type Link struct {
	A          Endpoint   `json:"a"`
	B          Endpoint   `json:"b"`
	Source     LinkSource `json:"source"`
	Confidence int        `json:"confidence"`
	// Evidence explains the decision in one line per signal.
	Evidence []string `json:"evidence,omitempty"`
	// Sources are the collectors whose data this link depends on (both ends'
	// devices). If one of them fails, the link is not counted as missing.
	Sources []string `json:"sources,omitempty"`
	// SpeedMbps is an optional user-specified speed on a manual link (0 = infer from ports).
	SpeedMbps int `json:"speed_mbps,omitempty"`
}
