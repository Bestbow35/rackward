// Package unifi reads a UniFi Network application (UniFi OS console or a
// self-hosted controller) with a View Only account. GET only, apart from the
// login/logout POSTs. See README.md.
package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "unifi"

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.UniFi {
			if !c.Enabled {
				continue
			}
			x, err := New(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

// Raw file names.
const (
	FileSelf    = "self.json"
	FileDevices = "stat/device.json"
	FileClients = "stat/sta.json"
	// M16 (decision 0031): networks, port profiles, known clients (for
	// reservations) and port forwards. Optional: older recordings lack them.
	FileNetworks     = "rest/networkconf.json"
	FilePortProfiles = "rest/portconf.json"
	FileUsers        = "rest/user.json"
	FileForwards     = "rest/portforward.json"
	// M17 (decision 0032): the gateway's UPnP setting.
	FileSettings = "rest/setting.json"
	FileV2       = "v2/device.json"
)

// Collector reads one UniFi site.
type Collector struct {
	cfg    config.UniFi
	log    *slog.Logger
	hc     *http.Client
	logHC  *http.Client // own cookie jar: a log read and a cycle never share a session
	base   string
	prefix string // "/proxy/network" on UniFi OS

	appsMu     sync.Mutex
	lastSystem []byte // the last answer about the applications, for a cycle the console is too busy
}

// New builds a collector from its config entry.
func New(c config.UniFi, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	x := &Collector{cfg: c, log: log, base: strings.TrimRight(c.URL, "/")}
	login, logout := "/api/auth/login", "/api/auth/logout"
	if c.Flavor == "controller" {
		login, logout = "/api/login", "/api/logout"
	} else {
		x.prefix = "/proxy/network"
	}
	opts := httpx.Options{
		Collector:  c.Name,
		Insecure:   c.Insecure,
		CAFile:     c.CAFile,
		CertSHA256: c.CertSHA256,
		Log:        log,
		Timeout:    20 * time.Second,
		Cookies:    true,
		AllowWrite: []string{"POST " + login, "POST " + logout},
	}
	if c.APIKey != "" {
		key := c.APIKey
		opts.Auth = func(r *http.Request) { r.Header.Set("X-API-KEY", key) }
	}
	hc, err := httpx.New(opts)
	if err != nil {
		return nil, err
	}
	x.hc = hc
	// The system log is read with a POST that only queries (decision 0021).
	opts.AllowWrite = append(opts.AllowWrite, "POST "+x.systemLogPath())
	if x.logHC, err = httpx.New(opts); err != nil {
		return nil, err
	}
	return x, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.cfg.Name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	snap, err := Parse(c.cfg.Name, raw)
	if err == nil {
		for _, w := range snap.Warnings {
			if strings.Contains(w, "is_super") {
				c.log.Warn(w, "collector", c.cfg.Name)
			}
		}
	}
	return snap, err
}

// Fetch logs in (unless an API key is set), reads every endpoint and logs out.
func (c *Collector) Fetch(ctx context.Context) (raw collector.Raw, err error) {
	csrf := ""
	if c.cfg.APIKey == "" {
		csrf, err = c.login(ctx)
		if err != nil {
			return nil, err
		}
		defer func() {
			// Logout must run even if ctx expired; give it its own short deadline.
			lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if lerr := c.logout(lctx, csrf); lerr != nil {
				c.log.Debug("unifi logout failed", "collector", c.cfg.Name, "err", lerr)
			}
		}()
	}
	site := url.PathEscape(c.cfg.Site)
	raw = collector.Raw{}
	for _, e := range []struct {
		file, path string
		required   bool
	}{
		{FileSelf, c.prefix + "/api/self", false},
		{FileDevices, c.prefix + "/api/s/" + site + "/stat/device", true},
		{FileClients, c.prefix + "/api/s/" + site + "/stat/sta", true},
		{FileV2, c.prefix + "/v2/api/site/" + site + "/device", false},
		{FileNetworks, c.prefix + "/api/s/" + site + "/rest/networkconf", false},
		{FilePortProfiles, c.prefix + "/api/s/" + site + "/rest/portconf", false},
		{FileUsers, c.prefix + "/api/s/" + site + "/rest/user", false},
		{FileForwards, c.prefix + "/api/s/" + site + "/rest/portforward", false},
		{FileSettings, c.prefix + "/api/s/" + site + "/rest/setting", false},
		// M20: the rest of the site's settings, for its config history.
		{FileWLANs, c.prefix + "/api/s/" + site + "/rest/wlanconf", false},
		{FileFirewallRules, c.prefix + "/api/s/" + site + "/rest/firewallrule", false},
		{FileFirewallGroups, c.prefix + "/api/s/" + site + "/rest/firewallgroup", false},
		{FileFirewallPolicies, c.prefix + "/v2/api/site/" + site + "/firewall-policies", false},
		{FileRouting, c.prefix + "/api/s/" + site + "/rest/routing", false},
		{FileDynamicDNS, c.prefix + "/api/s/" + site + "/rest/dynamicdns", false}, //nolint:misspell // the API's name
		{FileRadius, c.prefix + "/api/s/" + site + "/rest/radiusprofile", false},
	} {
		body, err := httpx.Get(ctx, c.hc, c.base+e.path)
		if err != nil {
			if e.required || ctx.Err() != nil {
				return nil, err
			}
			c.log.Debug("unifi optional endpoint failed", "collector", c.cfg.Name, "path", e.path, "err", err)
			continue
		}
		raw[e.file] = body
	}
	c.fetchApps(ctx, raw)
	return raw, nil
}

func (c *Collector) loginPath() string {
	if c.cfg.Flavor == "controller" {
		return "/api/login"
	}
	return "/api/auth/login"
}

func (c *Collector) login(ctx context.Context) (string, error) { return c.loginWith(ctx, c.hc) }

func (c *Collector) loginWith(ctx context.Context, hc *http.Client) (string, error) {
	body, err := json.Marshal(map[string]any{"username": c.cfg.Username, "password": c.cfg.Password})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+c.loginPath(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	_, hdr, err := httpx.Do(hc, req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == 400 || se.Code == 401 || se.Code == 403) {
			return "", fmt.Errorf("unifi login refused (HTTP %d): check username/password; MFA must be off for this account", se.Code)
		}
		return "", fmt.Errorf("unifi login: %w", err)
	}
	return hdr.Get("X-Csrf-Token"), nil
}

func (c *Collector) logout(ctx context.Context, csrf string) error {
	return c.logoutWith(ctx, c.hc, csrf)
}

func (c *Collector) logoutWith(ctx context.Context, hc *http.Client, csrf string) error {
	p := "/api/auth/logout"
	if c.cfg.Flavor == "controller" {
		p = "/api/logout"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+p, nil)
	if err != nil {
		return err
	}
	if csrf != "" {
		req.Header.Set("X-Csrf-Token", csrf)
	}
	_, _, err = httpx.Do(hc, req)
	return err
}

// Parse turns UniFi API responses into a snapshot.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)

	if b, ok := raw[FileSelf]; ok {
		var self Self
		if err := json.Unmarshal(b, &self); err != nil {
			return nil, fmt.Errorf("unifi %s: %w", FileSelf, err)
		}
		if len(self.Data) > 0 && self.Data[0].IsSuper {
			snap.Warnf("unifi account is_super=true: use a View Only account (setup guide §3)")
		}
	}

	var devs Devices
	if err := decode(raw, FileDevices, &devs); err != nil {
		return nil, err
	}
	var clients Clients
	if err := decode(raw, FileClients, &clients); err != nil {
		return nil, err
	}

	st, err := readSite(raw)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}  // MACs of devices UniFi itself manages
	onWiFi := map[string]bool{} // MACs the controller has as wireless clients
	for _, cl := range clients.Data {
		if mac := model.MustMAC(cl.MAC); mac != "" && !cl.IsWired {
			onWiFi[mac] = true
		}
	}
	var gw *wireDevice
	for i, d := range devs.Data {
		parseDevice(snap, d, st)
		known[model.MustMAC(d.MAC)] = true
		if gw == nil && deviceKind(d.Type) == model.KindRouter && model.MustMAC(d.MAC) != "" {
			gw = &devs.Data[i]
		}
	}
	gwKey := ""
	if gw != nil {
		gwKey = "mac:" + model.MustMAC(gw.MAC)
	}
	if err := parseConfigs(snap, raw, gwKey); err != nil {
		return nil, err
	}
	if st != nil {
		key := gwKey
		ri, err := st.routerInfo(name, key, gw, clients.Data, raw)
		if err != nil {
			return nil, err
		}
		snap.Routers = []model.RouterInfo{ri}
	}

	if b, ok := raw[FileV2]; ok {
		var v2 V2Devices
		if err := json.Unmarshal(b, &v2); err != nil {
			return nil, fmt.Errorf("unifi %s: %w", FileV2, err)
		}
		groups := make([]string, 0, len(v2))
		for g := range v2 {
			groups = append(groups, g)
		}
		sort.Strings(groups)
		for _, g := range groups {
			if g == "network_devices" {
				continue // same devices as stat/device, with less detail
			}
			for _, d := range v2[g] {
				mac := model.MustMAC(d.MAC)
				if mac == "" || known[mac] {
					continue
				}
				known[mac] = true
				dev := model.Device{
					Key:    "mac:" + mac,
					Kind:   model.KindOther,
					Name:   d.Name,
					Vendor: "Ubiquiti",
					Model:  d.Model,
					MgmtIP: ip(d.IP),
					Status: state(d.State),
					MACs:   []string{mac},
					Source: Kind,
				}
				snap.Devices = append(snap.Devices, dev)
				// A Wi-Fi camera has no network port: its interface is its radio.
				kind := model.IfEthernet
				if onWiFi[mac] {
					kind = model.IfWireless
				}
				snap.Interfaces = append(snap.Interfaces, model.Interface{
					DeviceKey: dev.Key, MAC: mac, Kind: kind, OperUp: dev.Status == model.StatusUp, Source: Kind,
				})
				addAddr(snap, dev.Key, "", dev.MgmtIP)
			}
		}
	}

	ports := map[string]map[int]bool{} // the ports of each device that lists them
	for _, d := range devs.Data {
		for _, p := range d.PortTable {
			mac := model.MustMAC(d.MAC)
			if ports[mac] == nil {
				ports[mac] = map[int]bool{}
			}
			ports[mac][p.PortIdx] = true
		}
	}
	for _, cl := range clients.Data {
		parseClient(snap, cl, known, ports)
	}
	parseWiFi(snap, devs.Data, clients.Data)
	if err := parseApps(snap, raw, func(sys *System) string {
		if mac := model.MustMAC(sys.MAC); mac != "" {
			for i := range snap.Devices {
				if d := &snap.Devices[i]; slices.Contains(d.MACs, mac) {
					return d.Key
				}
			}
		}
		// Without a MAC that is known: the gateway, when the console is its very model.
		if gw != nil && sys.Hardware.Shortname != "" && strings.EqualFold(sys.Hardware.Shortname, gw.Model) {
			return gwKey
		}
		return ""
	}); err != nil {
		return nil, err
	}
	snap.Sort()
	return snap, nil
}

