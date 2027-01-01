package omada

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// protoController marks a cable the controller's own topology names. It counts
// like LLDP heard from one end, and its evidence says where it came from.
const protoController = "controller"

func (d *Device) kind() model.DeviceKind {
	switch d.Type {
	case "switch":
		return model.KindSwitch
	case "ap":
		return model.KindAP
	case "gateway":
		return model.KindRouter
	}
	return model.KindOther
}

// adopted: a device that only asks to be adopted isn't the site's yet.
func (d *Device) adopted() bool { return d.Status == nil || *d.Status != 2 }

func (d *Device) up() bool { return d.state() == model.StatusUp }

func (d *Device) state() model.Status {
	if d.Status == nil {
		return model.StatusUnknown
	}
	switch *d.Status {
	case 1:
		return model.StatusUp
	case 0, 4: // 4: cut off from its gateway
		return model.StatusDown
	}
	return model.StatusUnknown // 3: one heartbeat missed
}

// mbps are the controller's codes for a link speed.
var mbps = map[int]int{1: 10, 2: 100, 3: 1000, 4: 2500, 5: 10000, 6: 5000, 7: 25000, 8: 100000}

// parser holds one site's answers while they become a snapshot.
type parser struct {
	snap    *collector.Snapshot
	devs    []Device
	byMAC   map[string]*Device
	ports   map[string]map[string]bool // the ports of each device that lists them, by device MAC
	heard   map[string]bool            // "<device MAC>|<port>" where LLDP names the neighbour by its MAC
	nets    []Network
	clients []Client
	tree    *Topology
	missing map[string]string // part → why
}

func read[T any](raw collector.Raw, file string) (v T, ok bool, err error) {
	b, has := raw[file]
	if !has {
		return v, false, nil
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, false, fmt.Errorf("omada %s: %w", file, err)
	}
	return v, true, nil
}

// Parse turns the recorded answers into a snapshot.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	p := &parser{snap: collector.NewSnapshot(name, Kind), byMAC: map[string]*Device{}, ports: map[string]map[string]bool{},
		heard: map[string]bool{}, missing: map[string]string{}}
	for _, l := range strings.Split(string(raw[FileMissing]), "\n") {
		// "vpn: servers: why" and "forwards: why": the reason starts at the last part's colon.
		if part, why, ok := cutPart(l); ok {
			p.missing[part] = why
		}
	}
	devs, ok, err := read[[]Device](raw, FileDevices)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("omada: %s missing", FileDevices)
	}
	p.devs = devs
	if p.clients, _, err = read[[]Client](raw, FileClients); err != nil {
		return nil, err
	}
	if p.nets, _, err = read[[]Network](raw, FileNetworks); err != nil {
		return nil, err
	}
	if t, ok, err := read[Topology](raw, FileTopology); err != nil {
		return nil, err
	} else if ok {
		p.tree = &t
	}

	p.devices()
	if err := p.switchPorts(raw); err != nil {
		return nil, err
	}
	if err := p.lldp(raw); err != nil {
		return nil, err
	}
	mesh := p.cabling()
	p.accessPointPorts(mesh)
	p.clientDevices()
	if err := p.wifi(raw, mesh); err != nil {
		return nil, err
	}
	if err := p.router(raw); err != nil {
		return nil, err
	}
	for _, part := range sortedKeys(p.missing) {
		if !routerPart(part) { // those are listed on the gateway
			p.snap.Warnf("not read: %s: %s", part, p.missing[part])
		}
	}
	p.snap.Sort()
	return p.snap, nil
}

func cutPart(l string) (part, why string, ok bool) {
	if rest, vpn := strings.CutPrefix(l, "vpn: "); vpn {
		part, why, ok = strings.Cut(rest, ": ")
		return "vpn: " + part, why, ok
	}
	return strings.Cut(l, ": ")
}

