package router

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// KindVelop is a Linksys Velop mesh read over JNAP, the protocol of its own
// app and web page (decision 0137).
const KindVelop = "velop"

// Velop raw files, re-encoded through their wire types (wire_velop.go).
const (
	VelopInfo     = "info.json"     // core/GetDeviceInfo
	VelopDevices  = "devices.json"  // devicelist/GetDevices3
	VelopBackhaul = "backhaul.json" // nodes/diagnostics/GetBackhaulInfo
	VelopWiFi     = "wifi.json"     // nodes/networkconnections/GetNodesWirelessNetworkConnections
	VelopWAN      = "wan.json"      // router/GetWANStatus
	VelopLAN      = "lan.json"      // router/GetLANSettings
	VelopLeases   = "leases.json"   // router/GetDHCPClientLeases
	VelopFirmware = "firmware.json" // nodes/firmwareupdate/GetFirmwareUpdateStatus
)

const (
	jnapBase = "http://linksys.com/jnap/" // names, not addresses: nothing is sent there
	jnapPath = "/JNAP/"
)

// velopRead is one action Rackward sends.
type velopRead struct {
	action, service string
	login           bool
	// since maps an action's version to the service version that has it.
	since map[int]int
}

// velopReads are the only actions sent, all of them reads. There is no login
// that can only read: the admin password could change everything, so this list
// is what keeps Rackward to reading (TestVelopReadsAreReads). The two
// "Refresh…" actions that make the nodes measure again aren't on it either.
var velopReads = map[string]velopRead{
	VelopInfo:     {action: "core/GetDeviceInfo", service: "core/Core", since: map[int]int{1: 1}},
	VelopWAN:      {action: "router/GetWANStatus", service: "router/Router", since: map[int]int{1: 1, 3: 5}},
	VelopDevices:  {action: "devicelist/GetDevices", service: "devicelist/DeviceList", login: true, since: map[int]int{3: 4}},
	VelopBackhaul: {action: "nodes/diagnostics/GetBackhaulInfo", service: "nodes/diagnostics/Diagnostics", login: true, since: map[int]int{1: 1, 2: 6}},
	VelopWiFi:     {action: "nodes/networkconnections/GetNodesWirelessNetworkConnections", service: "nodes/networkconnections/NodesNetworkConnections", login: true, since: map[int]int{1: 1, 2: 2}},
	VelopLAN:      {action: "router/GetLANSettings", service: "router/Router", login: true, since: map[int]int{1: 1}},
	VelopLeases:   {action: "router/GetDHCPClientLeases", service: "router/Router", login: true, since: map[int]int{1: 1}},
	VelopFirmware: {action: "nodes/firmwareupdate/GetFirmwareUpdateStatus", service: "nodes/firmwareupdate/FirmwareUpdate", login: true, since: map[int]int{1: 1}},
}

// loginPause is how long a refused password isn't tried again: a Velop locks
// its admin account after some wrong ones, for its owner too. Saving the
// source again makes a new reader, which tries at once.
const loginPause = time.Hour

// freshSignal is how old a node's look at a client may be to be believed.
const freshSignal = time.Hour

var (
	errVelopLogin = errors.New("the Velop refused the admin password; so it doesn't lock the admin account, it is tried again in an hour, or when you save the source with the right one")
	errVelopNode  = errors.New("this is one of the other nodes: give the address of the main (parent) node, usually the router's address")
)

// Velop reads one mesh, through its main node.
type Velop struct {
	common
	base, auth string
	hc         *http.Client
	now        func() time.Time

	mu      sync.Mutex
	refused time.Time
}

// NewVelop builds the collector from its config entry.
func NewVelop(c config.Velop, log *slog.Logger) (*Velop, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 15 * time.Second, AllowWrite: []string{"POST " + jnapPath}})
	if err != nil {
		return nil, err
	}
	return &Velop{common: common{name: c.Name, kind: KindVelop, host: u.Hostname()}, base: u.Scheme + "://" + u.Host,
		auth: "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:"+c.Password)), hc: hc, now: time.Now}, nil
}

// Collect implements collector.Collector.
func (c *Velop) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Velop) Parse(raw collector.Raw) (*collector.Snapshot, error) { return ParseVelop(c.name, raw) }

var trailingDigits = regexp.MustCompile(`^(.*?)(\d*)$`)