func decode(raw collector.Raw, file string, v any) error {
	b, ok := raw[file]
	if !ok {
		return fmt.Errorf("unifi: %s missing", file)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("unifi %s: %w", file, err)
	}
	return nil
}

func portName(idx int) string { return fmt.Sprintf("Port %d", idx) }

func parseDevice(snap *collector.Snapshot, d wireDevice, st *site) {
	mac := model.MustMAC(d.MAC)
	if mac == "" {
		snap.Warnf("stat/device: device %q has no MAC, skipped", d.Name)
		return
	}
	dev := model.Device{
		Key:       "mac:" + mac,
		Kind:      deviceKind(d.Type),
		Name:      d.Name,
		Vendor:    "Ubiquiti",
		ModelCode: d.Model,
		Serial:    d.Serial,
		OSVersion: d.Version,
		ChassisID: mac,
		MACs:      []string{mac},
		Status:    state(d.State),
		Source:    Kind,
	}
	// On gateways "ip" is the WAN address; lan_ip is how the LAN reaches it.
	dev.MgmtIP = ip(d.LanIP)
	if dev.MgmtIP == "" {
		dev.MgmtIP = ip(d.IP)
	}
	addAddr(snap, dev.Key, "", dev.MgmtIP)
	if s := d.Stats; s != nil && dev.Status == model.StatusUp {
		u := model.Usage{DeviceKey: dev.Key, Source: Kind, UptimeS: rawFloat(s.Uptime)}
		if len(s.CPU) > 0 && len(s.Mem) > 0 {
			u.CPUPct, u.MemPct = model.F(rawFloat(s.CPU)), model.F(rawFloat(s.Mem))
		}
		snap.Usage = append(snap.Usage, u)
	}
	if d.Version != "" {
		// Firmware (M19): the controller's own list says whether there's newer.
		u := model.UpdateInfo{DeviceKey: dev.Key, Source: snap.Collector, Product: "UniFi firmware", Current: d.Version}
		if d.Upgradable && d.UpgradeToFirmware != "" && d.UpgradeToFirmware != d.Version {
			u.Latest = d.UpgradeToFirmware
		}
		snap.Updates = append(snap.Updates, u)
	}

	ifaces := map[int]*model.Interface{}
	var order []int
	add := func(i *model.Interface) {
		if _, dup := ifaces[i.PortIndex]; !dup {
			order = append(order, i.PortIndex)
		}
		ifaces[i.PortIndex] = i
	}
	for _, p := range d.PortTable {
		if p.PortIdx <= 0 {
			continue
		}
		i := &model.Interface{
			DeviceKey: dev.Key,
			Name:      portName(p.PortIdx),
			Label:     p.Name,
			MAC:       model.MustMAC(p.MAC),
			Kind:      mediaKind(p.Media),
			PortIndex: p.PortIdx,
			OperUp:    p.Up,
			PoEWatts:  rawFloat(p.PoEPower),
			Source:    Kind,
		}
		if p.Up {
			i.SpeedMbps = p.Speed
		}
		if st != nil && deviceKind(d.Type) != model.KindAP {
			if nat, tagged, ok := st.portVLANs(&p); ok {
				i.NativeVLAN, i.TaggedVLANs = nat, tagged
			}
		}
		if p.Ifname != "" {
			i.Aliases = append(i.Aliases, p.Ifname)
		}
		if p.Name != "" && p.Name != i.Name {
			i.Aliases = append(i.Aliases, p.Name)
		}
		// LAGs (unverified on a live LAG; no lab LAG on UniFi yet): members carry
		// the primary port's index in aggregated_by.
		if by := rawInt(p.AggregatedBy); by > 0 {
			i.BondParent = fmt.Sprintf("LAG %d", by)
		} else if p.LagMember {
			i.BondParent = fmt.Sprintf("LAG %d", p.PortIdx)
		}
		add(i)
	}
	// ethernet_table: per-port MACs on gateways, single-port devices (APs),
	// and internal MACs (switch CPU, srv0, rt0) that identify the device.
	for _, e := range d.EthernetTable {
		emac := model.MustMAC(e.MAC)
		idx := e.PortIdx
		if idx == 0 && e.NumPort == 1 && len(d.PortTable) == 0 {
			idx = 1
			if d.Uplink != nil && d.Uplink.PortIdx > 0 {
				idx = d.Uplink.PortIdx
			}
		}
		if i, ok := ifaces[idx]; ok && idx > 0 {
			if i.MAC == "" {
				i.MAC = emac
			}
			if e.Name != "" && !slices.Contains(i.Aliases, e.Name) {
				i.Aliases = append(i.Aliases, e.Name)
			}
			continue
		}
		if idx > 0 && len(d.PortTable) == 0 {
			i := &model.Interface{
				DeviceKey: dev.Key, Name: portName(idx), MAC: emac, Kind: model.IfEthernet,
				PortIndex: idx, Source: Kind,
			}
			if e.Name != "" {
				i.Aliases = []string{e.Name}
			}
			if d.Uplink != nil && d.Uplink.PortIdx == idx {
				i.OperUp = true
			}
			add(i)
			continue
		}
		if emac != "" && !slices.Contains(dev.MACs, emac) {
			dev.MACs = append(dev.MACs, emac)
		}
	}
	snap.Devices = append(snap.Devices, dev)

	lags := map[string]bool{}
	for _, idx := range order {
		i := ifaces[idx]
		snap.Interfaces = append(snap.Interfaces, *i)
		if i.BondParent != "" && !lags[i.BondParent] {
			lags[i.BondParent] = true
			snap.Interfaces = append(snap.Interfaces, model.Interface{
				DeviceKey: dev.Key, Name: i.BondParent, Kind: model.IfBond, Source: Kind,
			})
		}
	}

	for _, l := range d.LLDPTable {
		local := ""
		if l.LocalPortIdx > 0 {
			local = portName(l.LocalPortIdx)
		} else {
			for _, i := range ifaces {
				if slices.Contains(i.Aliases, l.LocalPortName) {
					local = i.Name
				}
			}
		}
		if local == "" && (strings.HasPrefix(l.LocalPortName, "vwire") || strings.HasPrefix(l.LocalPortName, "mld")) {
			continue // the other end of a mesh uplink, not a port: parseWiFi has it (decision 0152)
		}
		if local == "" {
			snap.Warnf("stat/device %s: LLDP entry on unknown local port %q", d.Name, l.LocalPortName)
			continue
		}
		n := model.Neighbor{
			DeviceKey: dev.Key,
			LocalPort: local,
			Protocol:  "lldp",
			ChassisID: macOr(l.ChassisID),
			PortID:    portID(l.PortID),
			PortDesc:  l.PortDesc,
			SysName:   l.SysName,
			Source:    Kind,
		}
		for _, a := range l.MgmtIPs {
			if x := ip(a); x != "" {
				n.MgmtIPs = append(n.MgmtIPs, x)
			}
		}
		snap.Neighbors = append(snap.Neighbors, n)
	}
}

