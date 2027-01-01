package router

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/model"
)

// KindGenieACS is a router managed over TR-069, read from what the GenieACS
// server it reports to has stored (decision 0203).
const KindGenieACS = "genieacs"

const (
	// GenieDevice is the raw file: the router's parameters, secrets masked.
	GenieDevice = "device.json"
	// ConfigGenieACS names the config shown on the device page.
	ConfigGenieACS = "TR-069 configuration"

	rootTR098 = "InternetGatewayDevice"
	rootTR181 = "Device"
)

// GenieACS reads one router from a GenieACS server's API, with GETs of
// /devices only: every change GenieACS can make is another method.
type GenieACS struct {
	common
	base, device string
	hc           *http.Client
	now          func() time.Time
}

// NewGenieACS builds the collector from its config entry.
func NewGenieACS(c config.GenieACS, log *slog.Logger) (*GenieACS, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 20 * time.Second}
	if c.Username != "" {
		o.Auth = func(r *http.Request) { r.SetBasicAuth(c.Username, c.Password) }
	}
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	return &GenieACS{common: common{name: c.Name, kind: KindGenieACS, host: u.Hostname()},
		base: u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), device: strings.TrimSpace(c.DeviceID), hc: hc, now: time.Now}, nil
}

// Collect implements collector.Collector.
func (c *GenieACS) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *GenieACS) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseGenieACS(c.name, raw)
}

// devices sends one query to GET /devices/.
func (c *GenieACS) devices(ctx context.Context, q url.Values) ([]map[string]any, error) {
	body, err := httpx.Get(ctx, c.hc, c.base+"/devices/?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("genieacs: %w", err)
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var out []map[string]any
	if err := d.Decode(&out); err != nil {
		return nil, fmt.Errorf("genieacs: %s didn't answer like GenieACS's API (usually port 7557, not the web page on 3000 or the router port 7547): %w", c.base, err)
	}
	return out, nil
}

// Fetch implements collector.Fetcher.
func (c *GenieACS) Fetch(ctx context.Context) (collector.Raw, error) {
	id := c.device
	if id == "" {
		list, err := c.devices(ctx, url.Values{"projection": {"_id"}, "limit": {"20"}})
		if err != nil {
			return nil, err
		}
		var ids []string
		for _, d := range list {
			if s, _ := d["_id"].(string); s != "" {
				ids = append(ids, s)
			}
		}
		switch len(ids) {
		case 0:
			return nil, errors.New("genieacs: no router has reported to GenieACS yet: check the ACS address in the router's TR-069 settings")
		case 1:
			id = ids[0]
		default:
			slices.Sort(ids)
			return nil, fmt.Errorf("genieacs: GenieACS has several devices, fill in the device ID of one: %s", strings.Join(ids, ", "))
		}
	}
	query, err := json.Marshal(map[string]string{"_id": id})
	if err != nil {
		return nil, err
	}
	list, err := c.devices(ctx, url.Values{"query": {string(query)}})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("genieacs: GenieACS has no device with the ID %q", id)
	}
	dev, err := genieFlatten(list[0])
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(dev)
	if err != nil {
		return nil, err
	}
	raw := collector.Raw{GenieDevice: b}
	// No host: the source's address is GenieACS's, not the router's.
	stamp(raw, "", c.now(), nil)
	return raw, nil
}

// genieSecret matches the names of parameters that hold a secret, standard
// (KeyPassphrase, PreSharedKey, WEPKey, SAEPassphrase, Password) or a vendor's.
var genieSecret = regexp.MustCompile(`(?i:passw|passphrase|passwd|pwd|psk|secret|token|community|credential|private_?key|shared_?key|wep_?key|wpa_?key|key$)|PIN$|Pin$|Pass$`)

// genieNamed are parameters whose values people chose.
var genieNamed = regexp.MustCompile(`(?i:ssid|hostname|username|description|serialnumber|alias|domainname)$`)

