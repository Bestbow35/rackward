package mikrotik

import (
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Wire types for RouterOS v7 REST. RouterOS returns every value as a string.
// Only fields the parser reads are listed (the fixture scrubber re-encodes
// captures through these).

// Identity is /system/identity.
type Identity struct {
	Name string `json:"name" scrub:"name"`
}

// Resource is /system/resource.
type Resource struct {
	BoardName string `json:"board-name,omitempty"`
	Version   string `json:"version,omitempty"`
	Platform  string `json:"platform,omitempty"`
	// What it uses now (decision 0156). Uptime is "3w2d1h5m10s".
	CPULoad  string `json:"cpu-load,omitempty"`
	CPUCount string `json:"cpu-count,omitempty"`
	FreeMem  string `json:"free-memory,omitempty"`
	TotalMem string `json:"total-memory,omitempty"`
	Uptime   string `json:"uptime,omitempty"`
}

// usage is what the device uses now, nothing for what it doesn't say.
func (r *Resource) usage(key string) model.Usage {
	u := model.Usage{DeviceKey: key, Source: Kind, UptimeS: uptime(r.Uptime)}
	if f, err := strconv.ParseFloat(r.CPULoad, 64); err == nil {
		u.CPUPct = &f
	}
	u.CPUs, _ = strconv.Atoi(r.CPUCount)
	total, _ := strconv.ParseInt(r.TotalMem, 10, 64)
	if free, err := strconv.ParseInt(r.FreeMem, 10, 64); err == nil && total > 0 && free <= total {
		used := total - free
		u.MemUsed, u.MemTotal = &used, total
	}
	return u
}

// uptime reads RouterOS's "3w2d1h5m10s" as seconds; 0 when it isn't one.
func uptime(s string) float64 {
	unit := map[byte]float64{'w': 7 * 86400, 'd': 86400, 'h': 3600, 'm': 60, 's': 1}
	sum, n := 0.0, 0.0
	for i := range len(s) {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			n = n*10 + float64(c-'0')
		case unit[c] > 0:
			sum, n = sum+n*unit[c], 0
		default:
			return 0
		}
	}
	return sum
}

// Routerboard is /system/routerboard.
type Routerboard struct {
	Routerboard string `json:"routerboard,omitempty"`
	Model       string `json:"model,omitempty"`
	Serial      string `json:"serial-number,omitempty" scrub:"serial"`
	// RouterBOOT (M19): what runs, and what the installed RouterOS carries.
	CurrentFirmware string `json:"current-firmware,omitempty"`
	UpgradeFirmware string `json:"upgrade-firmware,omitempty"`
}

// PackageUpdate is /system/package/update: RouterOS's own last update
// check (latest-version is there only after one ran). M19.
type PackageUpdate struct {
	Channel   string `json:"channel,omitempty"`
	Installed string `json:"installed-version,omitempty"`
	Latest    string `json:"latest-version,omitempty"`
	Status    string `json:"status,omitempty"`
}

// Iface is one /interface row.
type Iface struct {
	ID          string `json:".id,omitempty"`
	Name        string `json:"name"`
	DefaultName string `json:"default-name,omitempty"`
	Type        string `json:"type,omitempty"`
	MAC         string `json:"mac-address,omitempty"`
	Running     string `json:"running,omitempty"`
	Disabled    string `json:"disabled,omitempty"`
	Comment     string `json:"comment,omitempty" scrub:"label"`
}

// Bond is one /interface/bonding row.
type Bond struct {
	Name   string `json:"name"`
	Slaves string `json:"slaves,omitempty"`
	Mode   string `json:"mode,omitempty"`
	MAC    string `json:"mac-address,omitempty"`
}

// BridgeHost is one /interface/bridge/host row (the MAC table).
type BridgeHost struct {
	MAC         string `json:"mac-address"`
	Interface   string `json:"interface,omitempty"`
	OnInterface string `json:"on-interface,omitempty"`
	Bridge      string `json:"bridge,omitempty"`
	VID         string `json:"vid,omitempty"`
	Local       string `json:"local,omitempty"`
	Disabled    string `json:"disabled,omitempty"`
	Invalid     string `json:"invalid,omitempty"`
}

// Bridge is one /interface/bridge row (M16): whether it filters VLANs.
type Bridge struct {
	Name          string `json:"name"`
	VLANFiltering string `json:"vlan-filtering,omitempty"`
	PVID          string `json:"pvid,omitempty"`
}

