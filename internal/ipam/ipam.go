// Package ipam builds the IP address and VLAN view of the stored inventory
// (M16, decision 0031): subnets from routers, DHCP servers and interface
// addresses; every address in them with its device, source and use; free
// ranges; addresses outside every subnet; open IP conflicts; and the VLAN
// matrix (switch ports × VLANs) with each VLAN's devices. What someone wrote
// down about an address (decision 0199) is laid next to it.
//
// It is pure: it reads a diff.State, the address records and the time, and writes nothing. Open IP
// conflicts themselves are found by internal/diff (they are events).
package ipam

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Uses of an address.
const (
	UseGateway  = "gateway"  // the router's own address in the subnet
	UseReserved = "reserved" // a DHCP reservation (a static lease)
	UseDynamic  = "dynamic"  // a DHCP lease
	UsePool     = "pool"     // inside a DHCP pool, no lease known (most likely DHCP; maybe a static address in the pool)
	UseStatic   = "static"   // outside every DHCP pool, no lease: set on the device
	UsePlanned  = "planned"  // written down for later, and not seen on the network
)

// How a record compares with what is on its address now.
const (
	MatchExpected  = "expected"  // the device or MAC that was written down
	MatchDifferent = "different" // another one
)

// Why an address is worth a look: its record and the network disagree (decision 0206).
const (
	CheckDifferent = "different" // another device is there than the one that was written down
	CheckPlanned   = "planned"   // written down for later, and in use
	CheckMoved     = "moved"     // its device left it for another address
	CheckDeleted   = "deleted"   // its device isn't in the inventory any more
	CheckUnseen    = "unseen"    // its device hasn't been seen for UnseenAfter
)

// UnseenAfter is how long a recorded device can be away before its address is worth a look.
const UnseenAfter = 30 * 24 * time.Hour

// MaxFreeScan is the largest IPv4 subnet (in addresses) whose free ranges are
// listed: a /16.
const MaxFreeScan = 1 << 16

// Report is the IPAM page.
type Report struct {
	Subnets   []Subnet   `json:"subnets"`
	Outside   []IP       `json:"outside"` // addresses in no known subnet: of present devices, and recorded ones
	Conflicts []Conflict `json:"conflicts"`
	VLANs     []VLAN     `json:"vlans"`
	Switches  []Switch   `json:"switches"` // the VLAN matrix's rows, per device
	// Have counts the sources behind the page, so it can say what's missing.
	Have Have `json:"have"`
}

// Have counts sources that feed the page.
type Have struct {
	Routers   int `json:"routers"`    // router sources (networks, leases)
	DHCP      int `json:"dhcp"`       // DNS / DHCP servers with DHCP
	PortVLANs int `json:"port_vlans"` // switches reporting port VLANs
}

// Subnet is one IP network.
type Subnet struct {
	CIDR string `json:"cidr"`
	Name string `json:"name,omitempty"`
	// Named: someone gave it Name here. Reported is then what its sources call it, if anything.
	Named    bool   `json:"named,omitempty"`
	Reported string `json:"reported,omitempty"`

	Role string `json:"role"` // lan | wan | vpn | other | "" (seen on interfaces only)
	VLAN int    `json:"vlan,omitempty"`
	// VLANByHand: VLAN is what someone said (decision 0208); VLANFound is what
	// the sources report, when that differs.
	VLANByHand bool   `json:"vlan_by_hand,omitempty"`
	VLANFound  int    `json:"vlan_found,omitempty"`
	Gateway    string `json:"gateway,omitempty"`
	// Self is a router's own address in a WAN subnet (the ISP's network:
	// neither its size nor its free addresses are ours to list).
	Self    string   `json:"self,omitempty"`
	Sources []string `json:"sources"`         // "router gw-01", "dhcp pihole", "interfaces"
	Also    []string `json:"also,omitempty"`  // other routers' names for it: "openwrt: wan"
	Pools   []Range  `json:"pools,omitempty"` // DHCP pools
	IPv6    bool     `json:"ipv6,omitempty"`

	Size     int64   `json:"size"`              // usable host addresses (IPv4; 0 for IPv6)
	Used     int     `json:"used"`              // addresses in use now (a present device, an active lease, or a record that says so)
	Planned  int     `json:"planned,omitempty"` // recorded for later and not in use now
	Counts   Counts  `json:"counts"`
	IPs      []IP    `json:"ips"`
	Free     []Range `json:"free"`                // IPv4 subnets up to MaxFreeScan
	NextFree string  `json:"next_free,omitempty"` // first free address outside the DHCP pools
	FreeAll  int64   `json:"free_all"`            // free addresses (IPv4)
	Scanned  bool    `json:"scanned"`             // Free / NextFree were computed
}