// genieFlatten turns GenieACS's nested document into a genieDevice.
func genieFlatten(doc map[string]any) (*genieDevice, error) {
	str := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
	ident, _ := doc["_deviceId"].(map[string]any)
	d := &genieDevice{ID: str(doc, "_id"), LastInform: genieTime(doc["_lastInform"]),
		Manufacturer: str(ident, "_Manufacturer"), ProductClass: str(ident, "_ProductClass"), Serial: str(ident, "_SerialNumber")}
	for _, r := range []string{rootTR098, rootTR181} {
		if root, ok := doc[r].(map[string]any); ok {
			d.Root = r
			genieWalk(d, "", root)
			break
		}
	}
	if d.Root == "" {
		return nil, fmt.Errorf("genieacs: GenieACS has no parameters of %s yet: wait for the router's next inform", d.ID)
	}
	slices.SortFunc(d.Params, func(a, b genieParam) int { return strings.Compare(a.Path, b.Path) })
	return d, nil
}

func genieWalk(d *genieDevice, prefix string, m map[string]any) {
	for k, v := range m {
		child, ok := v.(map[string]any)
		if !ok || strings.HasPrefix(k, "_") {
			continue
		}
		p := genieParam{Path: prefix + k}
		p.Writable, _ = child["_writable"].(bool)
		val, leaf := child["_value"]
		if !leaf {
			if obj, _ := child["_object"].(bool); !obj && child["_type"] != nil {
				d.Params = append(d.Params, p) // known, its value never read
				continue
			}
			p.Object = true
			d.Params = append(d.Params, p)
			genieWalk(d, p.Path+".", child)
			continue
		}
		p.At = genieTime(child["_timestamp"])
		typ, _ := child["_type"].(string)
		s := ""
		if t := genieTime(val); typ == "xsd:dateTime" && t != nil {
			s = t.UTC().Format(time.RFC3339)
		} else if val != nil {
			s = fmt.Sprint(val)
		}
		switch {
		case typ != "xsd:boolean" && genieSecret.MatchString(k):
			p.Value, p.Masked = configs.Mask(p.Path, s), s != ""
		case genieNamed.MatchString(k):
			p.Name = s
		default:
			p.Value = s
		}
		d.Params = append(d.Params, p)
	}
}

// genieTime reads a time as GenieACS writes it: ISO 8601, or milliseconds.
func genieTime(v any) *time.Time {
	switch x := v.(type) {
	case string:
		if t, err := time.Parse(time.RFC3339, x); err == nil {
			return &t
		}
	case json.Number:
		if ms, err := x.Int64(); err == nil && ms > 0 {
			t := time.UnixMilli(ms).UTC()
			return &t
		}
	}
	return nil
}

// genieNode is a place in the parameter tree. A nil node is an absent one:
// every method works on it.
type genieNode struct {
	path string // without the root
	p    genieParam
	kids map[string]*genieNode
}

func genieTree(params []genieParam) *genieNode {
	root := &genieNode{kids: map[string]*genieNode{}}
	for _, p := range params {
		n := root
		for _, part := range strings.Split(p.Path, ".") {
			k := n.kids[part]
			if k == nil {
				k = &genieNode{path: strings.TrimPrefix(n.path+"."+part, "."), kids: map[string]*genieNode{}}
				n.kids[part] = k
			}
			n = k
		}
		n.p = p
	}
	return root
}

func (n *genieNode) at(path string) *genieNode {
	for _, part := range strings.Split(path, ".") {
		if n == nil {
			return nil
		}
		n = n.kids[part]
	}
	return n
}

// get is the first of these parameters that has a value.
func (n *genieNode) get(paths ...string) string {
	for _, p := range paths {
		if x := n.at(p); x != nil {
			if v := strings.TrimSpace(cmp.Or(x.p.Value, x.p.Name)); v != "" {
				return v
			}
		}
	}
	return ""
}

func (n *genieNode) num(path string) int {
	i, _ := strconv.Atoi(n.get(path))
	return i
}

func genieTrue(s string) bool { return s == "1" || strings.EqualFold(s, "true") }

// on reports a boolean, or def when the router doesn't say.
func (n *genieNode) on(path string, def bool) bool {
	if v := n.get(path); v != "" {
		return genieTrue(v)
	}
	return def
}

// list is a multi-instance object's instances, by number.
func (n *genieNode) list(path string) []*genieNode {
	x := n.at(path)
	if x == nil {
		return nil
	}
	var ids []int
	for k := range x.kids {
		if i, err := strconv.Atoi(k); err == nil {
			ids = append(ids, i)
		}
	}
	slices.Sort(ids)
	out := make([]*genieNode, 0, len(ids))
	for _, i := range ids {
		out = append(out, x.kids[strconv.Itoa(i)])
	}
	return out
}