// BridgePort is one /interface/bridge/port row (M16): a port's untagged VLAN.
type BridgePort struct {
	Interface  string `json:"interface"`
	Bridge     string `json:"bridge,omitempty"`
	PVID       string `json:"pvid,omitempty"`
	FrameTypes string `json:"frame-types,omitempty"` // admit-all | admit-only-vlan-tagged | admit-only-untagged-and-priority-tagged
	Disabled   string `json:"disabled,omitempty"`
}

// BridgeVLAN is one /interface/bridge/vlan row (M16): which ports carry
// which VLANs tagged. current-tagged includes dynamically added ports.
type BridgeVLAN struct {
	Bridge          string `json:"bridge,omitempty"`
	VLANIDs         string `json:"vlan-ids"` // "10", "10,20", "100-110"
	Tagged          string `json:"tagged,omitempty"`
	Untagged        string `json:"untagged,omitempty"`
	CurrentTagged   string `json:"current-tagged,omitempty"`
	CurrentUntagged string `json:"current-untagged,omitempty"`
	Disabled        string `json:"disabled,omitempty"`
}

// Neighbor is one /ip/neighbor row (LLDP, CDP, MNDP).
type Neighbor struct {
	Interface     string `json:"interface"`
	MAC           string `json:"mac-address,omitempty"`
	Identity      string `json:"identity,omitempty" scrub:"name"`
	InterfaceName string `json:"interface-name,omitempty"`
	Address       string `json:"address,omitempty"`
	Address4      string `json:"address4,omitempty"`
	DiscoveredBy  string `json:"discovered-by,omitempty"`
	Board         string `json:"board,omitempty"`
	Platform      string `json:"platform,omitempty"`
}

// Address is one /ip/address row.
type Address struct {
	Address   string `json:"address"`
	Interface string `json:"interface,omitempty"`
	Disabled  string `json:"disabled,omitempty"`
	Invalid   string `json:"invalid,omitempty"`
}

// ARP is one /ip/arp row: a host the router talks to (or a static entry).
type ARP struct {
	Address   string `json:"address,omitempty"`
	MAC       string `json:"mac-address,omitempty"`
	Interface string `json:"interface,omitempty"`
	Status    string `json:"status,omitempty"` // reachable, stale, delay, probe, permanent, failed, incomplete
	Complete  string `json:"complete,omitempty"`
	DHCP      string `json:"dhcp,omitempty"` // put there by the DHCP server for a lease
	Dynamic   string `json:"dynamic,omitempty"`
	Published string `json:"published,omitempty"` // proxy ARP: the router answers for this address
	Disabled  string `json:"disabled,omitempty"`
	Invalid   string `json:"invalid,omitempty"`
}

// MonitorSlave is one row of POST /interface/bonding/monitor-slaves once.
type MonitorSlave struct {
	Interface         string `json:"interface"`
	Active            string `json:"active,omitempty"`
	PartnerSysID      string `json:"partner-sys-id,omitempty"`
	PartnerPortNumber string `json:"partner-port-number,omitempty"`
	PartnerKey        string `json:"partner-key,omitempty"`
}

// WireType returns a pointer to the wire type for a raw file, or nil if the
// parser doesn't read that file. Used by the fixture scrubber.
func WireType(file string) any {
	switch file {
	case "system/identity.json":
		return &Identity{}
	case "system/resource.json":
		return &Resource{}
	case "system/routerboard.json":
		return &Routerboard{}
	case "interface.json":
		return &[]Iface{}
	case "interface/bonding.json":
		return &[]Bond{}
	case "interface/bridge/host.json":
		return &[]BridgeHost{}
	case "interface/bridge.json":
		return &[]Bridge{}
	case "interface/bridge/port.json":
		return &[]BridgePort{}
	case "interface/bridge/vlan.json":
		return &[]BridgeVLAN{}
	case "ip/neighbor.json":
		return &[]Neighbor{}
	case "ip/arp.json":
		return &[]ARP{}
	case "ip/address.json":
		return &[]Address{}
	}
	if v := wifiWire(file); v != nil {
		return v
	}
	if strings.HasPrefix(file, "interface/bonding/monitor-slaves/") {
		return &[]MonitorSlave{}
	}
	return nil
}