func parseClient(snap *collector.Snapshot, cl wireClient, known map[string]bool, ports map[string]map[int]bool) {
	mac := model.MustMAC(cl.MAC)
	if mac == "" {
		return
	}
	swMAC := model.MustMAC(cl.SwMAC)
	if cl.IsWired && swMAC != "" && cl.SwPort > 0 {
		// UniFi can name a port the switch doesn't have (issue 7: port 8 of a 5-port Flex Mini).
		missing := ports[swMAC] != nil && !ports[swMAC][cl.SwPort]
		if missing {
			snap.Warnf("stat/sta: client %s is on port %d of switch %s, which has no such port: no cable drawn", mac, cl.SwPort, swMAC)
		}
		snap.FDB = append(snap.FDB, model.FDBEntry{
			DeviceKey: "mac:" + swMAC, Port: portName(cl.SwPort), MAC: mac, VLAN: cl.VLAN, Source: Kind, NoSuchPort: missing,
		})
	}
	if known[mac] {
		return // a UniFi-managed device listed again as a client: same thing, already reported
	}
	known[mac] = true
	// An alias someone gave it in UniFi is a chosen name; its hostname is
	// what it announced (DNS records and reservations rank above that: M15).
	host := collector.HostName(cl.Hostname)
	name, rank := cl.Name, model.NameChosen
	if name == "" {
		name, rank = host, model.NameLease
	}
	dev := model.Device{
		Key:      "client:" + mac,
		Kind:     model.KindClient,
		Name:     name,
		NameRank: rank,
		Hostname: host,
		Vendor:   cl.OUI,
		MgmtIP:   ip(cl.IP),
		Status:   model.StatusUp,
		Observed: true,
		Source:   Kind,
	}
	snap.Devices = append(snap.Devices, dev)
	kind := model.IfWireless
	if cl.IsWired {
		kind = model.IfEthernet
	}
	snap.Interfaces = append(snap.Interfaces, model.Interface{
		DeviceKey: dev.Key, MAC: mac, Kind: kind, OperUp: true, Source: Kind,
	})
	addAddr(snap, dev.Key, "", dev.MgmtIP)
}