func (n *genieNode) index() string { return n.path[strings.LastIndex(n.path, ".")+1:] }

// genieWiFi is one Wi-Fi network: where its settings are, and who is on it.
type genieWiFi struct {
	label                             string
	enable, ssid, password, channel   *genieNode
	bssid, band                       string
	up                                bool
	clients                           []*genieNode
	clientMAC, clientSignal           []string
	clientDown, clientUp, clientState string
}

// genieRead is one parse of a router.
type genieRead struct {
	root   *genieNode
	in     *info
	at     time.Time
	maxAge time.Duration
	radios []model.WiFiRadio
	wifi   []genieWiFi
	names  map[string]bool
}

// fresh reports whether a value was read from the router recently enough to
// say what is so now.
func (g *genieRead) fresh(n *genieNode) bool {
	return n != nil && n.p.At != nil && (g.at.IsZero() || g.at.Sub(*n.p.At) <= g.maxAge)
}

// port adds an interface under a name no other one has.
func (g *genieRead) port(p port) string {
	name := p.Name
	for i := 2; g.names[p.Name]; i++ {
		p.Name = fmt.Sprintf("%s-%d", name, i)
	}
	g.names[p.Name] = true
	g.in.Ports = append(g.in.Ports, p)
	return p.Name
}

func (g *genieRead) missing(ok bool, part string) {
	if !ok {
		g.in.Missing = append(g.in.Missing, part+": GenieACS has no such parameters stored for this router (setup guide §5h: the provision script)")
	}
}

// ParseGenieACS is the registered parser.
func ParseGenieACS(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var d genieDevice
	if err := json.Unmarshal(raw[GenieDevice], &d); err != nil {
		return nil, fmt.Errorf("genieacs: %s: %w", GenieDevice, err)
	}
	_, at, _ := readStamp(raw)
	root := genieTree(d.Params)
	di := root.at("DeviceInfo")
	in := &info{Vendor: cmp.Or(di.get("Manufacturer"), d.Manufacturer), Model: cmp.Or(di.get("ModelName"), di.get("ProductClass"), d.ProductClass),
		OS: "Firmware", OSVersion: di.get("SoftwareVersion"), Serial: cmp.Or(di.get("SerialNumber"), d.Serial)}
	// A router reports every inform interval; three missed ones is silence.
	interval := time.Duration(root.at("ManagementServer").num("PeriodicInformInterval")) * time.Second
	if interval <= 0 {
		interval = 8 * time.Hour
	}
	g := &genieRead{root: root, in: in, at: at, maxAge: max(3*interval, time.Hour), names: map[string]bool{}}
	silent := d.LastInform == nil || !at.IsZero() && at.Sub(*d.LastInform) > g.maxAge

	if d.Root == rootTR098 {
		g.tr098()
	} else {
		g.tr181()
	}
	if silent {
		last := "never"
		if d.LastInform != nil {
			last = d.LastInform.UTC().Format("2006-01-02 15:04 UTC")
		}
		in.Missing = append(in.Missing, "current state: the router last reported to GenieACS "+last+"; what is shown is from then")
		in.Neighbors, in.Gateways, in.GatewaysRead = nil, nil, false
	}

	snap := build(name, KindGenieACS, raw, in)
	mgmt := genieMgmt(root, in)
	for i := range snap.Devices {
		if snap.Devices[i].Key == deviceKey {
			snap.Devices[i].MgmtIP = mgmt
			if silent {
				snap.Devices[i].Status = model.StatusUnknown
			}
		}
	}
	if !silent {
		g.addWiFi(snap)
	}
	text, masked := g.config(&d)
	snap.Configs = append(snap.Configs, model.ConfigFile{DeviceKey: deviceKey, Source: name, Name: ConfigGenieACS, Format: "ini", Ext: ".txt",
		Content: text, Masked: masked})
	return snap, nil
}

// genieMgmt is the router's own address: the one GenieACS calls it back on
// when that is a private one, else its first LAN address.
func genieMgmt(root *genieNode, in *info) string {
	if u, err := url.Parse(root.get("ManagementServer.ConnectionRequestURL")); err == nil {
		if a, err := netip.ParseAddr(u.Hostname()); err == nil && a.IsPrivate() {
			return a.Unmap().String()
		}
	}
	for _, n := range in.Networks {
		if n.Role == model.RoleLAN && n.Address != "" {
			return n.Address
		}
	}
	return ""
}