// Counts are a subnet's addresses in use, by use.
type Counts struct {
	Gateway  int `json:"gateway"`
	Reserved int `json:"reserved"`
	Dynamic  int `json:"dynamic"`
	Pool     int `json:"pool"`
	Static   int `json:"static"`
}

// Range is an inclusive address range.
type Range struct {
	Start  string `json:"start"`
	End    string `json:"end"`
	Count  int64  `json:"count"`
	InPool bool   `json:"in_pool,omitempty"` // free addresses inside a DHCP pool (the server hands them out)
	Source string `json:"source,omitempty"`  // pools: which server
}

// IP is one address and what holds it.
type IP struct {
	IP       string      `json:"ip"`
	Use      string      `json:"use"`
	Active   bool        `json:"active"` // a present device carries it, or its lease is current
	Devices  []DeviceRef `json:"devices"`
	Lease    *Lease      `json:"lease,omitempty"`
	Sources  []string    `json:"sources"`
	LastSeen *time.Time  `json:"last_seen,omitempty"` // the latest of its devices' last sightings
	Conflict bool        `json:"conflict,omitempty"`  // an open IP conflict
	Record   *Record     `json:"record,omitempty"`    // what someone wrote down about it
}

// Record is what someone wrote down about an address, next to what was found
// there. Everything but its name and status can be left out (Report.Trim).
type Record struct {
	ID          int64      `json:"id,omitempty"`
	Name        string     `json:"name,omitempty"`
	Status      string     `json:"status"` // in_use | planned
	Description string     `json:"description,omitempty"`
	Contact     string     `json:"contact,omitempty"` // who to ask about it
	DeviceID    string     `json:"device_id,omitempty"`
	DeviceName  string     `json:"device_name,omitempty"` // its name now; the last known one when the device was deleted
	DeviceGone  bool       `json:"device_gone,omitempty"` // the device isn't in the inventory any more
	Interface   string     `json:"interface,omitempty"`
	MAC         string     `json:"mac,omitempty"`
	Virtual     bool       `json:"virtual,omitempty"` // moves between devices: no conflict, no mismatch
	Seen        bool       `json:"seen,omitempty"`    // something is on the address now; not one that was only added by hand
	Match       string     `json:"match,omitempty"`   // expected | different; "" = nothing seen, or nothing to compare
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
	UpdatedBy   string     `json:"updated_by,omitempty"`
	Check       *Check     `json:"check,omitempty"` // it and the network disagree
}

// Check is where a record and the network disagree: one reason per address.
type Check struct {
	Kind  string     `json:"kind"`            // different | planned | moved | deleted | unseen
	IP    string     `json:"ip,omitempty"`    // moved: where the device is now
	Since *time.Time `json:"since,omitempty"` // moved: when it left; unseen: when it was last seen
}

// Trim leaves only each record's name and status: what programs may read.
func (r *Report) Trim() {
	trim := func(ips []IP) {
		for i := range ips {
			if x := ips[i].Record; x != nil {
				ips[i].Record = &Record{Name: x.Name, Status: x.Status}
			}
		}
	}
	for i := range r.Subnets {
		trim(r.Subnets[i].IPs)
	}
	trim(r.Outside)
}

// DeviceRef is a device holding an address.
type DeviceRef struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Interface string    `json:"interface,omitempty"`
	Present   bool      `json:"present"`
	Status    string    `json:"status,omitempty"`
	LastSeen  time.Time `json:"last_seen"`
	FromLease bool      `json:"from_lease,omitempty"` // known only through its lease's MAC
}

// Lease is the DHCP lease or reservation for an address.
type Lease struct {
	MAC      string     `json:"mac,omitempty"`
	Hostname string     `json:"hostname,omitempty"`
	Static   bool       `json:"static,omitempty"`
	Expires  *time.Time `json:"expires,omitempty"`
	Expired  bool       `json:"expired,omitempty"`
	Source   string     `json:"source"`
}

// Conflict is an open IP conflict.
type Conflict struct {
	IP       string      `json:"ip"`
	Devices  []DeviceRef `json:"devices"`
	Since    time.Time   `json:"since"`
	LastSeen time.Time   `json:"last_seen"`
	Fading   bool        `json:"fading,omitempty"` // not seen this cycle; cleared after gone_after_cycles
}

// VLAN is one 802.1Q VLAN.
type VLAN struct {
	ID      int         `json:"id"`
	Name    string      `json:"name,omitempty"`
	Subnets []string    `json:"subnets,omitempty"`
	Ports   int         `json:"ports"` // switch ports carrying it (untagged or tagged)
	Devices []DeviceRef `json:"devices"`
	// Found: a source reports this VLAN. Without it, it is listed only because
	// someone put a subnet on it (decision 0208).
	Found bool `json:"found,omitempty"`
}