func routerPart(part string) bool {
	switch part {
	case "forwards", "upnp", "leases", "networks", "gateway ports":
		return true
	}
	return strings.HasPrefix(part, "vpn: ")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func portName(n int) string { return "Port " + strconv.Itoa(n) }
func lagName(n int) string  { return "LAG " + strconv.Itoa(n) }

func (p *parser) iface(i model.Interface) {
	i.Source = Kind
	p.snap.Interfaces = append(p.snap.Interfaces, i)
	mac := strings.TrimPrefix(i.DeviceKey, "mac:")
	if p.ports[mac] == nil {
		p.ports[mac] = map[string]bool{}
	}
	p.ports[mac][i.Name] = true
}

func (p *parser) addr(key, iface, a string) {
	if a = ip(a); a != "" {
		p.snap.Addresses = append(p.snap.Addresses, model.Address{DeviceKey: key, Interface: iface, IP: a, Source: Kind})
	}
}

func (p *parser) devices() {
	for i := range p.devs {
		d := &p.devs[i]
		mac := model.MustMAC(d.MAC)
		if mac == "" || !d.adopted() || p.byMAC[mac] != nil {
			continue
		}
		p.byMAC[mac] = d
		dev := model.Device{
			Key: "mac:" + mac, Kind: d.kind(), Vendor: "TP-Link", Model: cmp.Or(d.ModelName, d.Model), Serial: d.Serial,
			OSVersion: firmware(d.Firmware), ChassisID: mac, MACs: []string{mac}, MgmtIP: ip(d.IP), Status: d.state(), Source: Kind,
		}
		if !isMAC(d.Name) { // the controller calls an unnamed device by its MAC
			dev.Name = d.Name
		}
		p.snap.Devices = append(p.snap.Devices, dev)
		p.addr(dev.Key, "", d.IP)
		for _, a := range d.IPv6 {
			a, _, _ = strings.Cut(a, "/")
			if x, err := netip.ParseAddr(a); err == nil && !x.IsLinkLocalUnicast() {
				p.addr(dev.Key, "", a)
			}
		}
		if d.up() && (d.CPU != nil || d.Mem != nil) {
			p.snap.Usage = append(p.snap.Usage, model.Usage{DeviceKey: dev.Key, Source: Kind, CPUPct: d.CPU, MemPct: d.Mem, UptimeS: uptime(d.Uptime)})
		}
	}
}

// firmware is the version in "5.0.3 Build 20240118 Rel. 64821".
func firmware(s string) string {
	v, _, _ := strings.Cut(s, " Build")
	return strings.TrimSpace(v)
}

var (
	upDays  = regexp.MustCompile(`(\d+)\s*d`)
	upClock = regexp.MustCompile(`(\d+):(\d+):(\d+)`)
	upUnits = regexp.MustCompile(`(\d+)\s*([hms])`)
)

// uptime reads "3 days 00:44:09" and "3day(s) 1h 44m 9s", in seconds.
func uptime(s string) float64 {
	s = strings.ToLower(s)
	n := func(v string) float64 { f, _ := strconv.ParseFloat(v, 64); return f }
	sum := 0.0
	if m := upDays.FindStringSubmatch(s); m != nil {
		sum += n(m[1]) * 86400
	}
	if m := upClock.FindStringSubmatch(s); m != nil {
		return sum + n(m[1])*3600 + n(m[2])*60 + n(m[3])
	}
	for _, m := range upUnits.FindAllStringSubmatch(s, -1) {
		sum += n(m[1]) * map[string]float64{"h": 3600, "m": 60, "s": 1}[m[2]]
	}
	return sum
}

var defaultPortName = regexp.MustCompile(`(?i)^port\s*\d+$`)

// switchPorts are the ports of every switch, with their VLANs and LAGs.
func (p *parser) switchPorts(raw collector.Raw) error {
	ports, _, err := read[[]SwitchPort](raw, FilePorts)
	if err != nil {
		return err
	}
	profiles, _, err := read[[]Profile](raw, FileProfiles)
	if err != nil {
		return err
	}
	byID := map[string]*Profile{}
	for i := range profiles {
		byID[profiles[i].ID] = &profiles[i]
	}
	lags := map[string]*model.Interface{}
	for i := range ports {
		sp := &ports[i]
		mac := model.MustMAC(sp.SwitchMAC)
		d := p.byMAC[mac]
		if d == nil || sp.Port <= 0 || p.ports[mac][portName(sp.Port)] {
			continue
		}
		x := model.Interface{DeviceKey: "mac:" + mac, Name: portName(sp.Port), PortIndex: sp.Port, Kind: model.IfEthernet}
		switch sp.Type {
		case 1:
			x.Kind = model.IfRJ45
		case 3:
			x.Kind = model.IfSFP
		}
		if !defaultPortName.MatchString(sp.Name) {
			x.Label = sp.Name
		}
		std := stdPort{Unit: 1, Port: sp.Port}
		if s := sp.Standard; s != nil && s.Port > 0 {
			std = *s
		}
		x.Aliases = aliases(std)
		// The state of a switch that is off is from before it went off.
		if s := sp.Status; s != nil && d.up() && s.Link == 1 && !sp.Disabled {
			x.OperUp, x.SpeedMbps = true, mbps[s.Speed]
			if s.Speed >= 5 && x.Kind == model.IfSFP {
				x.Kind = model.IfSFPPlus
			}
			if s.PoE && s.PoEPower != nil {
				x.PoEWatts = *s.PoEPower
			}
		}
		if n := sp.LAG.num(); n > 0 {
			x.BondParent = lagName(n)
			l := lags[mac+"|"+x.BondParent]
			if l == nil {
				l = &model.Interface{DeviceKey: x.DeviceKey, Name: x.BondParent, Kind: model.IfBond}
				lags[mac+"|"+x.BondParent] = l
			}
			if x.OperUp { // up while one of its cables is, and as fast as those together
				l.OperUp, l.SpeedMbps = true, l.SpeedMbps+x.SpeedMbps
			}
		}
		x.NativeVLAN, x.TaggedVLANs = p.portVLANs(sp, byID[sp.ProfileID])
		p.iface(x)
	}
	for _, k := range sortedKeys(lags) {
		p.iface(*lags[k])
	}
	return nil
}

// aliases are what a TP-Link switch calls the port in LLDP and on its command line.
func aliases(s stdPort) []string {
	at := fmt.Sprintf("%d/%d/%d", s.Unit, s.Slot, s.Port)
	out := []string{at}
	for _, k := range []string{"gigabitEthernet", "two-gigabitEthernet", "ten-gigabitEthernet"} {
		out = append(out, k+" "+at)
	}
	return out
}

// vlans are the VLAN IDs a network stands for.
func (n *Network) vlans() []int {
	if n.VLANType == 1 && n.VLANs != "" {
		var out []int
		for _, part := range strings.Split(n.VLANs, ",") {
			a, b, isRange := strings.Cut(strings.TrimSpace(part), "-")
			from, _ := strconv.Atoi(a)
			to := from
			if isRange {
				to, _ = strconv.Atoi(b)
			}
			for v := from; v > 0 && v <= to && v < 4095; v++ {
				out = append(out, v)
			}
		}
		return out
	}
	if n.VLAN > 0 && n.VLAN < 4095 {
		return []int{n.VLAN}
	}
	if n.Primary {
		return []int{1}
	}
	return nil
}

// portVLANs is a port's untagged VLAN and the tagged ones. The port list says
// whether every network is tagged, none or chosen ones, but not which: those
// come from its profile, so a port with a choice of its own has only its
// untagged VLAN here.
func (p *parser) portVLANs(sp *SwitchPort, pr *Profile) (native int, tagged []int) {
	of := func(id string) []int {
		for i := range p.nets {
			if p.nets[i].ID == id && id != "" {
				return p.nets[i].vlans()
			}
		}
		return nil
	}
	if v := of(sp.NativeID); len(v) == 1 {
		native = v[0]
	} else if sp.NativeVLAN > 0 && sp.NativeVLAN < 4095 {
		native = sp.NativeVLAN
	}
	if sp.Tags == nil {
		return native, nil
	}
	switch *sp.Tags {
	case 0:
		for i := range p.nets {
			tagged = append(tagged, p.nets[i].vlans()...)
		}
	case 2:
		if pr != nil && !sp.Override {
			for _, id := range pr.TagIDs {
				tagged = append(tagged, of(id)...)
			}
		}
	}
	slices.Sort(tagged)
	tagged = slices.DeleteFunc(slices.Compact(tagged), func(v int) bool { return v == native })
	if len(tagged) == 0 {
		return native, nil
	}
	return native, tagged
}

// lldp are the switches' own neighbour tables.
func (p *parser) lldp(raw collector.Raw) error {
	for _, f := range raw.Files() {
		if !strings.HasPrefix(f, dirLLDP) {
			continue
		}
		mac := model.MustMAC(strings.TrimSuffix(strings.TrimPrefix(f, dirLLDP), ".json"))
		if p.byMAC[mac] == nil {
			continue
		}
		rows, _, err := read[[]Neighbor](raw, f)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Port <= 0 || r.ID == "" && r.Name == "" {
				continue
			}
			n := model.Neighbor{DeviceKey: "mac:" + mac, LocalPort: portName(r.Port), Protocol: "lldp", ChassisID: macOr(r.ID),
				PortID: macOr(r.PeerPort), SysName: r.Name, Source: Kind}
			if model.MustMAC(r.ID) != "" {
				p.heard[mac+"|"+n.LocalPort] = true
			}
			p.snap.Neighbors = append(p.snap.Neighbors, n)
		}
	}
	return nil
}

