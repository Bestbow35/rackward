package router

import (
	"bytes"
	"context"
	"encoding/binary"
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

// OpenWrt raw files: one ubus answer each (the data part), re-encoded through
// its wire type at fetch time so unread values (WireGuard private keys, PPPoE
// passwords in the network config) are never kept.
const (
	OwBoard     = "board.json"        // system board
	OwIfaces    = "interfaces.json"   // network.interface dump
	OwDevices   = "devices.json"      // network.device status
	OwNetwork   = "uci-network.json"  // uci get network
	OwFirewall  = "uci-firewall.json" // uci get firewall
	OwDHCP      = "uci-dhcp.json"     // uci get dhcp
	OwLeases    = "leases.json"       // luci-rpc getDHCPLeases
	OwHints     = "hosts.json"        // luci-rpc getHostHints (names only)
	OwARP       = "arp.json"          // file read /proc/net/arp, parsed
	OwWireGuard = "wireguard.json"    // luci.wireguard getWgInstances
	OwUPnP      = "upnp.json"         // luci.upnp get_status (M17)
	OwUPnPCfg   = "uci-upnpd.json"    // uci get upnpd (M17)
)

// owCall is one ubus call; owCalls are the only ones ever sent (with
// session.login): reads, each named in the setup guide's ACL.
type owCall struct {
	file, object, method string
	args                 map[string]any
	required             bool
	part                 string // how it's named when it can't be read
	// optional: a package that may not be installed (luci-app-upnp): "not
	// found" means it isn't, which isn't a part missing.
	optional bool
	// configOnly: read for the config history only (M20), not kept as a
	// raw file of its own.
	configOnly bool
}

var owCalls = []owCall{
	{file: OwBoard, object: "system", method: "board", required: true, part: "system"},
	{file: OwIfaces, object: "network.interface", method: "dump", required: true, part: "interfaces"},
	{file: OwDevices, object: "network.device", method: "status", part: "ports"},
	{file: OwNetwork, object: "uci", method: "get", args: map[string]any{"config": "network"}, part: "network config (VLANs)"},
	{file: OwFirewall, object: "uci", method: "get", args: map[string]any{"config": "firewall"}, part: "firewall config (forwards)"},
	{file: OwDHCP, object: "uci", method: "get", args: map[string]any{"config": "dhcp"}, part: "dhcp config (pools)"},
	{file: OwLeases, object: "luci-rpc", method: "getDHCPLeases", part: "dhcp leases"},
	{file: OwHints, object: "luci-rpc", method: "getHostHints", part: "host names"},
	{file: OwARP, object: "file", method: "read", args: map[string]any{"path": "/proc/net/arp"}, part: "arp table"},
	{file: OwWireGuard, object: "luci.wireguard", method: "getWgInstances", part: "wireguard status", optional: true},
	{file: OwUPnPCfg, object: "uci", method: "get", args: map[string]any{"config": "upnpd"}, part: "upnp config", optional: true},
	{file: OwUPnP, object: "luci.upnp", method: "get_status", part: "upnp mappings", optional: true},
	// M20: the rest of the configuration, for its history (masked).
	{object: "uci", method: "get", args: map[string]any{"config": "system"}, part: "system config", optional: true, configOnly: true},
	{object: "uci", method: "get", args: map[string]any{"config": "wireless"}, part: "wireless config", optional: true, configOnly: true},
	{object: "uci", method: "get", args: map[string]any{"config": "dropbear"}, part: "dropbear config", optional: true, configOnly: true},
	{object: "uci", method: "get", args: map[string]any{"config": "uhttpd"}, part: "uhttpd config", optional: true, configOnly: true},
}

// owAllowed reports whether a ubus call is one of owCalls (TestOpenWrtCallsAreReads).
func owAllowed(object, method string, args map[string]any) bool {
	for _, c := range owCalls {
		if c.object == object && c.method == method && fmt.Sprint(c.args) == fmt.Sprint(args) {
			return true
		}
	}
	return false
}

// OpenWrt reads one OpenWrt router.
type OpenWrt struct {
	common
	endpoint string
	user     string
	pass     string
	hc       *http.Client
	log      *slog.Logger
	now      func() time.Time

	mu      sync.Mutex
	session string
	warned  bool
}

// NewOpenWrt builds the collector from its config entry.
func NewOpenWrt(c config.OpenWrt, log *slog.Logger) (*OpenWrt, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second, AllowWrite: []string{"POST /ubus"}})
	if err != nil {
		return nil, err
	}
	return &OpenWrt{common: common{name: c.Name, kind: KindOpenWrt, host: u.Hostname()},
		endpoint: u.String() + "/ubus", user: c.Username, pass: c.Password, hc: hc, log: log, now: time.Now}, nil
}