// velopServices maps each service the firmware offers to its newest version
// ("…/DeviceList4" → 4, no number = 1).
func velopServices(list []string) map[string]int {
	out := map[string]int{}
	for _, s := range list {
		m := trailingDigits.FindStringSubmatch(strings.TrimPrefix(s, jnapBase))
		n, err := strconv.Atoi(m[2])
		if err != nil {
			n = 1
		}
		out[m[1]] = max(out[m[1]], n)
	}
	return out
}

// name is the action as sent, in the newest version both sides know; "" when
// the firmware doesn't have it.
func (r velopRead) name(services map[string]int) string {
	best := 0
	for v, since := range r.since {
		if services[r.service] >= since {
			best = max(best, v)
		}
	}
	switch best {
	case 0:
		return ""
	case 1:
		return jnapBase + r.action
	}
	return jnapBase + r.action + strconv.Itoa(best)
}

// read sends one of velopReads and re-encodes the answer.
func (c *Velop) read(ctx context.Context, file string, services map[string]int) ([]byte, error) {
	r, ok := velopReads[file]
	if !ok {
		return nil, fmt.Errorf("velop: %s is not one of the reads Rackward sends", file)
	}
	action := r.name(services)
	if action == "" {
		return nil, errors.New("this firmware doesn't offer it")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+jnapPath, strings.NewReader("{}"))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-JNAP-Action", action)
	if r.login {
		req.Header.Set("X-JNAP-Authorization", c.auth)
	}
	body, _, err := httpx.Do(c.hc, req)
	if err != nil {
		return nil, err
	}
	var ans struct {
		Result string          `json:"result"`
		Output json.RawMessage `json:"output"`
	}
	if err := json.Unmarshal(body, &ans); err != nil || ans.Result == "" {
		return nil, errors.New("the answer isn't a Velop's (JNAP)")
	}
	switch ans.Result {
	case "OK":
	case "_ErrorUnauthorized", "ErrorInvalidAdminPassword", "ErrorPasswordCheckDelayed", "ErrorAdminAccountLocked":
		return nil, errVelopLogin
	case "ErrorDeviceNotInMasterMode":
		return nil, errVelopNode
	case "_ErrorUnknownAction":
		return nil, errors.New("this firmware doesn't offer it")
	default:
		return nil, fmt.Errorf("the Velop answered %s", ans.Result)
	}
	v := VelopWireType(file)
	if len(ans.Output) > 0 {
		if err := json.Unmarshal(ans.Output, v); err != nil {
			return nil, fmt.Errorf("the answer reads differently than expected: %w", err)
		}
	}
	if d, ok := v.(*velopDevices); ok {
		for i := range d.Devices {
			x := &d.Devices[i]
			x.Properties = slices.DeleteFunc(x.Properties, func(p velopProp) bool { return p.Name != velopUserName })
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	err = enc.Encode(v)
	return b.Bytes(), err
}

// velopUserName is the property with the name someone gave a device in the app.
const velopUserName = "userDeviceName"

// Fetch implements collector.Fetcher. What needs no login comes first, so a
// wrong address is found out before the password is sent anywhere.
func (c *Velop) Fetch(ctx context.Context) (collector.Raw, error) {
	c.mu.Lock()
	wait := !c.refused.IsZero() && c.now().Sub(c.refused) < loginPause
	c.mu.Unlock()
	if wait {
		return nil, fmt.Errorf("velop: %w", errVelopLogin)
	}
	raw := collector.Raw{}
	b, err := c.read(ctx, VelopInfo, map[string]int{"core/Core": 1})
	if err != nil {
		return nil, fmt.Errorf("velop: %w", err)
	}
	raw[VelopInfo] = b
	var in velopInfo
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, fmt.Errorf("velop: %w", err)
	}
	services := velopServices(in.Services)
	if velopReads[VelopDevices].name(services) == "" || services["nodes/diagnostics/Diagnostics"] == 0 {
		return nil, fmt.Errorf("velop: this Linksys (%s, firmware %s) isn't a Velop mesh Rackward can read", cmp.Or(in.ModelNumber, "unknown model"), cmp.Or(in.Firmware, "unknown"))
	}

	if b, err = c.read(ctx, VelopDevices, services); err != nil {
		if errors.Is(err, errVelopLogin) {
			c.mu.Lock()
			c.refused = c.now()
			c.mu.Unlock()
		}
		return nil, fmt.Errorf("velop: %w", err)
	}
	raw[VelopDevices] = b

	var missing []string
	for _, p := range []struct{ file, part string }{
		{VelopWAN, "wan"}, {VelopBackhaul, "mesh links"}, {VelopWiFi, "signal"}, {VelopLAN, "lan"},
		{VelopLeases, "leases"}, {VelopFirmware, "updates"},
	} {
		b, err := c.read(ctx, p.file, services)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("velop: %w", ctx.Err())
			}
			missing = append(missing, p.part+": "+err.Error())
			continue
		}
		raw[p.file] = b
	}
	stamp(raw, c.host, c.now(), missing)
	return raw, nil
}