// at is the Interface.Name of a port in the tree, "" when it names none.
func (t *topoPort) at() string {
	if t == nil {
		return ""
	}
	if n := t.LAG.num(); n > 0 {
		return lagName(n)
	}
	if n := t.Port.num(); n > 0 {
		return portName(n)
	}
	return ""
}

// meshLink is an access point that is on another one's Wi-Fi.
type meshLink struct {
	*wireless
	on string // the other one's MAC
}

// cabling adds the cables the controller's tree names and LLDP doesn't (an
// access point or gateway has no neighbour table of its own to read), and
// returns the access points without a cable, by MAC.
func (p *parser) cabling() map[string]meshLink {
	mesh := map[string]meshLink{}
	if p.tree == nil {
		// Older controllers have no tree this collector can read: the device
		// list still names each device's uplink and its port there.
		for i := range p.devs {
			d := &p.devs[i]
			if n := d.UplinkPort.num(); n > 0 && d.up() {
				p.cable(model.MustMAC(d.UplinkMAC), portName(n), model.MustMAC(d.MAC), "")
			}
		}
		return mesh
	}
	var walk func(nodes []Node, above string)
	walk = func(nodes []Node, above string) {
		for i := range nodes {
			n := &nodes[i]
			mac := model.MustMAC(n.MAC)
			if p.byMAC[mac] == nil {
				// Something between them that the controller doesn't manage: what
				// is below it isn't cabled to what is above it.
				walk(n.Below, "")
				continue
			}
			switch {
			case above == "" || n.Disconnected || !p.byMAC[mac].up():
			case n.Wireless != nil && n.Wired == nil:
				mesh[mac] = meshLink{n.Wireless, above}
			case n.Wired != nil:
				p.cable(above, n.Wired.Uplink.at(), mac, n.Wired.Port.at())
			}
			walk(n.Below, mac)
		}
	}
	walk(p.tree.Nodes, "")
	return mesh
}

