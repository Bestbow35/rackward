package router

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// KindEdgeOS is a Ubiquiti EdgeRouter, read over the API of its own web UI
// (decision 0180).
const KindEdgeOS = "edgeos"

// EdgeOS raw files.
const (
	EdInfo   = "info.json"       // /api/info: the model, the login's level
	EdConfig = "config.json"     // /api/edge/get.json: the configuration, only the fields read
	EdSys    = "sys_info.json"   // data=sys_info: version, newer firmware
	EdRoutes = "routes.json"     // data=routes
	EdLeases = "leases.json"     // data=dhcp_leases
	EdLive   = "interfaces.json" // the "interfaces" message of the statistics stream
	EdARP    = "arp.json"        // the ARP table, over SNMP (only with a community)
)

// edEndpoints are the GETs sent; the only other requests are the login and
// the subscription to the stream's "interfaces" (edSubscribe).
var edEndpoints = []endpoint{
	{file: EdConfig, paths: []string{"/api/edge/get.json"}, required: true, part: "configuration"},
	{file: EdInfo, paths: []string{"/api/info"}, part: "model"},
	{file: EdSys, paths: []string{"/api/edge/data.json?data=sys_info"}, part: "firmware version"},
	{file: EdRoutes, paths: []string{"/api/edge/data.json?data=routes"}, part: "routes (WAN state)"},
	{file: EdLeases, paths: []string{"/api/edge/data.json?data=dhcp_leases"}, part: "dhcp leases"},
}

// The login: EdgeOS 3 has its own path, 2 and older take the form on "/".
const (
	edLogin    = "/api/login2"
	edLoginOld = "/"
	edCookie   = "PHPSESSID"
)

// EdgeOS reads one EdgeRouter.
type EdgeOS struct {
	common
	base       *url.URL
	user, pass string
	hc         *http.Client
	ws         websocket.Dialer
	log        *slog.Logger
	now        func() time.Time
	arp        func(context.Context) ([]collector.Seen, error) // nil: no SNMP community

	mu       sync.Mutex
	loggedIn bool // the session is kept until the router refuses it
	warned   bool
}

// NewEdgeOS builds the collector from its config entry.
func NewEdgeOS(c config.EdgeOS, log *slog.Logger) (*EdgeOS, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 15 * time.Second,
		Cookies: true, AllowWrite: []string{"POST " + edLogin, "POST " + edLoginOld}}
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	tlsCfg, err := httpx.TLSConfig(o)
	if err != nil {
		return nil, err
	}
	var arp func(context.Context) ([]collector.Seen, error)
	if c.SNMPCommunity != "" {
		arp = func(ctx context.Context) ([]collector.Seen, error) {
			return snmp.ARP(ctx, config.SNMP{Target: u.Hostname(), Version: "v2c", Community: c.SNMPCommunity})
		}
	}
	return &EdgeOS{arp: arp, common: common{name: c.Name, kind: KindEdgeOS, host: u.Hostname()},
		base: &url.URL{Scheme: u.Scheme, Host: u.Host}, user: c.Username, pass: c.Password, hc: hc,
		ws: websocket.Dialer{TLSClientConfig: tlsCfg, HandshakeTimeout: 10 * time.Second, Jar: hc.Jar,
			Proxy: http.ProxyFromEnvironment},
		log: log, now: time.Now}, nil
}

// Collect implements collector.Collector.
func (c *EdgeOS) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *EdgeOS) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseEdgeOS(c.name, raw)
}