func genieAddr(s string) string {
	if a := addrOf(s); a != "0.0.0.0" && a != "::" {
		return a
	}
	return ""
}

func genieBand(s string, channel int) string {
	switch {
	case strings.HasPrefix(s, "2.4"):
		return model.Band24
	case strings.HasPrefix(s, "5"):
		return model.Band5
	case strings.HasPrefix(s, "6"):
		return model.Band6
	case channel >= 1 && channel <= 14:
		return model.Band24
	case channel >= 32 && channel <= 177:
		return model.Band5
	}
	return ""
}

// lease adds a lease with an address; one entry per address and MAC.
func (g *genieRead) lease(l model.Lease) {
	l.IP, l.MAC = genieAddr(l.IP), model.MustMAC(l.MAC)
	if l.IP == "" || l.MAC == "" {
		return
	}
	for i := range g.in.Leases {
		if x := &g.in.Leases[i]; x.Key() == l.Key() {
			x.Static, x.Hostname = x.Static || l.Static, cmp.Or(x.Hostname, l.Hostname)
			if x.Expires == nil {
				x.Expires = l.Expires
			}
			return
		}
	}
	g.in.Leases = append(g.in.Leases, l)
}

// expires reads LeaseTimeRemaining: seconds from when it was read (TR-098),
// or a time (TR-181). Nil when it never expires or isn't said.
func genieExpires(n *genieNode) *time.Time {
	x := n.at("LeaseTimeRemaining")
	if x == nil {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, x.p.Value); err == nil && t.Year() > 1970 {
		return &t
	}
	if s, err := strconv.Atoi(x.p.Value); err == nil && s > 0 && x.p.At != nil {
		t := x.p.At.Add(time.Duration(s) * time.Second)
		return &t
	}
	return nil
}

// hosts reads a Hosts.Host table: who is there now, and the leases.
func (g *genieRead) hosts(list []*genieNode, network string) {
	for _, h := range list {
		mac, ip, name := h.get("MACAddress", "PhysAddress"), genieAddr(h.get("IPAddress", "IPv4Address.1.IPAddress")), clean(h.get("HostName"))
		if h.on("Active", false) && g.fresh(h.at("Active")) {
			g.in.Neighbors = append(g.in.Neighbors, collector.Seen{MAC: mac, IP: ip, Hostname: name, Connected: true})
		}
		if strings.EqualFold(h.get("AddressSource"), "DHCP") || h.get("DHCPClient") != "" {
			g.lease(model.Lease{Network: network, IP: ip, MAC: mac, Hostname: name, Expires: genieExpires(h)})
		}
	}
}

func (g *genieRead) forwards(list []*genieNode, wan func(*genieNode) string) {
	for _, m := range list {
		f := model.Forward{Name: m.get("PortMappingDescription", "Description"), Interface: wan(m), ExtPort: m.get("ExternalPort"),
			FromNet: genieAddr(m.get("RemoteHost")), IntIP: m.get("InternalClient"), IntPort: m.get("InternalPort"),
			Protocol: strings.ToLower(cmp.Or(m.get("PortMappingProtocol", "Protocol"), "any")),
			Enabled:  genieTrue(m.get("PortMappingEnabled", "Enable"))}
		if f.IntIP == "" {
			continue
		}
		if end := m.num("ExternalPortEndRange"); end > m.num("ExternalPort") {
			f.ExtPort += "-" + strconv.Itoa(end)
		}
		if f.ExtPort == "0" { // every port
			f.ExtPort = "1-65535"
		}
		if f.IntPort == "0" || f.IntPort == f.ExtPort {
			f.IntPort = ""
		}
		switch f.Protocol {
		case "tcp", "udp", "any":
		default: // "TCP AND UDP", "BOTH", "TCP/UDP"
			f.Protocol = "tcp/udp"
		}
		g.in.Forwards = append(g.in.Forwards, f)
	}
}

// gateway adds a WAN connection's state, when it is recent.
func (g *genieRead) gateway(name, iface, addr string, up bool, status string, from *genieNode) {
	if !g.fresh(from) {
		return
	}
	x := gateway{Name: name, Interface: iface, Address: addr, Status: model.HealthOK}
	if !up {
		x.Status, x.Reason = model.HealthDegraded, "internet connection "+strings.ToLower(cmp.Or(status, "down"))
	}
	g.in.Gateways, g.in.GatewaysRead = append(g.in.Gateways, x), true
}