func (p *parser) cable(above, port, mac, own string) {
	if p.byMAC[above] == nil || p.byMAC[mac] == nil || port == "" || p.heard[above+"|"+port] {
		return
	}
	p.snap.Neighbors = append(p.snap.Neighbors, model.Neighbor{DeviceKey: "mac:" + above, LocalPort: port, Protocol: protoController,
		ChassisID: mac, PortID: cmp.Or(own, mac), Source: Kind})
}

// accessPointPorts gives each access point the port its cable is in. The
// controller lists an access point's ports only one device at a time, and for
// nearly all of them it is the only one.
func (p *parser) accessPointPorts(mesh map[string]meshLink) {
	own := map[string]string{}
	for _, n := range p.snap.Neighbors {
		if n.Protocol == protoController && strings.HasPrefix(n.PortID, "Port ") {
			own[n.ChassisID] = n.PortID
		}
	}
	for _, mac := range sortedKeys(p.byMAC) {
		d := p.byMAC[mac]
		if _, wireless := mesh[mac]; d.kind() != model.KindAP || wireless {
			continue
		}
		name := cmp.Or(own[mac], portName(1))
		p.iface(model.Interface{DeviceKey: "mac:" + mac, Name: name, MAC: mac, Kind: model.IfRJ45, PortIndex: text(strings.TrimPrefix(name, "Port ")).num(), OperUp: d.up()})
	}
}