func addAddr(snap *collector.Snapshot, key, iface, a string) {
	if a == "" {
		return
	}
	snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: key, Interface: iface, IP: a, Source: Kind})
}

func deviceKind(t string) model.DeviceKind {
	switch t {
	case "usw":
		return model.KindSwitch
	case "uap":
		return model.KindAP
	case "udm", "ugw", "uxg", "ucg":
		return model.KindRouter
	}
	return model.KindOther
}

func mediaKind(m string) model.InterfaceKind {
	switch strings.ToUpper(m) {
	case "FE", "GE", "2P5GE", "5GE", "10GE":
		return model.IfRJ45
	case "SFP":
		return model.IfSFP
	case "SFP+":
		return model.IfSFPPlus
	case "SFP28":
		return model.IfSFP28
	case "QSFP", "QSFP+", "QSFP28":
		return model.IfQSFP
	}
	return model.IfEthernet
}

func state(s int) model.Status {
	if s == 1 {
		return model.StatusUp
	}
	if s == 0 {
		return model.StatusDown
	}
	return model.StatusUnknown
}

func ip(s string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || a.IsLoopback() || a.IsUnspecified() {
		return ""
	}
	return a.Unmap().String()
}

func macOr(s string) string {
	if m := model.MustMAC(s); m != "" {
		return m
	}
	return s
}

// portID strips UniFi's rendering of the LLDP port-ID subtype "local"
// ("local Port 18") and normalises MAC-type port IDs.
func portID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "local ")
	return macOr(s)
}