// Collect implements collector.Collector.
func (c *OpenWrt) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *OpenWrt) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseOpenWrt(c.name, raw)
}

// ubus status codes (ubusd): 0 ok, 3 method not found, 4 not found,
// 6 permission denied.
var ubusStatus = map[int]string{1: "invalid command", 2: "invalid argument", 3: "method not found",
	4: "not found (package not installed?)", 5: "no data", 6: "permission denied (add it to the ACL)",
	7: "timeout", 8: "not supported"}

// errSession: the session expired or isn't valid any more.
var errSession = errors.New("session not valid")

// Fetch logs in (once; the session is reused until it expires) and makes
// each call. A part that can't be read goes in _missing.txt; only the board
// and the interfaces are required.
func (c *OpenWrt) Fetch(ctx context.Context) (collector.Raw, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw := collector.Raw{}
	var missing []string
	uci := map[string][]byte{} // full uci answers, for the config (M20)
	for _, call := range owCalls {
		data, err := c.call(ctx, call.object, call.method, call.args)
		if errors.Is(err, errSession) {
			c.session = ""
			data, err = c.call(ctx, call.object, call.method, call.args)
		}
		if err == nil && call.file == OwARP {
			data, err = arpJSON(data)
		}
		if err == nil && call.object == "uci" {
			if pkg, ok := call.args["config"].(string); ok {
				uci[pkg] = append([]byte(nil), data...)
			}
		}
		if err == nil && call.configOnly {
			continue
		}
		if err == nil {
			data, err = reencode(data, OpenWrtWireType(call.file))
		}
		if err != nil {
			if call.required || ctx.Err() != nil {
				return nil, fmt.Errorf("openwrt: %s: %w", call.part, err)
			}
			if call.optional && strings.Contains(err.Error(), "not found") {
				continue // not installed
			}
			missing = append(missing, call.part+": "+err.Error())
			continue
		}
		raw[call.file] = data
	}
	if cfg, err := owConfig(uci); err != nil {
		missing = append(missing, "configuration: "+err.Error())
	} else if cfg != nil {
		raw[OwConfig] = cfg
	}
	stamp(raw, c.host, c.now(), missing)
	return raw, nil
}

// call sends one ubus call over JSON-RPC (logging in first if needed) and
// returns its data.
func (c *OpenWrt) call(ctx context.Context, object, method string, args map[string]any) (json.RawMessage, error) {
	if !owAllowed(object, method, args) {
		return nil, fmt.Errorf("refusing to send ubus %s %s", object, method)
	}
	if c.session == "" {
		if err := c.login(ctx); err != nil {
			return nil, err
		}
	}
	if args == nil {
		args = map[string]any{}
	}
	return c.rpc(ctx, c.session, object, method, args)
}

func (c *OpenWrt) login(ctx context.Context) error {
	data, err := c.rpc(ctx, strings.Repeat("0", 32), "session", "login",
		map[string]any{"username": c.user, "password": c.pass})
	if err != nil {
		if errors.Is(err, errSession) {
			return fmt.Errorf("login refused (check the username and password, and that the login is in /etc/config/rpcd)")
		}
		return fmt.Errorf("login: %w", err)
	}
	var r struct {
		Session string                         `json:"ubus_rpc_session"`
		ACLs    map[string]map[string][]string `json:"acls"`
	}
	if err := json.Unmarshal(data, &r); err != nil || r.Session == "" {
		return fmt.Errorf("login: no session in the answer")
	}
	c.session = r.Session
	if w := owWrites(r.ACLs); len(w) > 0 && !c.warned {
		c.warned = true
		c.log.Warn("openwrt: this login can change the router; give it only read ACLs (setup guide §5a)",
			"collector", c.name, "write", w)
	}
	return nil
}