// clientDevices are the devices on the network, and the port each is behind.
func (p *parser) clientDevices() {
	seen := map[string]bool{}
	for i := range p.clients {
		cl := &p.clients[i]
		mac := model.MustMAC(cl.MAC)
		if mac == "" || cl.Active != nil && !*cl.Active {
			continue
		}
		if !cl.Wireless {
			p.behind(cl, mac)
		}
		if p.byMAC[mac] != nil || seen[mac] {
			continue
		}
		seen[mac] = true
		host := clean(cl.HostName)
		if host == "" {
			host = clean(cl.System)
		}
		name, rank := clean(cl.Name), model.NameChosen
		if name == "" || strings.EqualFold(name, host) {
			name, rank = host, model.NameLease
		}
		dev := model.Device{Key: "client:" + mac, Kind: model.KindClient, Name: name, NameRank: rank, Hostname: host, Vendor: clean(cl.Vendor),
			MgmtIP: ip(cl.IP), Status: model.StatusUp, Observed: true, Source: Kind}
		p.snap.Devices = append(p.snap.Devices, dev)
		kind := model.IfEthernet
		if cl.Wireless {
			kind = model.IfWireless
		}
		p.snap.Interfaces = append(p.snap.Interfaces, model.Interface{DeviceKey: dev.Key, MAC: mac, Kind: kind, OperUp: true, Source: Kind})
		p.addr(dev.Key, "", cl.IP)
	}
}

// behind records which port a wired client's MAC is on.
func (p *parser) behind(cl *Client, mac string) {
	sw := model.MustMAC(cl.SwitchMAC)
	if cl.ConnectedTo == "gateway" || sw == "" {
		sw = model.MustMAC(cl.GatewayMAC)
	}
	if p.byMAC[sw] == nil || cl.Port <= 0 && cl.LAG <= 0 {
		return
	}
	port := portName(cl.Port)
	if cl.LAG > 0 {
		port = lagName(cl.LAG)
	}
	p.snap.FDB = append(p.snap.FDB, model.FDBEntry{DeviceKey: "mac:" + sw, Port: port, MAC: mac, VLAN: cl.VLAN, Source: Kind,
		NoSuchPort: p.ports[sw] != nil && !p.ports[sw][port]})
}

var bands = map[int]string{0: model.Band24, 1: model.Band5, 2: model.Band5, 3: model.Band6}