// Switch is one device's ports in the VLAN matrix.
type Switch struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Ports []Port `json:"ports"`
}

// Port is one row of the VLAN matrix.
type Port struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	Index    int    `json:"index,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Up       bool   `json:"up"`
	Bond     string `json:"bond,omitempty"` // the LAG it's a member of
	Native   int    `json:"native,omitempty"`
	Tagged   []int  `json:"tagged,omitempty"`
	All      bool   `json:"all,omitempty"`       // passes every VLAN tag
	PeerID   string `json:"peer_id,omitempty"`   // the device at the other end of its cable
	PeerName string `json:"peer_name,omitempty"` //
	PeerPort string `json:"peer_port,omitempty"`
}

type holder struct {
	dev    *diff.Device
	iface  string
	source string
}

type leaseAt struct {
	model.Lease
	source string
}

// Build makes the report from what was found and what was written down: the
// address records, and the names given to subnets by their CIDR.
func Build(st *diff.State, records []store.IPRecord, names map[string]string, now time.Time) *Report {
	b := newBuilder(st, now)
	for i := range records {
		if a, err := netip.ParseAddr(records[i].IP); err == nil {
			b.recs[a.Unmap()] = &records[i]
		}
	}
	b.subnets()
	for _, s := range b.nets {
		if name := names[s.CIDR]; name != "" {
			s.Name, s.Named, s.Reported = name, true, s.Name
		}
	}
	b.vlansByHand()
	b.addresses()
	b.vlans()
	return b.r
}

type builder struct {
	st   *diff.State
	now  time.Time
	r    *Report
	devs map[string]*diff.Device
	ifs  map[string]*model.Interface // device/name
	nets map[netip.Prefix]*Subnet
	recs map[netip.Addr]*store.IPRecord
}

func newBuilder(st *diff.State, now time.Time) *builder {
	b := &builder{st: st, now: now, r: &Report{Subnets: []Subnet{}, Outside: []IP{}, Conflicts: []Conflict{}, VLANs: []VLAN{},
		Switches: []Switch{}}, devs: map[string]*diff.Device{}, ifs: map[string]*model.Interface{},
		nets: map[netip.Prefix]*Subnet{}, recs: map[netip.Addr]*store.IPRecord{}}
	for i := range st.Devices {
		b.devs[st.Devices[i].ID] = &st.Devices[i]
	}
	for i := range st.Interfaces {
		x := &st.Interfaces[i]
		if x.Name != "" {
			b.ifs[x.DeviceID+"/"+x.Name] = x
		}
	}
	return b
}

func (b *builder) ref(id, iface string) DeviceRef {
	d := b.devs[id]
	if d == nil {
		return DeviceRef{ID: id, Name: id, Interface: iface}
	}
	return DeviceRef{ID: id, Name: Name(d), Kind: string(d.Kind), Interface: iface, Present: d.Present,
		Status: string(d.Status), LastSeen: d.LastSeen}
}

// Name is how a device is shown.
func Name(d *diff.Device) string {
	for _, n := range []string{d.Name, d.Hostname, d.MgmtIP} {
		if n != "" {
			return n
		}
	}
	return d.ID
}

// --- subnets ---

var roleRank = map[string]int{model.RoleLAN: 4, model.RoleVPN: 3, model.RoleOther: 2, model.RoleWAN: 1, "": 0}

func (b *builder) subnet(p netip.Prefix) *Subnet {
	p = p.Masked()
	s := b.nets[p]
	if s == nil {
		s = &Subnet{CIDR: p.String(), Sources: []string{}, IPs: []IP{}, Free: []Range{}, IPv6: p.Addr().Is6()}
		b.nets[p] = s
	}
	return s
}

func addSource(list []string, s string) []string {
	if !slices.Contains(list, s) {
		list = append(list, s)
	}
	return list
}

// usablePrefix: a prefix worth listing as a subnet.
func usablePrefix(p netip.Prefix) bool {
	if !p.IsValid() || !model.CountableIP(p.Addr(), "") {
		return false
	}
	if p.Addr().Is4() {
		return p.Bits() >= 8 && p.Bits() <= 30
	}
	return p.Bits() >= 48 && p.Bits() <= 64
}

func (b *builder) subnets() {
	for _, ri := range b.st.Routers {
		b.r.Have.Routers++
		src := "router " + ri.Source
		for _, n := range ri.Networks {
			p, err := netip.ParsePrefix(n.CIDR)
			if err != nil || !usablePrefix(p) {
				continue
			}
			s := b.subnet(p)
			s.Sources = addSource(s.Sources, src)
			if roleRank[n.Role] > roleRank[s.Role] {
				if s.Name != "" {
					s.Also = addSource(s.Also, s.Name)
				}
				s.Name, s.Role = n.Name, n.Role
				if n.VLAN > 0 {
					s.VLAN = n.VLAN
				}
				if n.Address != "" && n.Role != model.RoleWAN {
					s.Gateway = n.Address
				}
			} else {
				s.Also = addSource(s.Also, ri.Source+": "+n.Name)
			}
			if s.VLAN == 0 && n.VLAN > 0 && n.Role != model.RoleWAN {
				s.VLAN = n.VLAN
			}
			if s.Gateway == "" && n.Address != "" && n.Role != model.RoleWAN {
				s.Gateway = n.Address
			}
			if n.Role == model.RoleWAN && s.Self == "" {
				s.Self = n.Address
			}
			if n.DHCPStart != "" && n.DHCPEnd != "" {
				s.Pools = addPool(s.Pools, Range{Start: n.DHCPStart, End: n.DHCPEnd, Source: ri.Source})
			}
		}
	}
	for _, x := range b.st.DNS {
		if x.DHCP {
			b.r.Have.DHCP++
		}
		for _, pl := range x.Pools {
			start, err := netip.ParseAddr(pl.Start)
			if err != nil {
				continue
			}
			var s *Subnet
			if p, err := netip.ParsePrefix(pl.Subnet); err == nil && usablePrefix(p) {
				s = b.subnet(p)
			} else if s = b.containing(start); s == nil {
				continue
			}
			s.Sources = addSource(s.Sources, "dhcp "+x.Source)
			if s.Name == "" && pl.Name != "" {
				s.Name = pl.Name
			}
			if s.Gateway == "" && pl.Gateway != "" {
				s.Gateway = pl.Gateway
			}
			s.Pools = addPool(s.Pools, Range{Start: pl.Start, End: pl.End, Source: x.Source})
		}
	}
	for _, a := range b.st.Addresses {
		ip, err := netip.ParseAddr(a.IP)
		if err != nil || a.PrefixLen == 0 || !model.CountableIP(ip, a.Interface) {
			continue
		}
		p := netip.PrefixFrom(ip.Unmap(), a.PrefixLen)
		if !usablePrefix(p) {
			continue
		}
		s := b.subnet(p)
		s.Sources = addSource(s.Sources, "interfaces")
		if s.VLAN == 0 {
			s.VLAN = b.vlanOf(&a)
		}
	}
}

// vlansByHand puts the VLAN someone said over what the sources report.
func (b *builder) vlansByHand() {
	for p, s := range b.nets {
		if v := b.st.SubnetVLANs[p.String()]; v > 0 {
			if s.VLAN != v {
				s.VLANFound = s.VLAN
			}
			s.VLAN, s.VLANByHand = v, true
		}
	}
}

// virtual: someone said this address moves between devices.
func (b *builder) virtual(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && b.recs[a] != nil && b.recs[a].Virtual
}

// vlanOf is the VLAN an address is on: its own, or its VLAN interface's.
func (b *builder) vlanOf(a *model.Address) int {
	if a.VLAN > 0 {
		return a.VLAN
	}
	if x := b.ifs[a.DeviceID+"/"+a.Interface]; x != nil && x.Kind == model.IfVLAN && x.NativeVLAN > 0 {
		return x.NativeVLAN
	}
	return 0
}

func addPool(list []Range, r Range) []Range {
	for _, x := range list {
		if x.Start == r.Start && x.End == r.End {
			return list
		}
	}
	return append(list, r)
}

// containing is the most specific known subnet holding ip.
func (b *builder) containing(ip netip.Addr) *Subnet {
	var best *Subnet
	bits := -1
	for p, s := range b.nets {
		if p.Contains(ip) && p.Bits() > bits {
			best, bits = s, p.Bits()
		}
	}
	return best
}

// --- addresses ---

func (b *builder) addresses() {
	holders := map[netip.Addr][]holder{}
	add := func(id, ip, iface, source string) {
		a, err := netip.ParseAddr(ip)
		d := b.devs[id]
		if err != nil || d == nil || !model.CountableIP(a, iface) {
			return
		}
		a = a.Unmap()
		for i, h := range holders[a] {
			if h.dev.ID == id {
				if h.iface == "" {
					holders[a][i].iface = iface
				}
				return
			}
		}
		holders[a] = append(holders[a], holder{dev: d, iface: iface, source: source})
	}
	for _, a := range b.st.Addresses {
		add(a.DeviceID, a.IP, a.Interface, a.Source)
	}
	for i := range b.st.Devices {
		d := &b.st.Devices[i]
		add(d.ID, d.MgmtIP, "", d.Source)
	}
	// A router's own address in each of its networks (its devices report
	// only some: UniFi gives the gateway's LAN address alone).
	for _, ri := range b.st.Routers {
		for _, n := range ri.Networks {
			if ri.DeviceID != "" && n.Address != "" && n.Role != model.RoleWAN {
				add(ri.DeviceID, n.Address, n.Interface, ri.Source)
			}
		}
	}

	leases := map[netip.Addr][]leaseAt{}
	addLease := func(l model.Lease, src string) {
		a, err := netip.ParseAddr(l.IP)
		if err != nil || !model.CountableIP(a, "") {
			return
		}
		leases[a.Unmap()] = append(leases[a.Unmap()], leaseAt{l, src})
	}
	for _, ri := range b.st.Routers {
		for _, l := range ri.Leases {
			addLease(l, ri.Source)
		}
	}
	for _, x := range b.st.DNS {
		for _, l := range x.Leases {
			addLease(l, x.Source)
		}
	}

	byMAC, macsOf := map[string]string{}, map[string][]string{}
	for i := range b.st.Devices {
		for _, m := range b.st.Devices[i].MACs {
			macsOf[b.st.Devices[i].ID] = append(macsOf[b.st.Devices[i].ID], m)
			if byMAC[m] == "" {
				byMAC[m] = b.st.Devices[i].ID
			}
		}
	}
	for _, x := range b.st.Interfaces {
		if x.MAC != "" {
			macsOf[x.DeviceID] = append(macsOf[x.DeviceID], x.MAC)
		}
		if x.MAC != "" && byMAC[x.MAC] == "" {
			byMAC[x.MAC] = x.DeviceID
		}
	}
	conflict := map[string]bool{}
	for _, c := range b.st.Conflicts {
		conflict[c.IP] = true
	}

	all := map[netip.Addr]bool{}
	for a := range holders {
		all[a] = true
	}
	for a := range leases {
		all[a] = true
	}
	for a := range b.recs {
		all[a] = true
	}
	order := make([]netip.Addr, 0, len(all))
	for a := range all {
		order = append(order, a)
	}
	slices.SortFunc(order, func(x, y netip.Addr) int { return x.Compare(y) })

	for _, a := range order {
		row := IP{IP: a.String(), Devices: []DeviceRef{}, Sources: []string{}, Conflict: conflict[a.String()] && !b.virtual(a.String())}
		for _, h := range holders[a] {
			row.Devices = append(row.Devices, b.ref(h.dev.ID, h.iface))
			row.Sources = addSource(row.Sources, h.source)
			if h.dev.Present && h.dev.Status != model.StatusDown {
				row.Active = true
			}
			if t := h.dev.LastSeen; !t.IsZero() && (row.LastSeen == nil || t.After(*row.LastSeen)) {
				row.LastSeen = &t
			}
		}
		if l := pickLease(leases[a]); l != nil {
			row.Lease = &Lease{MAC: l.MAC, Hostname: l.Hostname, Static: l.Static, Expires: l.Expires, Source: l.source}
			row.Lease.Expired = l.Expires != nil && l.Expires.Before(b.now)
			row.Sources = addSource(row.Sources, l.source)
			if !row.Lease.Expired {
				row.Active = true
			}
			if len(row.Devices) == 0 {
				if id := byMAC[model.MustMAC(l.MAC)]; id != "" {
					r := b.ref(id, "")
					r.FromLease = true
					row.Devices = append(row.Devices, r)
				}
			}
		}
		sort.SliceStable(row.Devices, func(i, j int) bool {
			if row.Devices[i].Present != row.Devices[j].Present {
				return row.Devices[i].Present
			}
			return row.Devices[i].Name < row.Devices[j].Name
		})

		planned := false
		if rec := b.recs[a]; rec != nil {
			row.Record = b.record(rec, &row, macsOf)
			planned = rec.Status == store.IPPlanned && !row.Active
		}

		s := b.containing(a)
		if s == nil {
			if row.Active && len(holders[a]) > 0 || row.Record != nil {
				row.Use = UseStatic
				b.check(&row)
				if planned {
					row.Use = UsePlanned
				}
				b.r.Outside = append(b.r.Outside, row)
			}
			continue
		}
		row.Use = use(s, a, row.Lease)
		b.check(&row)
		switch {
		case planned:
			row.Use = UsePlanned
			s.Planned++
		case row.Active || row.Record != nil:
			s.Used++
			switch row.Use {
			case UseGateway:
				s.Counts.Gateway++
			case UseReserved:
				s.Counts.Reserved++
			case UseDynamic:
				s.Counts.Dynamic++
			case UsePool:
				s.Counts.Pool++
			default:
				s.Counts.Static++
			}
		}
		s.IPs = append(s.IPs, row)
	}

	for _, c := range b.st.Conflicts {
		if b.virtual(c.IP) {
			continue
		}
		x := Conflict{IP: c.IP, Devices: []DeviceRef{}, Since: c.Since, LastSeen: c.LastSeen, Fading: c.Missing > 0}
		for _, id := range c.DeviceIDs {
			x.Devices = append(x.Devices, b.ref(id, ""))
		}
		b.r.Conflicts = append(b.r.Conflicts, x)
	}

	list := make([]*Subnet, 0, len(b.nets))
	for _, s := range b.nets {
		b.free(s)
		list = append(list, s)
	}
	slices.SortFunc(list, func(x, y *Subnet) int {
		if rx, ry := roleRank[x.Role], roleRank[y.Role]; rx != ry {
			return ry - rx
		}
		if x.IPv6 != y.IPv6 {
			if x.IPv6 {
				return 1
			}
			return -1
		}
		return netip.MustParsePrefix(x.CIDR).Addr().Compare(netip.MustParsePrefix(y.CIDR).Addr())
	})
	for _, s := range list {
		b.r.Subnets = append(b.r.Subnets, *s)
	}
}

// record lays what was written down next to what was found on the address.
func (b *builder) record(rec *store.IPRecord, row *IP, macsOf map[string][]string) *Record {
	r := &Record{ID: rec.ID, Name: rec.Name, Status: rec.Status, Description: rec.Description, Contact: rec.Contact, DeviceID: rec.DeviceID,
		DeviceName: rec.DeviceName, Interface: rec.Interface, MAC: rec.MAC, Virtual: rec.Virtual, UpdatedAt: &rec.UpdatedAt, UpdatedBy: rec.UpdatedBy}
	if d := b.devs[rec.DeviceID]; d != nil {
		r.DeviceName = Name(d)
	} else {
		r.DeviceGone = rec.DeviceID != ""
	}
	// What is there now: a device that answers, or a lease that was handed out. A reservation alone says who may
	// have the address, not that anyone does.
	leased := row.Lease != nil && !row.Lease.Expired && !row.Lease.Static
	// A device added by hand that no source reads was typed in, like the record: it has never been seen here.
	var macs []string
	devices, seen, same := 0, leased, false
	for _, d := range row.Devices {
		if d.FromLease && !leased || !d.FromLease && (!d.Present || d.Status == string(model.StatusDown)) {
			continue
		}
		devices++
		seen = seen || !b.byHand(d.ID)
		same = same || d.ID == rec.DeviceID
		macs = append(macs, macsOf[d.ID]...) // the recorded one can be any of the device's
	}
	if leased && model.MustMAC(row.Lease.MAC) != "" {
		macs = append(macs, model.MustMAC(row.Lease.MAC))
	}
	r.Seen = seen
	switch {
	case same, rec.MAC != "" && slices.Contains(macs, rec.MAC):
		r.Match = MatchExpected
	case rec.DeviceID != "" && devices > 0, rec.MAC != "" && len(macs) > 0:
		r.Match = MatchDifferent
	}
	if rec.Virtual && r.Match == MatchDifferent {
		r.Match = "" // it is meant to move
	}
	return r
}

// byHand: a device someone added. Sources never touch it: one that finds the same machine adds a device of its own.
func (b *builder) byHand(id string) bool {
	d := b.devs[id]
	return d != nil && d.Source == model.SourceManual
}

// check says whether an address' record and the network disagree: the first
// reason that fits. What the record can't be wrong about says nothing: an
// address nothing was ever seen on, a record about whoever is there, a device
// that was only just switched off or that no source reads, DHCP giving an
// address to the next one.
func (b *builder) check(row *IP) {
	r := row.Record
	if r == nil || row.Conflict { // two devices share it: that is said on its own
		return
	}
	d := b.devs[r.DeviceID]
	handedOut := row.Use == UseDynamic || row.Use == UsePool
	switch {
	case r.Match == MatchDifferent && r.Seen && !handedOut:
		r.Check = &Check{Kind: CheckDifferent}
	case r.Status == store.IPPlanned:
		if r.Seen {
			r.Check = &Check{Kind: CheckPlanned}
		}
	case r.Seen || r.DeviceID == "" || r.Virtual: // a virtual one is meant to move between devices
	case d == nil:
		r.Check = &Check{Kind: CheckDeleted}
	case b.byHand(d.ID): // nothing could have seen it, move or stay away
	case d.Present:
		// Its other addresses say nothing: many sources report one of several. Only the log can have seen it leave.
		left := b.recs[netip.MustParseAddr(row.IP)].LeftAt
		has := slices.ContainsFunc(row.Devices, func(x DeviceRef) bool { return x.ID == d.ID && !x.FromLease })
		if !left.IsZero() && d.MgmtIP != "" && !has && !handedOut {
			r.Check = &Check{Kind: CheckMoved, IP: d.MgmtIP, Since: &left}
		}
	case !b.st.FineOff[d.ID] && b.now.Sub(d.LastSeen) >= UnseenAfter:
		seen := d.LastSeen
		r.Check = &Check{Kind: CheckUnseen, Since: &seen}
	}
}

// pickLease prefers a reservation, then a current lease, then any.
func pickLease(ls []leaseAt) *leaseAt {
	var best *leaseAt
	score := func(l *leaseAt) int {
		switch {
		case l.Static:
			return 3
		case l.Expires == nil:
			return 2
		}
		return 1
	}
	for i := range ls {
		if best == nil || score(&ls[i]) > score(best) ||
			(score(&ls[i]) == score(best) && ls[i].Expires != nil && best.Expires != nil && ls[i].Expires.After(*best.Expires)) {
			best = &ls[i]
		}
	}
	return best
}

func use(s *Subnet, a netip.Addr, l *Lease) string {
	if s.Gateway == a.String() {
		return UseGateway
	}
	if l != nil && l.Static {
		return UseReserved
	}
	if l != nil && !l.Expired {
		return UseDynamic
	}
	if inPools(s.Pools, a) {
		return UsePool
	}
	return UseStatic
}

func inPools(pools []Range, a netip.Addr) bool {
	for _, p := range pools {
		lo, e1 := netip.ParseAddr(p.Start)
		hi, e2 := netip.ParseAddr(p.End)
		if e1 == nil && e2 == nil && a.Compare(lo) >= 0 && a.Compare(hi) <= 0 {
			return true
		}
	}
	return false
}

// free lists an IPv4 subnet's free ranges: addresses nothing holds (a known
// device, present or not, a lease, or a record), split where DHCP pools start and end.
func (b *builder) free(s *Subnet) {
	p := netip.MustParsePrefix(s.CIDR)
	if !p.Addr().Is4() || s.Role == model.RoleWAN {
		return
	}
	host := 32 - p.Bits()
	total := int64(1) << host
	s.Size = total - 2
	if host <= 1 {
		s.Size = total
	}
	taken := map[netip.Addr]bool{}
	for _, x := range s.IPs {
		if len(x.Devices) > 0 || x.Record != nil || (x.Lease != nil && !x.Lease.Expired) {
			taken[netip.MustParseAddr(x.IP)] = true
		}
	}
	if s.Gateway != "" {
		if g, err := netip.ParseAddr(s.Gateway); err == nil {
			taken[g] = true
		}
	}
	freeCount := s.Size
	for a := range taken {
		if p.Contains(a) {
			freeCount--
		}
	}
	s.FreeAll = max(freeCount, 0)
	if total > MaxFreeScan {
		return
	}
	s.Scanned = true
	first, last := p.Addr(), lastAddr(p)
	if host > 1 {
		first, last = first.Next(), last.Prev()
	}
	var cur *Range
	flush := func() {
		if cur != nil {
			s.Free = append(s.Free, *cur)
			cur = nil
		}
	}
	for a := first; a.IsValid() && a.Compare(last) <= 0; a = a.Next() {
		if taken[a] {
			flush()
			continue
		}
		pool := inPools(s.Pools, a)
		if cur != nil && cur.InPool != pool {
			flush()
		}
		if cur == nil {
			cur = &Range{Start: a.String(), InPool: pool}
		}
		cur.End = a.String()
		cur.Count++
		if !pool && s.NextFree == "" {
			s.NextFree = a.String()
		}
	}
	flush()
}

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	v := binary.BigEndian.Uint32(b[:]) | (uint32(1)<<(32-p.Bits()) - 1)
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b)
}

// --- VLANs ---

func carriesVLANs(x *model.Interface) bool {
	return (x.Kind.IsPhysical() || x.Kind == model.IfBond) && (x.NativeVLAN > 0 || len(x.TaggedVLANs) > 0 || x.VLANAll)
}

func (b *builder) vlans() {
	type vinfo struct {
		v       *VLAN
		devices map[string]DeviceRef
	}
	ix := map[int]*vinfo{}
	get := func(id int) *vinfo {
		if id < 1 || id > 4094 {
			return nil
		}
		if ix[id] == nil {
			ix[id] = &vinfo{v: &VLAN{ID: id, Devices: []DeviceRef{}}, devices: map[string]DeviceRef{}}
		}
		return ix[id]
	}
	for _, ri := range b.st.Routers {
		for _, n := range ri.Networks {
			if n.VLAN > 0 && n.Role != model.RoleWAN {
				if x := get(n.VLAN); x != nil {
					x.v.Found = true
					if x.v.Name == "" {
						x.v.Name = n.Name
					}
				}
			}
		}
	}
	// found marks a VLAN a source reports.
	found := func(id int) {
		if x := get(id); x != nil {
			x.v.Found = true
		}
	}
	for _, s := range b.r.Subnets {
		// What the sources say stays listed when someone says otherwise.
		found(s.VLANFound)
		if !s.VLANByHand {
			found(s.VLAN)
		}
		if x := get(s.VLAN); x != nil {
			x.v.Subnets = append(x.v.Subnets, s.CIDR)
			if x.v.Name == "" {
				x.v.Name = s.Name
			}
		}
	}

	// Peers: the device at the other end of each port's cable.
	type peer struct{ id, port string }
	peers := map[string]peer{}
	for _, l := range b.st.Links {
		if l.Status != diff.LinkUp {
			continue
		}
		for _, e := range [][2]model.Endpoint{{l.A, l.B}, {l.B, l.A}} {
			if e[0].Interface != "" {
				peers[e[0].DeviceID+"/"+e[0].Interface] = peer{e[1].DeviceID, e[1].Interface}
			}
		}
	}

	byDev := map[string][]*model.Interface{}
	for i := range b.st.Interfaces {
		x := &b.st.Interfaces[i]
		d := b.devs[x.DeviceID]
		if d == nil || d.IsGuest() || !carriesVLANs(x) {
			continue
		}
		byDev[x.DeviceID] = append(byDev[x.DeviceID], x)
	}
	ids := make([]string, 0, len(byDev))
	for id := range byDev {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return Name(b.devs[ids[i]]) < Name(b.devs[ids[j]]) })
	for _, id := range ids {
		d := b.devs[id]
		sw := Switch{ID: id, Name: Name(d), Kind: string(d.Kind), Ports: []Port{}}
		list := byDev[id]
		sort.SliceStable(list, func(i, j int) bool {
			a, c := list[i], list[j]
			if (a.PortIndex == 0) != (c.PortIndex == 0) {
				return a.PortIndex != 0
			}
			if a.PortIndex != c.PortIndex {
				return a.PortIndex < c.PortIndex
			}
			return a.Name < c.Name
		})
		for _, x := range list {
			p := Port{Name: x.Name, Label: x.Label, Index: x.PortIndex, Kind: string(x.Kind), Up: x.OperUp, Bond: x.BondParent,
				Native: x.NativeVLAN, Tagged: x.TaggedVLANs, All: x.VLANAll}
			if pr, ok := peers[id+"/"+x.Name]; ok {
				p.PeerID, p.PeerPort = pr.id, pr.port
				if pd := b.devs[pr.id]; pd != nil {
					p.PeerName = Name(pd)
				}
			}
			sw.Ports = append(sw.Ports, p)
			if x.BondParent == "" { // count a LAG once
				for _, v := range append([]int{x.NativeVLAN}, x.TaggedVLANs...) {
					if vi := get(v); vi != nil {
						vi.v.Found = true
						vi.v.Ports++
					}
				}
			}
		}
		b.r.Switches = append(b.r.Switches, sw)
	}
	b.r.Have.PortVLANs = len(b.r.Switches)

	// Devices on each VLAN: an address in its subnets, an address or VLAN
	// interface tagged with it, or a guest NIC tagged with it.
	member := func(vid int, id, iface string) {
		d := b.devs[id]
		if vi := get(vid); vi != nil && d != nil && d.Present {
			if _, ok := vi.devices[id]; !ok {
				vi.devices[id] = b.ref(id, iface)
			}
		}
	}
	for _, s := range b.r.Subnets {
		if s.VLAN == 0 {
			continue
		}
		for _, ip := range s.IPs {
			for _, r := range ip.Devices {
				if !r.FromLease {
					member(s.VLAN, r.ID, r.Interface)
				}
			}
		}
	}
	for i := range b.st.Addresses {
		a := &b.st.Addresses[i]
		if v := b.vlanOf(a); v > 0 {
			found(v)
			member(v, a.DeviceID, a.Interface)
		}
	}
	for i := range b.st.Interfaces {
		x := &b.st.Interfaces[i]
		d := b.devs[x.DeviceID]
		if d == nil || x.NativeVLAN == 0 || (!d.IsGuest() && x.Kind != model.IfVLAN) {
			continue
		}
		found(x.NativeVLAN)
		member(x.NativeVLAN, x.DeviceID, x.Name)
	}
	vids := make([]int, 0, len(ix))
	for id := range ix {
		vids = append(vids, id)
	}
	sort.Ints(vids)
	for _, id := range vids {
		x := ix[id]
		for _, r := range x.devices {
			x.v.Devices = append(x.v.Devices, r)
		}
		sort.Slice(x.v.Devices, func(i, j int) bool {
			return strings.ToLower(x.v.Devices[i].Name) < strings.ToLower(x.v.Devices[j].Name)
		})
		b.r.VLANs = append(b.r.VLANs, *x.v)
	}
}