// owWrites lists the ACL groups a login may write with.
func owWrites(acls map[string]map[string][]string) []string {
	var out []string
	for g, perms := range acls["access-group"] {
		_ = perms
		if slices.Contains(acls["access-group"][g], "write") {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

func (c *OpenWrt) rpc(ctx context.Context, sid, object, method string, args map[string]any) (json.RawMessage, error) {
	payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "call",
		"params": []any{sid, object, method, args}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	body, _, err := httpx.Do(c.hc, req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			return nil, fmt.Errorf("%w (no /ubus: is LuCI / uhttpd-mod-ubus installed?)", err)
		}
		return nil, err
	}
	var r struct {
		Result []json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("not a ubus answer: %w", err)
	}
	if r.Error != nil {
		if r.Error.Code == -32002 { // access denied: no such session
			return nil, errSession
		}
		return nil, fmt.Errorf("ubus %s %s: %s", object, method, r.Error.Message)
	}
	if len(r.Result) == 0 {
		return nil, fmt.Errorf("ubus %s %s: empty answer", object, method)
	}
	var code int
	if err := json.Unmarshal(r.Result[0], &code); err != nil {
		return nil, fmt.Errorf("ubus %s %s: no status", object, method)
	}
	if code != 0 {
		msg := ubusStatus[code]
		if msg == "" {
			msg = "status " + strconv.Itoa(code)
		}
		return nil, fmt.Errorf("%s", msg)
	}
	if len(r.Result) < 2 {
		return json.RawMessage("{}"), nil
	}
	return r.Result[1], nil
}

// arpJSON turns a file read of /proc/net/arp ({"data": "..."}) into a list
// of complete entries.
func arpJSON(data []byte) ([]byte, error) {
	var f struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	out := []owARP{}
	for i, l := range strings.Split(f.Data, "\n") {
		fs := strings.Fields(l)
		if i == 0 || len(fs) < 6 {
			continue // header
		}
		// IP address, HW type, Flags, HW address, Mask, Device. Flags 0x0 = incomplete.
		if fl, err := strconv.ParseInt(strings.TrimPrefix(fs[2], "0x"), 16, 64); err != nil || fl&0x2 == 0 {
			continue
		}
		out = append(out, owARP{IP: fs[0], MAC: fs[3], Device: fs[5]})
	}
	return json.Marshal(out)
}

// reencode decodes b into the wire type and encodes it again (nil type: as is).
func reencode(b []byte, wt any) ([]byte, error) {
	if wt == nil {
		return b, nil
	}
	if err := json.Unmarshal(b, wt); err != nil {
		return nil, fmt.Errorf("answer not understood: %w", err)
	}
	return json.Marshal(wt)
}

// reTunnel matches OpenVPN's tunnel devices.
var reTunnel = regexp.MustCompile(`^(tun|tap)[0-9]+$`)

// ParseOpenWrt is the registered parser (probe -replay, tests).
func ParseOpenWrt(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	var board owBoard
	if err := unmarshal(raw, OwBoard, &board, true); err != nil {
		return nil, err
	}
	in.Hostname, in.Model, in.OS = board.Hostname, board.Model, "OpenWrt"
	in.OSVersion = board.Release.Version
	if board.Release.Distribution != "" {
		in.OS = board.Release.Distribution
	}
	var ifs owIfaceDump
	if err := unmarshal(raw, OwIfaces, &ifs, true); err != nil {
		return nil, err
	}
	devs := map[string]owDevice{}
	if err := unmarshal(raw, OwDevices, &devs, false); err != nil {
		return nil, err
	}
	var netCfg, fwCfg, dhcpCfg owUCI
	for _, x := range []struct {
		f string
		v *owUCI
	}{{OwNetwork, &netCfg}, {OwFirewall, &fwCfg}, {OwDHCP, &dhcpCfg}} {
		if err := unmarshal(raw, x.f, x.v, false); err != nil {
			return nil, err
		}
	}
	_, at, _ := readStamp(raw)

	// VLAN devices from the network config: 802.1q devices (name, ifname, vid)
	// and DSA bridge VLANs (br-lan + vlan N → "br-lan.N").
	type vlanDev struct {
		parent string
		vid    int
	}
	vlans := map[string]vlanDev{}
	for _, s := range netCfg.sections() {
		switch s.Type {
		case "device":
			if vid, err := strconv.Atoi(string(s.VID)); err == nil && vid > 0 && s.Name != "" {
				vlans[string(s.Name)] = vlanDev{parent: s.IfName.first(), vid: vid}
			}
		case "bridge-vlan":
			if vid, err := strconv.Atoi(string(s.VLAN)); err == nil && vid > 0 && s.Device.first() != "" {
				vlans[s.Device.first()+"."+strconv.Itoa(vid)] = vlanDev{parent: s.Device.first(), vid: vid}
			}
		}
	}
	vlanOf := func(dev string) (string, int) {
		if v, ok := vlans[dev]; ok {
			return v.parent, v.vid
		}
		if m := dotVLAN.FindStringSubmatch(dev); m != nil {
			vid, _ := strconv.Atoi(m[2])
			return m[1], vid
		}
		return "", 0
	}

	// Ports.
	ports := map[string]*port{}
	var portOrder []string
	addPort := func(name string, d owDevice) *port {
		if p := ports[name]; p != nil {
			return p
		}
		p := &port{Name: name, MAC: d.MAC, Up: d.Up && (d.Carrier == nil || *d.Carrier), SpeedMbps: speed(d.Speed)}
		p.Kind = owKind(d.DevType, d.Type)
		if parent, vid := vlanOf(name); vid > 0 {
			p.Kind, p.VLAN, p.Parent = model.IfVLAN, vid, parent
		}
		ports[name] = p
		portOrder = append(portOrder, name)
		return p
	}
	for _, name := range sortedKeys(devs) {
		d := devs[name]
		if name == "lo" || (d.Present != nil && !*d.Present) {
			continue
		}
		addPort(name, d)
	}
	for _, name := range sortedKeys(devs) {
		for _, m := range devs[name].BridgeMembers {
			if p := ports[m]; p != nil && p.Parent == "" {
				p.Parent = name
			}
		}
	}

	// Firewall zones say which networks are WAN.
	zoneOf := map[string]string{}
	wanZone := map[string]bool{}
	for _, s := range fwCfg.sections() {
		if s.Type != "zone" {
			continue
		}
		wan := s.Masq == "1" || strings.HasPrefix(strings.ToLower(string(s.Name)), "wan")
		for _, n := range s.Network.list() {
			zoneOf[n] = string(s.Name)
			if wan {
				wanZone[n] = true
			}
		}
	}
	dhcpOf := map[string]uciSection{}
	staticMAC := map[string]bool{}
	for _, s := range dhcpCfg.sections() {
		switch s.Type {
		case "dhcp":
			if s.Ignore == "1" {
				continue
			}
			for _, n := range s.Interface.list() {
				dhcpOf[n] = s
			}
		case "host":
			for _, m := range s.MAC.list() {
				if mm := model.MustMAC(m); mm != "" {
					staticMAC[mm] = true
				}
			}
		}
	}

	// Networks, from the interfaces' running state.
	in.GatewaysRead = true
	for _, x := range ifs.Interface {
		if x.Interface == "loopback" || (x.Proto == "none" && len(x.IPv4) == 0) {
			continue
		}
		// An IPv6 uplink that isn't up and has no address is left out: many
		// have one configured (OpenWrt's default wan6) on a line without IPv6.
		if v6Proto(x.Proto) && !x.Up && len(x.IPv4) == 0 {
			continue
		}
		dev := x.L3Device
		if dev == "" {
			dev = x.Device
		}
		n := model.Network{Name: x.Interface, Interface: dev, Up: x.Up, Role: model.RoleLAN}
		// An OpenVPN tunnel often has an interface of its own (proto none or
		// dhcp) on its tun / tap device, in a masquerading zone: a VPN, not a
		// WAN. netifd can't address it, so its state is the device's.
		tunnel := reTunnel.MatchString(dev)
		if d, ok := devs[dev]; tunnel && ok && d.Up && (d.Carrier == nil || *d.Carrier) {
			n.Up = true
		}
		switch {
		case x.Proto == "wireguard" || x.Proto == "openvpn" || tunnel:
			n.Role = model.RoleVPN
		case wanZone[x.Interface]:
			n.Role = model.RoleWAN
		case zoneOf[x.Interface] == "" && hasDefault(x.Route):
			n.Role = model.RoleWAN
		case zoneOf[x.Interface] == "":
			n.Role = model.RoleOther
		}
		n.Parent, n.VLAN = vlanOf(dev)
		if len(x.IPv4) > 0 {
			a := x.IPv4[0].Address + "/" + strconv.Itoa(x.IPv4[0].Mask)
			n.Address, n.CIDR = x.IPv4[0].Address, cidrOf(a)
		}
		for _, r := range x.Route {
			if r.Target == "0.0.0.0" && r.Mask == 0 && r.Nexthop != "" && r.Nexthop != "0.0.0.0" {
				n.Gateway = r.Nexthop
			}
		}
		if d, ok := dhcpOf[x.Interface]; ok && n.CIDR != "" && n.Role == model.RoleLAN {
			n.DHCPStart, n.DHCPEnd = pool(n.CIDR, string(d.Start), string(d.Limit))
		}
		in.Networks = append(in.Networks, n)
		if p := ports[dev]; p != nil || dev != "" {
			if p == nil {
				p = addPort(dev, owDevice{Up: x.Up, DevType: "virtual"})
			}
			if p.Label == "" {
				p.Label = x.Interface
			}
			for _, a := range x.IPv4 {
				p.Addrs = append(p.Addrs, a.Address+"/"+strconv.Itoa(a.Mask))
			}
		}
		// A VPN tunnel that should be running is watched (decision 0040).
		if n.Role == model.RoleVPN && (x.Autostart == nil || *x.Autostart) {
			g := gateway{Kind: model.HealthVPN, Name: x.Interface, Interface: dev, Address: n.Address, Status: model.HealthOK}
			if !n.Up {
				g.Status, g.Reason = model.HealthDegraded, "down"
			}
			if s := devs[dev].Statistics; s != nil {
				g.Rx, g.Tx = &s.RxBytes, &s.TxBytes
			}
			in.Gateways = append(in.Gateways, g)
		}
		// A WAN uplink is a gateway: up or down (OpenWrt doesn't monitor
		// it beyond that). An IPv6-only uplink that isn't up is left out:
		// many have one configured on a network without IPv6.
		if n.Role == model.RoleWAN && (x.Up || !v6Proto(x.Proto)) {
			g := gateway{Name: x.Interface, Interface: dev, Address: n.Gateway, Status: model.HealthOK}
			if !x.Up {
				g.Status, g.Reason = model.HealthDegraded, "WAN down"
			}
			in.Gateways = append(in.Gateways, g)
		}
	}
	for _, name := range portOrder {
		in.Ports = append(in.Ports, *ports[name])
	}

	// Port forwards: firewall redirects with a DNAT target.
	for _, s := range fwCfg.sections() {
		if s.Type != "redirect" || (s.Target != "" && !strings.EqualFold(string(s.Target), "DNAT")) {
			continue
		}
		p := "tcp udp"
		if l := s.Proto.list(); len(l) > 0 {
			p = strings.Join(l, " ")
		}
		in.Forwards = append(in.Forwards, model.Forward{Name: string(s.Name), Interface: string(s.Src), Protocol: proto(p),
			ExtPort: portOnly(string(s.SrcDPort)), ExtIP: string(s.SrcDIP), FromNet: string(s.SrcIP), IntIP: s.DestIP.first(),
			IntPort: portOnly(string(s.DestPort)), Enabled: s.Enabled != "0"})
	}

	// DHCP leases and the ARP table.
	var leases owLeases
	if err := unmarshal(raw, OwLeases, &leases, false); err != nil {
		return nil, err
	}
	for _, l := range leases.DHCP {
		ls := model.Lease{IP: l.IPAddr, MAC: model.MustMAC(l.MAC), Hostname: clean(l.Hostname)}
		ls.Static = staticMAC[ls.MAC]
		if l.Expires != nil && *l.Expires > 0 && !at.IsZero() {
			t := at.Add(time.Duration(*l.Expires) * time.Second)
			ls.Expires = &t
		}
		ls.Network = networkOf(in.Networks, ls.IP)
		in.Leases = append(in.Leases, ls)
	}
	hints := map[string]owHint{}
	if err := unmarshal(raw, OwHints, &hints, false); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for m, h := range hints {
		if mm := model.MustMAC(m); mm != "" {
			names[mm] = h.Name
		}
	}
	var arp []owARP
	if err := unmarshal(raw, OwARP, &arp, false); err != nil {
		return nil, err
	}
	for _, a := range arp {
		in.Neighbors = append(in.Neighbors, collector.Seen{MAC: a.MAC, IP: a.IP, Hostname: names[model.MustMAC(a.MAC)]})
	}

	// WireGuard: the live status when luci-proto-wireguard answers; the
	// configured peers' names (and, without the status, the peers) from the
	// network config.
	descr := map[string]string{}
	type cfgPeer struct {
		iface string
		s     uciSection
	}
	var cfgPeers []cfgPeer
	for _, s := range netCfg.sections() {
		if iface, ok := strings.CutPrefix(s.Type, "wireguard_"); ok && s.PublicKey != "" {
			descr[iface+"|"+string(s.PublicKey)] = string(s.Description)
			cfgPeers = append(cfgPeers, cfgPeer{iface, s})
		}
	}
	wg := map[string]owWG{}
	if err := unmarshal(raw, OwWireGuard, &wg, false); err != nil {
		return nil, err
	}
	if _, ok := raw[OwWireGuard]; ok {
		for _, iface := range sortedKeys(wg) {
			for _, p := range wg[iface].Peers {
				vp := model.VPNPeer{Kind: "wireguard", Tunnel: iface, ID: p.PublicKey, Name: descr[iface+"|"+p.PublicKey],
					Addresses: splitList(p.AllowedIPs), RxBytes: int64(p.Rx), TxBytes: int64(p.Tx)}
				if p.Endpoint != "(none)" {
					vp.Endpoint = p.Endpoint
				}
				if p.Handshake > 0 {
					t := time.Unix(int64(p.Handshake), 0).UTC()
					vp.LastSeen = &t
					vp.Connected = !at.IsZero() && at.Sub(t) < wgFresh
				}
				in.Peers = append(in.Peers, vp)
			}
		}
	} else {
		for _, p := range cfgPeers {
			in.Peers = append(in.Peers, model.VPNPeer{Kind: "wireguard", Tunnel: p.iface, ID: string(p.s.PublicKey),
				Name: string(p.s.Description), Addresses: p.s.AllowedIPs.list(), StateUnknown: true})
		}
	}
	// VPN servers (M17): a WireGuard interface with a listen port accepts
	// connections (one without is a client).
	for _, iface := range sortedKeys(netCfg.Values) {
		s := netCfg.Values[iface] // an interface section's name is its key
		if s.Type == "interface" && s.Proto.first() == "wireguard" && s.ListenPort != "" && s.Disabled != "1" {
			in.VPNServers = append(in.VPNServers, model.VPNServer{Kind: "wireguard", Name: iface, Interface: "wan",
				Protocol: "udp", Port: string(s.ListenPort), Enabled: true})
		}
	}
	upnp, err := owUPnPState(raw, at)
	if err != nil {
		return nil, err
	}
	in.UPnP = upnp
	snap := build(name, KindOpenWrt, raw, &in)
	addConfig(snap, raw, KindOpenWrt)
	return snap, nil
}

// owUPnPState is miniupnpd's state (M17): on or off from its config, the
// mappings from luci-app-upnp. nil when neither was read (not installed).
func owUPnPState(raw collector.Raw, at time.Time) (*model.UPnP, error) {
	_, haveCfg := raw[OwUPnPCfg]
	_, haveMap := raw[OwUPnP]
	if !haveCfg && !haveMap {
		return nil, nil
	}
	u := &model.UPnP{Mappings: []model.UPnPMapping{}}
	var cfg owUCI
	if err := unmarshal(raw, OwUPnPCfg, &cfg, false); err != nil {
		return nil, err
	}
	for _, s := range cfg.sections() {
		if s.Type == "upnpd" && (s.Enabled == "1" || s.EnableUPnP == "1" || s.EnableNATPMP == "1") {
			u.Enabled = true
		}
	}
	var st owUPnP
	if err := unmarshal(raw, OwUPnP, &st, false); err != nil {
		return nil, err
	}
	if len(st.Rules) > 0 {
		u.Enabled = true // mappings mean it's running, whatever the config says
	}
	for _, r := range st.Rules {
		m := model.UPnPMapping{Protocol: strings.ToLower(r.Proto), ExtPort: strconv.FormatInt(int64(r.ExtPort), 10),
			IntIP: r.IntAddr, IntPort: strconv.FormatInt(int64(r.IntPort), 10), Description: r.Descr}
		if m.Description == "" {
			m.Description = r.HostHint
		}
		if r.Expires > 0 && !at.IsZero() {
			t := at.Add(time.Duration(r.Expires) * time.Second).Truncate(time.Second)
			m.Expires = &t
		}
		u.Mappings = append(u.Mappings, m)
	}
	return u, nil
}

// owKind classifies a netifd device. devtype (the kernel's DEVTYPE, or
// "ethernet" when it has none) says what it is; type is "Network device" for
// nearly everything, so it only helps when devtype is missing.
func owKind(devtype, typ string) model.InterfaceKind {
	switch strings.ToLower(devtype) {
	case "ethernet", "dsa":
		return model.IfEthernet
	case "bridge":
		return model.IfBridge
	case "vlan", "8021q", "8021ad":
		return model.IfVLAN
	case "bond", "bonding":
		return model.IfBond
	case "wlan", "wireless":
		return model.IfWireless
	case "":
		switch t := strings.ToLower(typ); {
		case strings.Contains(t, "vlan"):
			return model.IfVLAN
		case strings.Contains(t, "bridge"):
			return model.IfBridge
		case t == "network device":
			return model.IfEthernet
		}
	}
	return model.IfVirtual // wireguard, tunnels, ppp, macvlan, veth…
}

// wgFresh: a WireGuard peer is connected when its last handshake is this
// recent (peers re-handshake every 2 minutes while traffic flows).
const wgFresh = 3 * time.Minute

var dotVLAN = regexp.MustCompile(`^(.+)\.(\d{1,4})$`)

// speed parses netifd's "1000F" / "10000H" / "-1F".
func speed(s string) int {
	n, _ := strconv.Atoi(strings.TrimRight(s, "FHfh"))
	if n < 0 {
		return 0
	}
	return n
}

func v6Proto(p string) bool {
	return p == "dhcpv6" || p == "6in4" || p == "6to4" || p == "6rd" || p == "dslite"
}

func hasDefault(rs []owRoute) bool {
	for _, r := range rs {
		if r.Target == "0.0.0.0" && r.Mask == 0 {
			return true
		}
	}
	return false
}

// pool is OpenWrt's DHCP pool in a network: start (offset, default 100),
// limit addresses (default 150).
func pool(cidr, start, limit string) (string, string) {
	p, err := netip.ParsePrefix(cidr)
	if err != nil || !p.Addr().Is4() {
		return "", ""
	}
	s, err := strconv.Atoi(start)
	if err != nil {
		s = 100
	}
	l, err := strconv.Atoi(limit)
	if err != nil {
		l = 150
	}
	if s < 1 || l < 1 {
		return "", ""
	}
	b := p.Masked().Addr().As4()
	base := binary.BigEndian.Uint32(b[:])
	ip := func(n uint32) string {
		var a [4]byte
		binary.BigEndian.PutUint32(a[:], n)
		return netip.AddrFrom4(a).String()
	}
	return ip(base + uint32(s)), ip(base + uint32(s+l-1)) //nolint:gosec // s, l are small positive uci options
}

// networkOf names the network an address is in.
func networkOf(nets []model.Network, ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	for _, n := range nets {
		if p, err := netip.ParsePrefix(n.CIDR); err == nil && p.Contains(a) {
			return n.Name
		}
	}
	return ""
}

// splitList accepts a JSON list or a comma / space separated string.
func splitList(v strList) []string {
	var out []string
	for _, s := range v {
		out = append(out, strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })...)
	}
	return out
}

// unmarshal decodes raw[file] into v; a missing file is an error only when required.
func unmarshal(raw collector.Raw, file string, v any, required bool) error {
	b, ok := raw[file]
	if !ok {
		if required {
			return fmt.Errorf("%s missing", file)
		}
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}