// wifi are the access points' radios and who is on them.
func (p *parser) wifi(raw collector.Raw, mesh map[string]meshLink) error {
	aps := map[string]*model.WiFiAP{}
	for mac, d := range p.byMAC {
		if d.kind() == model.KindAP {
			aps[mac] = &model.WiFiAP{DeviceKey: "mac:" + mac, Source: p.snap.Collector, Radios: []model.WiFiRadio{}, Clients: []model.WiFiClient{}}
		}
	}
	on := map[string]int{} // "<AP MAC>|<radio>" → clients
	for i := range p.clients {
		cl := &p.clients[i]
		mac, ap := model.MustMAC(cl.MAC), aps[model.MustMAC(cl.APMAC)]
		if mac == "" || ap == nil || !cl.Wireless || cl.Active != nil && !*cl.Active {
			continue
		}
		c := model.WiFiClient{MAC: mac, DeviceKey: "client:" + mac, Channel: cl.Channel, TxMbps: float64(cl.TxRate) / 1000, RxMbps: float64(cl.RxRate) / 1000}
		if p.byMAC[mac] != nil {
			c.DeviceKey = "mac:" + mac
		}
		if cl.Radio != nil {
			c.Band = bands[*cl.Radio]
			on[ap.DeviceKey+"|"+strconv.Itoa(*cl.Radio)]++
		}
		if c.Band == "" {
			c.Band = model.BandOfChannel(cl.Channel)
		}
		if cl.RSSI < 0 {
			c.SignalDBm = cl.RSSI
			if cl.SNR != nil && *cl.SNR > 0 {
				noise := cl.RSSI - *cl.SNR
				c.NoiseDBm = &noise
			}
		}
		ap.Clients = append(ap.Clients, c)
	}
	for mac, m := range mesh {
		ap := aps[m.on]
		if ap == nil {
			continue
		}
		c := model.WiFiClient{MAC: mac, DeviceKey: "mac:" + mac, Channel: m.Channel, TxMbps: float64(m.Rx), RxMbps: float64(m.Tx), SignalDBm: min(m.RSSI, 0)}
		if m.Radio != nil {
			c.Band = bands[*m.Radio]
		}
		if c.Band == "" {
			c.Band = model.BandOfChannel(m.Channel)
		}
		ap.Clients = append(ap.Clients, c)
	}
	for _, mac := range sortedKeys(aps) {
		ap := aps[mac]
		r, ok, err := read[Radios](raw, dirRadios+strings.ReplaceAll(mac, ":", "")+".json")
		if err != nil {
			return err
		}
		if ok {
			for _, x := range []struct {
				id   int
				name string
				r    *radio
			}{{0, "2.4 GHz", r.W2G}, {1, "5 GHz", r.W5G}, {1, "5 GHz-1", r.W5G1}, {2, "5 GHz-2", r.W5G2}, {3, "6 GHz", r.W6G}} {
				if x.r == nil || x.r.Channel.num() == 0 {
					continue // no such radio, or it is off
				}
				ap.Radios = append(ap.Radios, x.r.model(bands[x.id], x.name, on[ap.DeviceKey+"|"+strconv.Itoa(x.id)]))
			}
		}
		slices.SortFunc(ap.Clients, func(a, b model.WiFiClient) int { return strings.Compare(a.MAC, b.MAC) })
		p.snap.WiFi = append(p.snap.WiFi, *ap)
	}
	return nil
}

func (r *radio) model(band, name string, clients int) model.WiFiRadio {
	x := model.WiFiRadio{Band: band, Name: name, Channel: r.Channel.num(), WidthMHz: r.Width.num(), Clients: clients}
	if r.Power != nil && *r.Power > 0 {
		x.TxPowerDBm = r.Power
	}
	used := 0.0
	for _, v := range []*float64{r.Tx, r.Rx, r.Other} {
		if v != nil {
			used += *v
		}
	}
	if r.Busy != nil {
		used = max(used, *r.Busy)
	}
	if r.Tx != nil || r.Busy != nil {
		x.UtilPct = model.F(min(max(used, 0), 100))
	}
	return x
}