// online says the mesh sees the device now.
func (d *velopDevice) online() bool { return len(d.Connections) > 0 }

// chosen is the name someone gave it in the app, "" for none.
func (d *velopDevice) chosen() string {
	for _, p := range d.Properties {
		if p.Name == velopUserName {
			return clean(p.Value)
		}
	}
	return ""
}

func (d *velopDevice) macs() []string {
	var out []string
	add := func(s string) {
		if m := model.MustMAC(s); m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	for _, x := range d.Interfaces {
		add(x.MAC)
	}
	for _, x := range d.Connections {
		add(x.MAC)
	}
	return out
}

// velopBand reads "2.4GHz", "5GHz", "6GHz".
func velopBand(s string) string {
	for _, b := range []string{model.Band24, model.Band5, model.Band6} {
		if strings.HasPrefix(s, b) {
			return b
		}
	}
	return ""
}

func velopTime(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}

// velopSeen is a node's last look at one client.
type velopSeen struct {
	node, band string
	signal     int
}

// ParseVelop is the registered parser.
func ParseVelop(name string, raw collector.Raw) (*collector.Snapshot, error) {
	part := func(file string, v any) (bool, error) {
		b, ok := raw[file]
		if !ok {
			return false, nil
		}
		if err := json.Unmarshal(b, v); err != nil {
			return false, fmt.Errorf("velop: %s: %w", file, err)
		}
		return true, nil
	}
	var (
		devs     velopDevices
		backhaul velopBackhaul
		seen     velopWiFi
		wan      velopWAN
		lan      velopLAN
		leases   velopLeases
		firmware velopFirmware
	)
	if ok, err := part(VelopDevices, &devs); err != nil || !ok {
		return nil, cmp.Or(err, errors.New("velop: no device list"))
	}
	have := map[string]bool{}
	for file, v := range map[string]any{VelopBackhaul: &backhaul, VelopWiFi: &seen, VelopWAN: &wan, VelopLAN: &lan,
		VelopLeases: &leases, VelopFirmware: &firmware} {
		ok, err := part(file, v)
		if err != nil {
			return nil, err
		}
		have[file] = ok
	}
	host, at, _ := readStamp(raw)

	var nodes, clients []*velopDevice
	var main *velopDevice
	for i := range devs.Devices {
		d := &devs.Devices[i]
		switch {
		case d.NodeType == "":
			clients = append(clients, d)
		case strings.EqualFold(d.NodeType, "Master") && main == nil:
			main = d
		case len(d.macs()) > 0:
			nodes = append(nodes, d)
		}
	}
	if main == nil {
		return nil, errors.New("velop: the mesh names no main node")
	}

	// The main node: the router, or in bridge mode one more access point.
	bridge := strings.EqualFold(wan.Type, "Bridge")
	in := &info{Vendor: "Linksys", Model: main.Model.Number, OS: "Linksys firmware", OSVersion: main.Unit.Firmware, Serial: main.Unit.Serial}
	mainMACs := main.macs()
	p := port{Name: "lan", Label: "LAN", Kind: model.IfEthernet, Up: true}
	if len(mainMACs) > 0 {
		p.MAC = mainMACs[0]
	}
	addr := addrOf(host)
	for _, x := range main.Connections { // the source's address may be a name
		addr = cmp.Or(addr, addrOf(x.IP))
	}
	if !bridge && have[VelopLAN] && lan.IP != "" {
		addr = withMask(lan.IP, strconv.Itoa(lan.Prefix))
	}
	if addr != "" {
		p.Addrs = []string{addr}
	}
	in.Ports = []port{p}
	if !bridge {
		velopRouting(in, addr, have, &lan, &wan, &leases)
	}

	inMesh := map[string]bool{} // nodes' own MACs
	for _, n := range append([]*velopDevice{main}, nodes...) {
		for _, m := range n.macs() {
			inMesh[m] = true
		}
	}
	for _, d := range clients {
		for _, x := range d.Connections {
			if !inMesh[model.MustMAC(x.MAC)] {
				// The mesh may know a device's connection and not its address (a camera on Wi-Fi).
				in.Neighbors = append(in.Neighbors, collector.Seen{MAC: x.MAC, IP: x.IP, Hostname: d.Name, Connected: true})
			}
		}
	}

	snap := build(name, KindVelop, raw, in)
	for i := range snap.Devices {
		if d := &snap.Devices[i]; d.Key == deviceKey {
			d.MayBeGuest = false
			d.MgmtIP = cmp.Or(d.MgmtIP, addrOf(addr))
			d.Name = cmp.Or(main.chosen(), clean(main.Name), name)
			for _, m := range append(mainMACs, model.MustMAC(wan.MAC)) {
				if m != "" && !slices.Contains(d.MACs, m) {
					d.MACs = append(d.MACs, m)
				}
			}
			if bridge {
				d.Kind = model.KindAP
			}
		}
	}
	if bridge {
		snap.Routers = nil
	}
	velopNodes(snap, main, nodes, clients, &backhaul, &seen, addr, at)
	velopUpdates(snap, name, main, nodes, &firmware)
	chosen := map[string]string{}
	for _, d := range clients {
		if n := d.chosen(); n != "" {
			for _, m := range d.macs() {
				chosen["client:"+m] = n
			}
		}
	}
	for i := range snap.Devices {
		if n := chosen[snap.Devices[i].Key]; n != "" {
			snap.Devices[i].Name, snap.Devices[i].NameRank = n, model.NameChosen
		}
	}
	snap.Sort()
	return snap, nil
}

// velopRouting is what the main node does as the router.
func velopRouting(in *info, addr string, have map[string]bool, lan *velopLAN, wan *velopWAN, leases *velopLeases) {
	n := model.Network{Name: "LAN", Role: model.RoleLAN, Address: addrOf(addr), CIDR: cidrOf(addr), Up: true}
	reserved := map[string]string{} // MAC → its reserved address
	if have[VelopLAN] && lan.DHCP {
		n.DHCPStart, n.DHCPEnd = addrOf(lan.Pool.First), addrOf(lan.Pool.Last)
		for _, r := range lan.Pool.Reservations {
			reserved[model.MustMAC(r.MAC)] = r.IP
		}
	}
	in.Networks = []model.Network{n}
	leased := map[string]bool{}
	for _, l := range leases.Leases {
		mac := model.MustMAC(l.MAC)
		if addrOf(l.IP) == "" {
			continue
		}
		leased[mac] = true
		in.Leases = append(in.Leases, model.Lease{Network: "LAN", IP: l.IP, MAC: mac, Hostname: clean(l.Name),
			Expires: velopTime(l.Expires), Static: mac != "" && reserved[mac] == l.IP})
	}
	if have[VelopLAN] && lan.DHCP {
		for _, r := range lan.Pool.Reservations {
			if mac := model.MustMAC(r.MAC); mac != "" && !leased[mac] && addrOf(r.IP) != "" {
				in.Leases = append(in.Leases, model.Lease{Network: "LAN", IP: r.IP, MAC: mac, Hostname: clean(r.Name), Static: true})
			}
		}
	}
	if !have[VelopWAN] || wan.Status == "" || strings.EqualFold(wan.Status, "Indeterminate") {
		return
	}
	up := strings.EqualFold(wan.Status, "Connected")
	ip := addrOf(wan.Connection.IP)
	in.Networks = append(in.Networks, model.Network{Name: "WAN", Role: model.RoleWAN, Address: ip, Gateway: addrOf(wan.Connection.Gateway), Up: up})
	g := gateway{Name: "WAN", Interface: "WAN", Address: ip, Status: model.HealthOK}
	if !up {
		g.Status, g.Reason = model.HealthDegraded, "internet connection "+strings.ToLower(wan.Status)
	}
	in.Gateways, in.GatewaysRead = []gateway{g}, true
}

// velopNodes adds the other nodes as access points, and who is on whose
// Wi-Fi. What is on a cable is left out: the mesh knows the node, not the
// port, and there may be a switch in between.
func velopNodes(snap *collector.Snapshot, main *velopDevice, nodes, clients []*velopDevice, backhaul *velopBackhaul,
	seen *velopWiFi, addr string, at time.Time) {
	key := map[string]string{main.ID: deviceKey} // node ID → device key
	byIP := map[string]string{}                  // address → node ID
	if a := addrOf(addr); a != "" {
		byIP[a] = main.ID
	}
	for _, x := range main.Connections {
		if a := addrOf(x.IP); a != "" {
			byIP[a] = main.ID
		}
	}
	for _, n := range nodes {
		macs := n.macs()
		k := "node:" + macs[0]
		key[n.ID] = k
		d := model.Device{Key: k, Kind: model.KindAP, Name: cmp.Or(n.chosen(), clean(n.Name), "Velop node"), Vendor: "Linksys",
			Model: n.Model.Number, OS: "Linksys firmware", OSVersion: n.Unit.Firmware, Serial: n.Unit.Serial, MACs: macs,
			Status: model.StatusDown, Source: KindVelop}
		if n.online() {
			d.Status = model.StatusUp
		}
		snap.Interfaces = append(snap.Interfaces, model.Interface{DeviceKey: k, Name: "lan", Label: "LAN", MAC: macs[0],
			Kind: model.IfEthernet, OperUp: n.online(), Source: KindVelop})
		for _, x := range n.Connections {
			a, err := netip.ParseAddr(x.IP)
			if err != nil {
				continue
			}
			ip := a.Unmap().String()
			byIP[ip] = n.ID
			if d.MgmtIP == "" {
				d.MgmtIP = ip
				snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: k, Interface: "lan", IP: ip, Source: KindVelop})
			}
		}
		snap.Devices = append(snap.Devices, d)
	}

	aps := map[string]*model.WiFiAP{}
	order := append([]*velopDevice{main}, nodes...)
	for _, n := range order {
		aps[n.ID] = &model.WiFiAP{DeviceKey: key[n.ID], Source: snap.Collector, Radios: []model.WiFiRadio{}, Clients: []model.WiFiClient{}}
	}
	// A node on the mesh's own Wi-Fi is on the node it reaches it through.
	for _, b := range backhaul.Devices {
		up := byIP[addrOf(b.ParentIP)]
		if !strings.EqualFold(b.Type, "Wireless") || key[b.ID] == "" || up == "" || up == b.ID {
			continue
		}
		c := model.WiFiClient{DeviceKey: key[b.ID], MAC: strings.TrimPrefix(key[b.ID], "node:"), SignalDBm: min(b.Wireless.RSSI, 0)}
		aps[up].Clients = append(aps[up].Clients, c)
	}

	last := map[string]velopSeen{}
	for _, n := range seen.Nodes {
		for _, x := range n.Connections {
			t := velopTime(x.Timestamp)
			if t == nil || at.IsZero() || at.Sub(*t).Abs() > freshSignal || key[n.ID] == "" {
				continue
			}
			last[model.MustMAC(x.MAC)] = velopSeen{node: n.ID, band: velopBand(x.Wireless.Band), signal: min(x.Wireless.Signal, 0)}
		}
	}
	known := map[string]bool{}
	for _, d := range snap.Devices {
		known[d.Key] = true
	}
	for _, d := range clients {
		kind := map[string]velopIface{}
		for _, x := range d.Interfaces {
			kind[model.MustMAC(x.MAC)] = x
		}
		for _, x := range d.Connections {
			mac := model.MustMAC(x.MAC)
			look, looked := last[mac]
			if mac == "" || !strings.EqualFold(kind[mac].Type, "Wireless") && !looked {
				continue
			}
			on := x.Parent
			if aps[on] == nil {
				on = look.node
			}
			if aps[on] == nil {
				continue
			}
			c := model.WiFiClient{MAC: mac, Band: velopBand(kind[mac].Band)}
			if look.node == on { // measured by the node it is on now
				c.Band, c.SignalDBm = cmp.Or(look.band, c.Band), look.signal
			}
			if known["client:"+mac] {
				c.DeviceKey = "client:" + mac
			}
			aps[on].Clients = append(aps[on].Clients, c)
		}
	}
	for _, n := range order {
		ap := aps[n.ID]
		slices.SortFunc(ap.Clients, func(a, b model.WiFiClient) int { return strings.Compare(a.MAC, b.MAC) })
		snap.WiFi = append(snap.WiFi, *ap)
	}
}

// velopUpdates is each node's firmware and the newer one it found, if any.
func velopUpdates(snap *collector.Snapshot, name string, main *velopDevice, nodes []*velopDevice, fw *velopFirmware) {
	for _, f := range fw.Nodes {
		for _, n := range append([]*velopDevice{main}, nodes...) {
			if n.ID != f.ID || n.Unit.Firmware == "" {
				continue
			}
			u := model.UpdateInfo{DeviceKey: deviceKey, Source: name, Product: "Linksys firmware", Current: n.Unit.Firmware, Checked: velopTime(f.Checked)}
			if n != main {
				u.DeviceKey = "node:" + n.macs()[0]
			}
			if f.Available != nil {
				u.Latest = f.Available.Version
			}
			snap.Updates = append(snap.Updates, u)
		}
	}
}