// tr098 reads the InternetGatewayDevice model.
func (g *genieRead) tr098() {
	var hosts, forwards bool
	for _, l := range g.root.list("LANDevice") {
		network := "LAN"
		if l.index() != "1" {
			network += " " + l.index()
		}
		cfg := l.at("LANHostConfigManagement")
		for i, ip := range cfg.list("IPInterface") {
			a := genieAddr(ip.get("IPInterfaceIPAddress"))
			if a == "" || !ip.on("Enable", true) {
				continue
			}
			full := withMask(a, ip.get("IPInterfaceSubnetMask"))
			n := model.Network{Name: network, Role: model.RoleLAN, Address: a, CIDR: cidrOf(full), Up: true}
			if i > 0 {
				n.Name += " (" + ip.index() + ")"
			} else if cfg.on("DHCPServerEnable", false) {
				n.DHCPStart, n.DHCPEnd = genieAddr(cfg.get("MinAddress")), genieAddr(cfg.get("MaxAddress"))
			}
			n.Interface = g.port(port{Name: "lan" + l.index(), Label: n.Name, Kind: model.IfBridge, Up: true, Addrs: []string{full}})
			g.in.Networks = append(g.in.Networks, n)
		}
		for _, s := range cfg.list("DHCPStaticAddress") {
			if s.on("Enable", true) {
				g.lease(model.Lease{Network: network, IP: s.get("Yiaddr"), MAC: s.get("Chaddr"), Static: true})
			}
		}
		for _, e := range l.list("LANEthernetInterfaceConfig") {
			up := strings.EqualFold(e.get("Status"), "Up")
			g.port(port{Name: cmp.Or(e.get("Name"), "eth"+e.index()), Label: "LAN " + e.index(), MAC: e.get("MACAddress"), Kind: model.IfEthernet, Up: up})
		}
		hosts = hosts || l.at("Hosts") != nil
		g.hosts(l.list("Hosts.Host"), network)
		g.wlan098(l.list("WLANConfiguration"))
	}
	for _, w := range g.root.list("WANDevice") {
		if e := w.at("WANEthernetInterfaceConfig"); e != nil {
			g.port(port{Name: "wan" + w.index(), Label: "WAN", MAC: e.get("MACAddress"), Kind: model.IfEthernet, Up: strings.EqualFold(e.get("Status"), "Up")})
		}
		for _, cd := range w.list("WANConnectionDevice") {
			for _, c := range append(cd.list("WANIPConnection"), cd.list("WANPPPConnection")...) {
				forwards = forwards || c.at("PortMapping") != nil
				status := c.get("ConnectionStatus")
				if !c.on("Enable", true) || strings.Contains(strings.ToLower(c.get("ConnectionType")), "bridged") ||
					status == "" || strings.EqualFold(status, "Unconfigured") {
					continue
				}
				up := strings.EqualFold(status, "Connected")
				a := genieAddr(c.get("ExternalIPAddress"))
				p := port{Name: cmp.Or(c.get("Name"), "wan-"+w.index()+"."+cd.index()+"."+c.index()), Label: "WAN", MAC: c.get("MACAddress"), Kind: model.IfVirtual, Up: up}
				if a != "" {
					p.Addrs = []string{withMask(a, c.get("SubnetMask"))}
				}
				name := g.port(p)
				g.in.Networks = append(g.in.Networks, model.Network{Name: name, Interface: name, Role: model.RoleWAN, Address: a,
					Gateway: genieAddr(c.get("DefaultGateway", "RemoteIPAddress")), Up: up})
				g.gateway(name, name, a, up, status, c.at("ConnectionStatus"))
				g.forwards(c.list("PortMapping"), func(*genieNode) string { return name })
			}
		}
	}
	g.parts(hosts, forwards)
}