// router is what the site's networks are and, with a gateway, what it does.
func (p *parser) router(raw collector.Raw) error {
	ri := model.RouterInfo{Kind: Kind, Source: p.snap.Collector, Networks: []model.Network{}, Leases: []model.Lease{},
		Forwards: []model.Forward{}, Peers: []model.VPNPeer{}}
	for _, mac := range sortedKeys(p.byMAC) {
		if p.byMAC[mac].kind() == model.KindRouter && (ri.DeviceKey == "" || p.byMAC[mac].up()) {
			ri.DeviceKey = "mac:" + mac
		}
	}
	for i := range p.nets {
		n := p.nets[i]
		if ri.DeviceKey == "" {
			// Another router does the routing: the subnet and DHCP range are what an
			// Omada gateway would use, set even on a new controller.
			n.Subnet, n.DHCP = "", nil
		}
		ri.Networks = append(ri.Networks, n.model())
	}
	if ri.DeviceKey != "" {
		if err := p.gateway(raw, &ri); err != nil {
			return err
		}
	}
	for _, part := range sortedKeys(p.missing) {
		if routerPart(part) {
			ri.Missing = append(ri.Missing, part+": "+p.missing[part])
		}
	}
	if ri.DeviceKey == "" && len(ri.Networks) == 0 {
		for _, m := range ri.Missing {
			p.snap.Warnf("not read: %s", m)
		}
		return nil
	}
	slices.SortFunc(ri.VPNServers, func(a, b model.VPNServer) int { return strings.Compare(a.Key(), b.Key()) })
	slices.SortFunc(ri.Networks, func(a, b model.Network) int { return strings.Compare(a.Key(), b.Key()) })
	slices.SortFunc(ri.Leases, func(a, b model.Lease) int { return strings.Compare(a.Key(), b.Key()) })
	slices.SortFunc(ri.Forwards, func(a, b model.Forward) int { return strings.Compare(a.Key(), b.Key()) })
	p.snap.Routers = []model.RouterInfo{ri}
	return nil
}

func (n *Network) model() model.Network {
	x := model.Network{Name: n.Name, Role: model.RoleLAN, Up: true}
	if v := n.vlans(); len(v) == 1 {
		x.VLAN = v[0]
	}
	if pf, err := netip.ParsePrefix(n.Subnet); err == nil {
		x.Address, x.CIDR = pf.Addr().String(), pf.Masked().String()
	}
	if d := n.DHCP; d != nil && d.Enabled && len(d.Pools) > 0 {
		x.DHCPStart, x.DHCPEnd = ip(d.Pools[0].Start), ip(d.Pools[len(d.Pools)-1].End)
	}
	if s := n.Server; s != nil && len(s.Ranges) > 0 {
		if a, err := netip.ParseAddr(s.Gateway); err == nil && x.CIDR == "" {
			if bits := model.MaskBits(s.Netmask); bits > 0 {
				x.CIDR = netip.PrefixFrom(a, bits).Masked().String()
			}
		}
		x.DHCPStart, x.DHCPEnd = ip(s.Ranges[0].Start), ip(s.Ranges[len(s.Ranges)-1].End)
	}
	return x
}

func (p *parser) gateway(raw collector.Raw, ri *model.RouterInfo) error {
	ports, _, err := read[[]GatewayPort](raw, FileWAN)
	if err != nil {
		return err
	}
	mac := strings.TrimPrefix(ri.DeviceKey, "mac:")
	up := p.byMAC[mac].up()
	for _, g := range ports {
		if g.Port > 0 && !p.ports[mac][portName(g.Port)] {
			x := model.Interface{DeviceKey: ri.DeviceKey, Name: portName(g.Port), Label: cmp.Or(g.Label, g.Name), MAC: model.MustMAC(g.MAC),
				PortIndex: g.Port, Kind: model.IfRJ45, OperUp: up && g.Status == 1}
			if x.MAC == mac {
				x.MAC = ""
			}
			switch g.Physical {
			case 1:
				x.Kind = model.IfSFP
			case 2:
				x.Kind = model.IfSFPPlus
			}
			if g.Name != "" {
				x.Aliases = []string{g.Name}
			}
			if x.OperUp {
				x.SpeedMbps = mbps[g.Speed]
				if g.PoE && g.PoEPower != nil {
					x.PoEWatts = *g.PoEPower
				}
			}
			p.iface(x)
		}
		w := model.Network{Name: cmp.Or(g.Label, g.Name, portName(g.Port)), Interface: portName(g.Port), Role: model.RoleWAN, Up: g.Status == 1, Address: ip(g.IP)}
		if c := g.IPv4; c != nil {
			w.Address, w.Gateway = cmp.Or(ip(c.IP), w.Address), ip(c.Gateway)
			if a, err := netip.ParseAddr(w.Address); err == nil {
				if bits := model.MaskBits(c.Netmask); bits > 0 {
					w.CIDR = netip.PrefixFrom(a, bits).Masked().String()
				}
			}
		}
		if g.Mode == 0 && (w.Address != "" || w.Up) { // a WAN with nothing plugged in is left out
			ri.Networks = append(ri.Networks, w)
		}
	}

	leases, _, err := read[[]Lease](raw, FileLeases)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, l := range leases {
		x := model.Lease{Network: l.Network, IP: ip(l.IP), MAC: model.MustMAC(l.MAC), Hostname: clean(l.Name), Static: l.Static == 1}
		if x.IP != "" && !seen[x.Key()] {
			seen[x.Key()] = true
			ri.Leases = append(ri.Leases, x)
		}
	}

	forwards, _, err := read[[]Forward](raw, FileForwards)
	if err != nil {
		return err
	}
	for _, f := range forwards {
		x := model.Forward{Name: f.Name, Interface: "wan", Protocol: "tcp/udp", ExtPort: f.ExtPort, IntIP: ip(f.IntIP), IntPort: f.IntPort, Enabled: f.Enabled}
		switch f.Protocol {
		case 1:
			x.Protocol = "tcp"
		case 2:
			x.Protocol = "udp"
		}
		if f.DMZ {
			x.Protocol, x.ExtPort, x.IntPort = "any", "1-65535", ""
		}
		if x.IntPort == x.ExtPort {
			x.IntPort = ""
		}
		if len(f.WANIPs) == 1 {
			x.ExtIP = ip(f.WANIPs[0].IP)
		}
		if f.From == 1 {
			x.FromNet = strings.Join(f.Limited, ", ")
		}
		ri.Forwards = append(ri.Forwards, x)
	}
	return p.vpn(raw, ri)
}