// Fetch implements collector.Fetcher: it logs in when there is no session (or
// the router no longer takes it) and reads every part.
func (c *EdgeOS) Fetch(ctx context.Context) (collector.Raw, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.loggedIn
	raw, missing, err := c.read(ctx)
	if kept && err != nil && ctx.Err() == nil { // however it refuses a session it forgot
		c.loggedIn = false
		raw, missing, err = c.read(ctx)
	}
	if err != nil {
		if refused(err) {
			c.loggedIn = false
			err = errors.New("the router refused the login: check the username and password")
		}
		return nil, fmt.Errorf("edgeos: %w", err)
	}
	if c.arp != nil { // never fails the read: the router itself answered
		seen, err := c.arp(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			missing = append(missing, edARPPart+": "+err.Error())
		} else {
			hosts := []edARP{}
			for _, s := range seen {
				hosts = append(hosts, edARP{IP: s.IP, MAC: s.MAC})
			}
			if raw[EdARP], err = json.Marshal(hosts); err != nil {
				return nil, err
			}
		}
	}
	stamp(raw, c.host, c.now(), missing)
	return raw, nil
}

const edARPPart = "devices (ARP table over SNMP)"

// refused: the router wants a (new) login.
func refused(err error) bool {
	var se *httpx.StatusError
	return errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusUnauthorized)
}

func (c *EdgeOS) read(ctx context.Context) (collector.Raw, []string, error) {
	if !c.loggedIn {
		if err := c.login(ctx); err != nil {
			return nil, nil, err
		}
		c.loggedIn = true
	}
	raw, missing, err := getAll(ctx, c.hc, c.base.String(), edEndpoints, EdgeOSWireType)
	if err != nil {
		return nil, nil, err
	}
	// EdgeOS answers 200 to what it doesn't do, with success 0.
	for _, ep := range edEndpoints {
		b, ok := raw[ep.file]
		if !ok || ep.file == EdInfo {
			continue
		}
		var a struct {
			Success bool `json:"success"`
		}
		if err := json.Unmarshal(b, &a); err != nil {
			return nil, nil, err
		}
		if a.Success {
			continue
		}
		if ep.required {
			return nil, nil, fmt.Errorf("%s: the router says it failed", ep.part)
		}
		delete(raw, ep.file)
		missing = append(missing, ep.part+": the router says it failed")
	}
	var inf edInfo
	if err := unmarshal(raw, EdInfo, &inf, false); err != nil {
		return nil, nil, err
	}
	if inf.Level == "admin" && !c.warned {
		c.warned = true
		c.log.Warn("this EdgeOS user can change the router: use one with the level Operator (setup guide §5g)", "collector", c.name)
	}
	// Required: without it every port would look down.
	live, err := c.live(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("port state: %w", err)
	}
	raw[EdLive] = live
	return raw, missing, nil
}

func (c *EdgeOS) login(ctx context.Context) error {
	form := url.Values{"username": {c.user}, "password": {c.pass}}.Encode()
	var err error
	for _, p := range []string{edLogin, edLoginOld} {
		var req *http.Request
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+p, strings.NewReader(form))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		_, _, err = httpx.Do(c.hc, req)
		var se *httpx.StatusError
		if !errors.As(err, &se) {
			break
		}
		if se.Code >= 300 && se.Code < 400 { // the old form sends you on to the UI
			err = nil
			break
		}
		if se.Code != http.StatusNotFound && se.Code != http.StatusMethodNotAllowed {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	return nil
}

// maxLive caps what is read of the stream while waiting for its first
// "interfaces" message.
const maxLive = 4 << 20

// edSubscribe is the one message sent on the stream.
func edSubscribe(session string) ([]byte, error) {
	b, err := json.Marshal(map[string]any{"SUBSCRIBE": []map[string]string{{"name": "interfaces"}},
		"UNSUBSCRIBE": []string{}, "SESSION_ID": session})
	if err != nil {
		return nil, err
	}
	return append([]byte(strconv.Itoa(len(b))+"\n"), b...), nil
}

// live opens the web UI's statistics stream, waits for one "interfaces"
// message and closes it.
func (c *EdgeOS) live(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var session string
	for _, k := range c.hc.Jar.Cookies(c.base) {
		if k.Name == edCookie {
			session = k.Value
		}
	}
	u := *c.base
	u.Scheme, u.Path = "ws"+strings.TrimPrefix(u.Scheme, "http"), "/ws/stats"
	ws, resp, err := c.ws.DialContext(ctx, u.String(), http.Header{"Origin": {c.base.String()}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("%s: HTTP %d: %w", u.Path, resp.StatusCode, err)
		}
		return nil, fmt.Errorf("%s: %w", u.Path, err)
	}
	defer func() { _ = ws.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = ws.Close() })
	defer stop()
	ws.SetReadLimit(maxLive)
	msg, err := edSubscribe(session)
	if err != nil {
		return nil, err
	}
	if err := ws.WriteMessage(websocket.TextMessage, msg); err != nil {
		return nil, fmt.Errorf("%s: %w", u.Path, err)
	}
	var buf []byte
	for {
		_, b, err := ws.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return nil, fmt.Errorf("%s: no interfaces: %w", u.Path, err)
		}
		if buf = append(buf, b...); len(buf) > maxLive {
			return nil, fmt.Errorf("%s: no interfaces in the first %d bytes", u.Path, maxLive)
		}
		var found json.RawMessage
		if found, buf, err = nextLive(buf); err != nil {
			return nil, fmt.Errorf("%s: %w", u.Path, err)
		}
		if found != nil {
			return reencode(found, EdgeOSWireType(EdLive))
		}
	}
}