func (g *genieRead) wlan098(list []*genieNode) {
	seen := map[string]bool{}
	for _, w := range list {
		ch := w.num("Channel")
		band := genieBand(w.get("OperatingFrequencyBand", "X_HW_RFBand"), ch)
		if std := strings.ToLower(w.get("Standard")); band == "" && std != "" {
			switch {
			case strings.HasPrefix(std, "a"): // a, ac
				band = model.Band5
			case strings.HasPrefix(std, "b"), strings.HasPrefix(std, "g"):
				band = model.Band24
			}
		}
		up := w.on("Enable", false) && !strings.EqualFold(w.get("Status"), "Disabled")
		// Every SSID is a WLANConfiguration; those of one band share its radio.
		if up && band != "" && !seen[band] {
			seen[band] = true
			g.radios = append(g.radios, model.WiFiRadio{Band: band, Name: "wlan" + w.index(), Channel: ch})
		}
		pass := w.at("KeyPassphrase")
		for _, p := range []string{"PreSharedKey.1.KeyPassphrase", "PreSharedKey.1.PreSharedKey"} {
			if x := w.at(p); x != nil && (pass == nil || !pass.p.Writable && x.p.Writable) {
				pass = x
			}
		}
		g.wifi = append(g.wifi, genieWiFi{label: "Wi-Fi " + w.index(), enable: w.at("Enable"), ssid: w.at("SSID"), password: pass, channel: w.at("Channel"),
			bssid: w.get("BSSID"), band: band, up: up, clients: w.list("AssociatedDevice"),
			clientMAC: []string{"AssociatedDeviceMACAddress"}, clientSignal: []string{"SignalStrength", "AssociatedDeviceRssi", "X_HW_RSSI"}})
		g.port(port{Name: "wlan" + w.index(), Label: w.get("SSID"), MAC: w.get("BSSID"), Kind: model.IfWireless, Up: up})
	}
}

// genieRef is the path another parameter names ("Device.IP.Interface.1.").
func genieRef(s string) string {
	s, _, _ = strings.Cut(s, ",")
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), rootTR181+"."), ".")
}

// tr181 reads the Device model.
func (g *genieRead) tr181() {
	for _, e := range g.root.list("Ethernet.Interface") {
		p := port{Name: cmp.Or(e.get("Name"), "eth"+e.index()), Label: "LAN " + e.index(), MAC: e.get("MACAddress"), Kind: model.IfEthernet,
			Up: strings.EqualFold(e.get("Status"), "Up")}
		if e.on("Upstream", false) {
			p.Label = "WAN"
		}
		if p.Up {
			p.SpeedMbps = max(e.num("CurrentBitRate"), 0)
		}
		g.port(p)
	}

	// The WAN is where the default route goes; without one, what NAT is on.
	gateways := map[string]string{} // interface → next hop
	for _, r := range g.root.list("Routing.Router") {
		for _, f := range r.list("IPv4Forwarding") {
			if ifc := genieRef(f.get("Interface")); ifc != "" && f.on("Enable", true) && genieAddr(f.get("DestIPAddress")) == "" {
				gateways[ifc] = genieAddr(f.get("GatewayIPAddress"))
			}
		}
	}
	if len(gateways) == 0 {
		for _, n := range g.root.list("NAT.InterfaceSetting") {
			if ifc := genieRef(n.get("Interface")); ifc != "" && n.on("Enable", false) {
				gateways[ifc] = ""
			}
		}
	}
	pools := map[string]*genieNode{}
	for _, p := range g.root.list("DHCPv4.Server.Pool") {
		if p.on("Enable", false) {
			pools[genieRef(p.get("Interface"))] = p
		}
	}
	names := map[string]string{} // IP interface → network
	for _, x := range g.root.list("IP.Interface") {
		if !x.on("Enable", true) || x.on("Loopback", false) || strings.EqualFold(x.get("Type"), "Loopback") {
			continue
		}
		status := x.get("Status")
		up := strings.EqualFold(status, "Up")
		n := model.Network{Name: cmp.Or(x.get("Name"), "ip"+x.index()), Role: model.RoleOther, Up: up}
		hop, wan := gateways[x.path]
		pool := pools[x.path]
		p := port{Name: n.Name, Kind: model.IfVirtual, Up: up}
		for _, a := range x.list("IPv4Address") {
			ip := genieAddr(a.get("IPAddress"))
			if ip == "" || !a.on("Enable", true) {
				continue
			}
			full := withMask(ip, a.get("SubnetMask"))
			p.Addrs = append(p.Addrs, full)
			if n.Address == "" {
				n.Address, n.CIDR = ip, cidrOf(full)
			}
		}
		if !wan && n.Address == "" {
			continue
		}
		private := false
		if a, err := netip.ParseAddr(n.Address); err == nil {
			private = a.IsPrivate()
		}
		switch {
		case wan:
			n.Role, n.CIDR, n.Gateway, p.Label = model.RoleWAN, "", hop, "WAN"
		case pool != nil || private:
			n.Role, p.Kind = model.RoleLAN, model.IfBridge
		}
		if pool != nil {
			n.DHCPStart, n.DHCPEnd = genieAddr(pool.get("MinAddress")), genieAddr(pool.get("MaxAddress"))
		}
		n.Interface = g.port(p)
		names[x.path] = n.Name
		g.in.Networks = append(g.in.Networks, n)
		if wan {
			why := status
			if up && n.Address == "" {
				why = "has no address"
			}
			g.gateway(n.Name, n.Interface, n.Address, up && n.Address != "", why, x.at("Status"))
		}
	}
	for ifc, p := range pools {
		for _, s := range p.list("StaticAddress") {
			if s.on("Enable", true) {
				g.lease(model.Lease{Network: names[ifc], IP: s.get("Yiaddr"), MAC: s.get("Chaddr"), Static: true})
			}
		}
		for _, c := range p.list("Client") {
			for _, a := range c.list("IPv4Address") {
				g.lease(model.Lease{Network: names[ifc], IP: a.get("IPAddress"), MAC: c.get("Chaddr"), Expires: genieExpires(a)})
			}
		}
	}
	g.hosts(g.root.list("Hosts.Host"), "")
	g.forwards(g.root.list("NAT.PortMapping"), func(m *genieNode) string {
		return names[genieRef(m.get("Interface"))]
	})
	g.wifi181()
	g.parts(g.root.at("Hosts") != nil, g.root.at("NAT.PortMapping") != nil)
}