// vpn are the VPN servers the internet can connect to.
func (p *parser) vpn(raw collector.Raw, ri *model.RouterInfo) error {
	for _, file := range []string{FileVPNServers, FileVPNSites} {
		vs, _, err := read[[]VPN](raw, file)
		if err != nil {
			return err
		}
		for _, v := range vs {
			x := model.VPNServer{Name: v.Name, Interface: "wan", Protocol: "udp", Enabled: v.Enabled}
			switch v.Type {
			case 0:
				x.Kind, x.Port = "l2tp", "500,4500"
			case 1:
				x.Kind, x.Protocol, x.Port = "pptp", "tcp", "1723"
			case 2:
				x.Kind, x.Port = "ipsec", "500,4500"
			case 3: // the list doesn't give its port
				x.Kind, x.Protocol = "openvpn", ""
			case 5:
				x.Kind, x.Protocol = "ssl vpn", "tcp"
			default:
				continue // WireGuard has a list of its own, with the port
			}
			ri.VPNServers = append(ri.VPNServers, x)
		}
	}
	wgs, _, err := read[[]WireGuard](raw, FileWireGuard)
	if err != nil {
		return err
	}
	for _, w := range wgs {
		x := model.VPNServer{Kind: "wireguard", Name: w.Name, Interface: "wan", Protocol: "udp", Enabled: w.Enabled}
		if w.Port > 0 {
			x.Port = strconv.Itoa(w.Port)
		}
		ri.VPNServers = append(ri.VPNServers, x)
	}
	if u, ok, err := read[UPnP](raw, FileUPnP); err != nil {
		return err
	} else if ok {
		ri.UPnP = &model.UPnP{Enabled: u.Enabled, Mappings: []model.UPnPMapping{}, MappingsUnknown: u.Enabled}
	}
	return nil
}

func ip(s string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || a.IsLoopback() || a.IsUnspecified() {
		return ""
	}
	return a.Unmap().String()
}

func macOr(s string) string {
	s = strings.TrimSpace(s)
	return cmp.Or(model.MustMAC(s), s)
}

func isMAC(s string) bool { return model.MustMAC(s) != "" }

// clean is a name worth showing: not "--", "unknown" or the device's MAC.
func clean(s string) string {
	s = collector.HostName(s)
	if isMAC(s) || strings.Trim(s, "-") == "" || strings.EqualFold(s, "unknown") {
		return ""
	}
	return s
}