// nextLive finds the first whole message with interfaces in what the stream
// sent so far, and returns what is left. A message is its length, a newline
// and JSON; it may be spread over WebSocket frames or share one with others.
func nextLive(buf []byte) (json.RawMessage, []byte, error) {
	for {
		body := []byte(strings.TrimLeft(string(buf), "0123456789 \r\n"))
		if len(body) == 0 {
			return nil, buf, nil
		}
		dec := json.NewDecoder(strings.NewReader(string(body)))
		var one json.RawMessage
		if err := dec.Decode(&one); errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, buf, nil // not all of it is here yet
		} else if err != nil {
			return nil, nil, fmt.Errorf("answer not understood: %w", err)
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(one, &m) == nil && isObject(m["interfaces"]) {
			return one, nil, nil
		}
		buf = body[dec.InputOffset():]
	}
}

// ParseEdgeOS is the registered parser.
func ParseEdgeOS(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var (
		in     info
		inf    edInfo
		conf   edConfig
		sys    edData[edSys]
		routes edData[[]edRoute]
		leases edData[edLeases]
		live   edLive
		hosts  []edARP
	)
	for _, x := range []struct {
		file     string
		v        any
		required bool
	}{{EdConfig, &conf, true}, {EdLive, &live, true}, {EdInfo, &inf, false}, {EdSys, &sys, false},
		{EdRoutes, &routes, false}, {EdLeases, &leases, false}, {EdARP, &hosts, false}} {
		if err := unmarshal(raw, x.file, x.v, x.required); err != nil {
			return nil, err
		}
	}
	_, at, missed := readStamp(raw)
	cfg := &conf.Get
	in.Hostname, in.Vendor, in.OS = cfg.System.HostName, "Ubiquiti", "EdgeOS"
	in.Model = cmp.Or(inf.ModelName, inf.Model)
	in.OSVersion = edVersion(sys.Output.SWVer)
	if l := sys.Output.Latest; l != nil && l.State != "" {
		up := model.UpdateInfo{Product: "EdgeOS", Current: in.OSVersion}
		if l.State == "can-upgrade" {
			up.Latest = cmp.Or(strings.TrimPrefix(l.Version, "v"), "a newer version")
		}
		in.Updates = []model.UpdateInfo{up}
	}

	// The default route in use says which interface is a WAN, and its gateway.
	via := map[string]string{} // interface → next hop
	routed := false
	for _, r := range routes.Output {
		if r.Prefix != "0.0.0.0/0" {
			continue
		}
		for _, n := range r.Next {
			if n.Intf != "" && strings.Contains(n.Type, ">") {
				via[n.Intf], routed = n.Via, true
			}
		}
	}
	// So does the configuration, for when that route is gone: the default
	// gateway or a static default route's next hop, the forwards' WAN, and NAT out of an interface that
	// gets its address from outside. (NAT alone isn't enough: hairpin NAT goes
	// out of the LAN.)
	var nextHops []netip.Addr
	if a, err := netip.ParseAddr(cfg.System.Gateway); err == nil {
		nextHops = append(nextHops, a)
	}
	for hop := range cfg.Protocols.Static.Route["0.0.0.0/0"].NextHop {
		if a, err := netip.ParseAddr(hop); err == nil {
			nextHops = append(nextHops, a)
		}
	}
	natOut := map[string]bool{}
	for _, r := range cfg.Service.NAT.Rule {
		if r.Type == "masquerade" && !bool(r.Disable) {
			natOut[r.Out] = true
		}
	}

	pools := map[string][2]string{} // CIDR → first and last address
	for _, s := range cfg.Service.DHCP.Shared {
		if cfg.Service.DHCP.Disabled == "true" || bool(s.Val.Disable) {
			continue
		}
		for cidr, sub := range s.Val.Subnet {
			if starts := sortedKeys(sub.Start); len(starts) > 0 {
				slices.SortFunc(starts, func(a, b string) int {
					if ipLess(a, b) {
						return -1
					}
					return 1
				})
				pools[cidr] = [2]string{starts[0], sub.Start[starts[len(starts)-1]].Stop}
			}
		}
	}

	in.GatewaysRead = raw[EdRoutes] != nil
	seen := map[string]bool{}
	add := func(name, parent string, vlan int, x edIface) {
		if name == "lo" || seen[name] {
			return
		}
		seen[name] = true
		l, isLive := live.Interfaces[name]
		p := port{Name: name, Label: x.Description, MAC: l.MAC, Kind: edKind(name), Parent: parent, VLAN: vlan,
			Up: bool(l.Up) && (l.Link == nil || bool(*l.Link))}
		if p.Up {
			p.SpeedMbps = int(l.Speed)
		}
		if vlan > 0 {
			p.Kind = model.IfVLAN
		}
		addrs := l.Addrs
		if !isLive {
			addrs = x.Address
		}
		for _, a := range addrs {
			if pf, err := netip.ParsePrefix(a); err == nil && pf.Addr().Is4() {
				p.Addrs = append(p.Addrs, a)
			}
		}
		in.Ports = append(in.Ports, p)
		if x.Disable {
			return
		}

		n := model.Network{Name: cmp.Or(x.Description, name), Interface: name, Up: p.Up, VLAN: vlan, Role: model.RoleLAN,
			Gateway: via[name]}
		if vlan > 0 {
			n.Parent = parent
		}
		if len(p.Addrs) > 0 {
			n.Address, n.CIDR = addrOf(p.Addrs[0]), cidrOf(p.Addrs[0])
		}
		_, isDefault := via[name]
		outside := strings.HasPrefix(name, "pppoe") || slices.Contains(x.Address, "dhcp")
		toHop := slices.ContainsFunc(nextHops, func(h netip.Addr) bool {
			pf, err := netip.ParsePrefix(n.CIDR)
			return err == nil && pf.Contains(h)
		})
		switch {
		case edTunnel(name):
			n.Role = model.RoleVPN
		case isDefault, toHop, name == cfg.PortForward.WAN, outside && natOut[name]:
			n.Role = model.RoleWAN
		}
		if n.CIDR == "" && n.Role != model.RoleWAN {
			return // a switch member, or a port nobody uses
		}
		if d, ok := pools[n.CIDR]; ok && n.Role == model.RoleLAN {
			n.DHCPStart, n.DHCPEnd = d[0], d[1]
		}
		in.Networks = append(in.Networks, n)
		if n.Role != model.RoleWAN {
			return
		}
		// EdgeOS doesn't watch the line itself: this sees a dead link, a WAN
		// without an address and a router without a way out, not a provider
		// that is down behind a link that is up.
		g := gateway{Name: n.Name, Interface: name, Address: n.Gateway, Status: model.HealthOK}
		switch {
		case !p.Up:
			g.Status, g.Reason = model.HealthDegraded, "WAN down"
		case n.CIDR == "":
			g.Status, g.Reason = model.HealthDegraded, "no address from the provider"
		case !routed:
			g.Status, g.Reason = model.HealthDegraded, "no route to the internet"
		}
		in.Gateways = append(in.Gateways, g)
	}

	// A switch, bridge or bond names its members, or they name it.
	parent := map[string]string{}
	for _, byName := range cfg.Interfaces {
		for name, x := range byName {
			for m := range x.SwitchPort.Interface {
				parent[m] = name
			}
			if up := cmp.Or(x.BridgeGroup.Bridge, x.BondGroup); up != "" {
				parent[name] = up
			}
		}
	}
	for _, kind := range sortedKeys(cfg.Interfaces) {
		for _, name := range sortedKeys(cfg.Interfaces[kind]) {
			x := cfg.Interfaces[kind][name]
			add(name, parent[name], 0, x)
			pppoe := func(x edIface) {
				for _, id := range sortedKeys(x.PPPoE) {
					add("pppoe"+id, "", 0, x.PPPoE[id])
				}
			}
			pppoe(x)
			for _, id := range sortedKeys(x.VIF) {
				if vid, err := strconv.Atoi(id); err == nil {
					add(name+"."+id, name, vid, x.VIF[id])
					pppoe(x.VIF[id])
				}
			}
		}
	}

	edForwards(&in, &conf)
	edLeaseList(&in, &conf, &leases.Output, at)
	// Only hosts on the router's own LANs: the provider's side stays out, also
	// when the line is down.
	var lans []model.Network
	for _, n := range in.Networks {
		if n.Role == model.RoleLAN {
			lans = append(lans, n)
		}
	}
	for _, h := range hosts {
		if networkOf(lans, h.IP) != "" {
			in.Neighbors = append(in.Neighbors, collector.Seen{IP: h.IP, MAC: h.MAC})
		}
	}
	// What UPnP opened isn't in the API: that it is on is all there is to say.
	on := bool(cfg.Service.UPnP || cfg.Service.UPnP2)
	in.UPnP = &model.UPnP{Enabled: on, Mappings: []model.UPnPMapping{}, MappingsUnknown: on}
	snap := build(name, KindEdgeOS, raw, &in)
	// SNMP was asked and didn't answer: the clients keep their last state.
	if slices.ContainsFunc(missed, func(m string) bool { return strings.HasPrefix(m, edARPPart) }) {
		snap.Unread = append(snap.Unread, "client:")
	}
	// Without the ARP table, these name what another source finds, like the same
	// router's ARP table over SNMP (decision 0181).
	for _, l := range in.Leases {
		if l.Hostname == "" {
			continue
		}
		rank := model.NameLease
		if l.Static {
			rank = model.NameChosen
		}
		snap.Names = append(snap.Names, model.NameHint{MAC: l.MAC, IP: l.IP, Name: l.Hostname, Rank: rank, Source: name})
	}
	return snap, nil
}