func (g *genieRead) wifi181() {
	radios := map[string]*genieNode{}
	for _, r := range g.root.list("WiFi.Radio") {
		radios[r.path] = r
		ch := r.num("Channel")
		if band := genieBand(r.get("OperatingFrequencyBand"), ch); band != "" && r.on("Enable", false) {
			w, _ := strconv.Atoi(strings.TrimSuffix(r.get("CurrentOperatingChannelBandwidth", "OperatingChannelBandwidth"), "MHz"))
			g.radios = append(g.radios, model.WiFiRadio{Band: band, Name: cmp.Or(r.get("Name"), "radio"+r.index()), Channel: ch, WidthMHz: w})
		}
	}
	aps := map[string]*genieNode{}
	for _, a := range g.root.list("WiFi.AccessPoint") {
		aps[genieRef(a.get("SSIDReference"))] = a
	}
	for _, s := range g.root.list("WiFi.SSID") {
		r, a := radios[genieRef(s.get("LowerLayers"))], aps[s.path]
		var pass *genieNode
		for _, k := range []string{"KeyPassphrase", "PreSharedKey", "SAEPassphrase"} {
			if x := a.at("Security." + k); x != nil && (pass == nil || !pass.p.Writable && x.p.Writable) {
				pass = x
			}
		}
		up := s.on("Enable", false) && (s.get("Status") == "" || strings.EqualFold(s.get("Status"), "Up"))
		g.wifi = append(g.wifi, genieWiFi{label: "Wi-Fi " + s.index(), enable: s.at("Enable"), ssid: s.at("SSID"), password: pass, channel: r.at("Channel"),
			bssid: s.get("BSSID"), band: genieBand(r.get("OperatingFrequencyBand"), r.num("Channel")), up: up, clients: a.list("AssociatedDevice"),
			clientMAC: []string{"MACAddress"}, clientSignal: []string{"SignalStrength"},
			clientDown: "LastDataDownlinkRate", clientUp: "LastDataUplinkRate", clientState: "Active"})
		g.port(port{Name: cmp.Or(s.get("Name"), "wlan"+s.index()), Label: s.get("SSID"), MAC: s.get("BSSID", "MACAddress"), Kind: model.IfWireless, Up: up})
	}
}

// parts says which parts of a router GenieACS knows nothing of.
func (g *genieRead) parts(hosts, forwards bool) {
	var lan, wan bool
	for _, n := range g.in.Networks {
		lan, wan = lan || n.Role == model.RoleLAN, wan || n.Role == model.RoleWAN
	}
	g.missing(wan, "internet connection")
	g.missing(lan, "LAN")
	g.missing(hosts, "connected devices")
	g.missing(forwards, "port forwards")
	g.missing(len(g.wifi) > 0, "Wi-Fi")
}