// edForwards reads both places a forward can be made: the Port Forwarding
// page and destination NAT rules.
func edForwards(in *info, conf *edConfig) {
	cfg := &conf.Get
	for _, id := range sortedKeys(cfg.PortForward.Rule) {
		f := cfg.PortForward.Rule[id]
		in.Forwards = append(in.Forwards, model.Forward{Name: f.Description, Interface: cfg.PortForward.WAN,
			Protocol: edProto(f.Protocol), ExtPort: portOnly(f.Port), IntIP: f.To.Address, IntPort: portOnly(f.To.Port),
			Enabled: !bool(f.Disable)})
	}
	// A rule for traffic that comes in from a private network of the router's
	// own (all DNS to a Pi-hole) opens nothing to the internet.
	inside := map[string]bool{}
	for _, n := range in.Networks {
		a, err := netip.ParseAddr(n.Address)
		inside[n.Interface] = err == nil && a.IsPrivate() && n.Role != model.RoleWAN
	}
	groups := &cfg.Firewall.Group
	for _, id := range sortedKeys(cfg.Service.NAT.Rule) {
		r := cfg.Service.NAT.Rule[id]
		if r.Type != "destination" || bool(r.Exclude) || inside[r.In] {
			continue
		}
		dst, src := r.Destination, r.Source
		// A group that isn't in the config is one EdgeOS makes itself: an
		// interface's own address (ADDRv4_eth0).
		in.Forwards = append(in.Forwards, model.Forward{Name: r.Description, Interface: r.In, Protocol: edProto(r.Protocol),
			ExtPort: portOnly(cmp.Or(dst.Port, strings.Join(groups.Port.get(dst.Group.Port).Port, ","), dst.Group.Port)),
			ExtIP:   cmp.Or(dst.Address, strings.Join(groups.Address.get(dst.Group.Address).Address, ",")),
			// A group that can't be resolved still limits who may use it: its name says so.
			FromNet: cmp.Or(src.Address, strings.Join(groups.Address.get(src.Group.Address).Address, ","),
				strings.Join(groups.Network.get(src.Group.Network).Network, ","), src.Group.Address, src.Group.Network),
			IntIP: r.Inside.Address, IntPort: portOnly(r.Inside.Port), Enabled: !bool(r.Disable)})
	}
}

// edLeaseList lists the leases that haven't run out, and the reservations.
func edLeaseList(in *info, conf *edConfig, leases *edLeases, at time.Time) {
	reserved := map[string]bool{}
	for _, s := range conf.Get.Service.DHCP.Shared {
		for _, cidr := range sortedKeys(s.Val.Subnet) {
			for _, h := range s.Val.Subnet[cidr].Static {
				if h.IP == "" {
					continue
				}
				reserved[h.IP] = true
				in.Leases = append(in.Leases, model.Lease{IP: h.IP, MAC: model.MustMAC(h.MAC), Hostname: clean(h.Name),
					Static: true, Network: networkOf(in.Networks, h.IP)})
			}
		}
	}
	for _, s := range leases.Servers {
		for _, ip := range sortedKeys(s.Val) {
			l := s.Val[ip]
			if reserved[ip] {
				continue
			}
			x := model.Lease{IP: ip, MAC: model.MustMAC(l.MAC), Hostname: clean(l.Hostname), Network: networkOf(in.Networks, ip)}
			if t, err := time.Parse("2006/01/02 15:04:05", l.Expiration); err == nil {
				if !at.IsZero() && t.Before(at) {
					continue
				}
				x.Expires = &t
			}
			in.Leases = append(in.Leases, x)
		}
	}
}

// edVersion is the version in "EdgeRouter.ER-e50.v2.0.9-hotfix.7.5622731.230615.0857",
// as the web UI cuts it: without the platform, and the build, date and time.
func edVersion(s string) string {
	p := strings.Split(s, ".")
	if len(p) < 6 {
		return ""
	}
	return strings.TrimPrefix(strings.Join(p[2:len(p)-3], "."), "v")
}

func edProto(p string) string { return proto(strings.ReplaceAll(p, "_", "/")) }

func edTunnel(name string) bool {
	for _, p := range []string{"vtun", "wg", "tun", "vti", "l2tp", "pptp"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func edKind(name string) model.InterfaceKind {
	switch {
	case strings.HasPrefix(name, "eth"):
		return model.IfEthernet
	case strings.HasPrefix(name, "switch"), strings.HasPrefix(name, "br"):
		return model.IfBridge
	case strings.HasPrefix(name, "bond"):
		return model.IfBond
	}
	return model.IfVirtual
}