// addWiFi adds the radios and who is on them.
func (g *genieRead) addWiFi(snap *collector.Snapshot) {
	if len(g.radios) == 0 {
		return
	}
	known := map[string]bool{}
	for _, d := range snap.Devices {
		known[d.Key] = true
	}
	ap := model.WiFiAP{DeviceKey: deviceKey, Source: snap.Collector, Radios: g.radios, Clients: []model.WiFiClient{}}
	seen := map[string]bool{}
	for _, w := range g.wifi {
		for _, c := range w.clients {
			mac := model.MustMAC(c.get(w.clientMAC...))
			if mac == "" || seen[mac] || !g.fresh(c.at(w.clientMAC[0])) || w.clientState != "" && !c.on(w.clientState, true) {
				continue
			}
			seen[mac] = true
			x := model.WiFiClient{MAC: mac, Band: w.band}
			if s, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(c.get(w.clientSignal...), "dBm"))); err == nil && s < 0 {
				x.SignalDBm = s
			}
			if w.clientDown != "" { // kbit/s
				x.TxMbps, x.RxMbps = float64(c.num(w.clientDown))/1000, float64(c.num(w.clientUp))/1000
			}
			if known["client:"+mac] {
				x.DeviceKey = "client:" + mac
			}
			for i := range ap.Radios {
				if ap.Radios[i].Band == w.band {
					ap.Radios[i].Clients++
					x.Channel = ap.Radios[i].Channel
					break
				}
			}
			ap.Clients = append(ap.Clients, x)
		}
	}
	slices.SortFunc(ap.Clients, func(a, b model.WiFiClient) int { return strings.Compare(a.MAC, b.MAC) })
	snap.WiFi = append(snap.WiFi, ap)
}

// config renders what the router lets GenieACS set, and which Wi-Fi settings
// are among it. Only writable parameters: they are the configuration. The
// rest are states and counters, which would be a change on every read.
func (g *genieRead) config(d *genieDevice) (string, int) {
	var b strings.Builder
	mdl := "TR-181 (Device)"
	if d.Root == rootTR098 {
		mdl = "TR-098 (InternetGatewayDevice)"
	}
	fmt.Fprintf(&b, "[Capabilities]\nData model = %s\nReboot = not verified (a TR-069 command, not a parameter)\n", mdl)
	if len(g.wifi) == 0 {
		b.WriteString("Wi-Fi = not reported\n")
	}
	for _, w := range g.wifi {
		for _, c := range []struct {
			what string
			n    *genieNode
		}{{"on/off", w.enable}, {"name (SSID)", w.ssid}, {"password", w.password}, {"channel", w.channel}} {
			state := "not reported"
			if c.n != nil {
				state = "read-only"
				if c.n.p.Writable {
					state = "writable"
				}
				state += " (" + d.Root + "." + c.n.path + ")"
			}
			fmt.Fprintf(&b, "%s %s = %s\n", w.label, c.what, state)
		}
	}
	masked := 0
	section := ""
	var walk func(n *genieNode)
	walk = func(n *genieNode) {
		keys := make([]string, 0, len(n.kids))
		for k := range n.kids {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int {
			x, e1 := strconv.Atoi(a)
			y, e2 := strconv.Atoi(b)
			if e1 == nil && e2 == nil {
				return cmp.Compare(x, y)
			}
			return strings.Compare(a, b)
		})
		for _, k := range keys { // an object's own parameters first
			x := n.kids[k]
			// ParameterKey is the ACS's own mark, new with each of its writes.
			if x.p.Object || len(x.kids) > 0 || !x.p.Writable || k == "ParameterKey" {
				continue
			}
			if section != n.path || section == "" {
				section = n.path
				fmt.Fprintf(&b, "\n[%s]\n", strings.TrimSuffix(d.Root+"."+n.path, "."))
			}
			v := strings.NewReplacer("\r", "", "\n", `\n`).Replace(cmp.Or(x.p.Value, x.p.Name))
			fmt.Fprintf(&b, "%s = %s\n", k, v)
			if x.p.Masked {
				masked++
			}
		}
		for _, k := range keys {
			if x := n.kids[k]; len(x.kids) > 0 {
				walk(x)
			}
		}
	}
	walk(g.root)
	return b.String(), masked
}
