// Package mikrotik reads MikroTik RouterOS v7 devices over the REST API
// (HTTPS, a user in a read-only group). GET only, plus the read-only
// "monitor-slaves once" command for LACP partner data. See README.md.
package mikrotik

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "mikrotik"

func init() {
	collector.RegisterParser(Kind, func(name string, raw collector.Raw) (*collector.Snapshot, error) { return Parse(name, "", raw) })
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.MikroTik {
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

// Raw file names = REST path + ".json".
var getFiles = []struct {
	path     string
	required bool
}{
	{"system/identity", true},
	{"system/resource", false},
	{"system/routerboard", false},
	{"interface", true},
	{"interface/bonding", false},
	{"interface/bridge/host", false},
	{"interface/bridge", false},      // M16: VLAN filtering per bridge
	{"interface/bridge/port", false}, // M16: PVIDs
	{"interface/bridge/vlan", false}, // M16: tagged VLANs per port
	{"ip/neighbor", false},
	{"ip/address", false},
	{"ip/arp", false},                // decision 0161: the hosts it talks to, as clients
	{"system/package/update", false}, // M19: the last update check's result (reading starts none)
}

const monitorPath = "/rest/interface/bonding/monitor-slaves"

// MonitorFile is the raw file for one bond's monitor-slaves output.
func MonitorFile(bond string) string {
	return path.Join("interface/bonding/monitor-slaves", bond+".json")
}

// Collector reads one RouterOS device.
type Collector struct {
	name string
	base string
	host string // URL host, to pick the management address
	hc   *http.Client
	log  *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.MikroTik, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	user, pass := c.Username, c.Password
	hc, err := httpx.New(httpx.Options{
		Collector:  c.Name,
		Insecure:   c.Insecure,
		CAFile:     c.CAFile,
		CertSHA256: c.CertSHA256,
		Log:        log,
		Timeout:    15 * time.Second,
		Auth:       func(r *http.Request) { r.SetBasicAuth(user, pass) },
		// A monitor command with once="" reads state; it changes nothing.
		AllowWrite: []string{"POST " + monitorPath},
	})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/"), host: u.Hostname(), hc: hc, log: log}, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.name }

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
	return Parse(c.name, c.host, raw)
}

// Fetch reads every endpoint, then monitor-slaves for each 802.3ad bond.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	for _, e := range getFiles {
		b, err := httpx.Get(ctx, c.hc, c.base+"/rest/"+e.path)
		if err != nil {
			if e.required || ctx.Err() != nil {
				return nil, err
			}
			missing = append(missing, fmt.Sprintf("%s: %v", e.path, err))
			continue
		}
		raw[e.path+".json"] = b
	}
	// The rest of the configuration (M20): GETs, each optional and quiet (a
	// menu of a package that isn't installed is just left out).
	have := map[string]bool{}
	for _, e := range getFiles {
		have[e.path] = true
	}
	for _, m := range configMenus {
		if have[m] {
			continue
		}
		b, err := httpx.Get(ctx, c.hc, c.base+"/rest/"+m)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		raw[m+".json"] = b
	}
	// Wi-Fi (decision 0198): quiet like the menus above, and only the fields the parser reads are kept.
	for _, m := range wifiFiles {
		b, err := httpx.Get(ctx, c.hc, c.base+"/rest/"+m)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		if b, err = keepWiFiFields(m+".json", b); err != nil {
			missing = append(missing, fmt.Sprintf("%s: %v", m, err))
			continue
		}
		raw[m+".json"] = b
	}
	var bonds []Bond
	if b, ok := raw["interface/bonding.json"]; ok {
		if err := json.Unmarshal(b, &bonds); err != nil {
			return nil, fmt.Errorf("mikrotik interface/bonding: %w", err)
		}
	}
	for _, bd := range bonds {
		if bd.Mode != "802.3ad" {
			continue
		}
		body, _ := json.Marshal(map[string]string{"bond": bd.Name, "once": ""})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+monitorPath, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		out, _, err := httpx.Do(c.hc, req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			missing = append(missing, fmt.Sprintf("monitor-slaves %s: %v", bd.Name, err))
			continue
		}
		raw[MonitorFile(bd.Name)] = out
	}
	if len(missing) > 0 {
		raw["_missing.txt"] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

func decode[T any](raw collector.Raw, file string, required bool) (T, bool, error) {
	var v T
	b, ok := raw[file]
	if !ok {
		if required {
			return v, false, fmt.Errorf("mikrotik: %s missing", file)
		}
		return v, false, nil
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, false, fmt.Errorf("mikrotik %s: %w", file, err)
	}
	return v, true, nil
}

// Parse turns RouterOS REST responses into a snapshot. host is the address
// Rackward reaches the device on (used to pick the management IP).
func Parse(name, host string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	const src = Kind
	ident, _, err := decode[Identity](raw, "system/identity.json", true)
	if err != nil {
		return nil, err
	}
	res, _, err := decode[Resource](raw, "system/resource.json", false)
	if err != nil {
		return nil, err
	}
	rb, _, err := decode[Routerboard](raw, "system/routerboard.json", false)
	if err != nil {
		return nil, err
	}
	ifs, _, err := decode[[]Iface](raw, "interface.json", true)
	if err != nil {
		return nil, err
	}
	bonds, _, err := decode[[]Bond](raw, "interface/bonding.json", false)
	if err != nil {
		return nil, err
	}
	hosts, haveFDB, err := decode[[]BridgeHost](raw, "interface/bridge/host.json", false)
	if err != nil {
		return nil, err
	}
	neigh, _, err := decode[[]Neighbor](raw, "ip/neighbor.json", false)
	if err != nil {
		return nil, err
	}
	addrs, _, err := decode[[]Address](raw, "ip/address.json", false)
	if err != nil {
		return nil, err
	}
	brs, _, err := decode[[]Bridge](raw, "interface/bridge.json", false)
	if err != nil {
		return nil, err
	}
	bports, _, err := decode[[]BridgePort](raw, "interface/bridge/port.json", false)
	if err != nil {
		return nil, err
	}
	bvlans, _, err := decode[[]BridgeVLAN](raw, "interface/bridge/vlan.json", false)
	if err != nil {
		return nil, err
	}
	pvl := portVLANs(brs, bports, bvlans)

	mdl := rb.Model
	if mdl == "" {
		mdl = res.BoardName
	}
	dev := model.Device{
		Key:       "self",
		Kind:      model.KindRouter,
		Name:      ident.Name,
		Vendor:    "MikroTik",
		Model:     mdl,
		Serial:    rb.Serial,
		OS:        "RouterOS",
		OSVersion: firstWord(res.Version), // "7.16.1 (stable)"
		Status:    model.StatusUp,
		Source:    src,
	}
	if err := parseUpdates(snap, raw, dev.Key, dev.OSVersion, rb); err != nil {
		return nil, err
	}
	// CRS = MikroTik's "Cloud Router Switch" line, CSS = "Cloud Smart Switch".
	if strings.HasPrefix(mdl, "CRS") || strings.HasPrefix(mdl, "CSS") {
		dev.Kind = model.KindSwitch
	}

	bondOf := map[string]string{}
	for _, b := range bonds {
		for _, s := range strings.Split(b.Slaves, ",") {
			if s = strings.TrimSpace(s); s != "" {
				bondOf[s] = b.Name
			}
		}
	}
	partner := map[string]MonitorSlave{}
	for _, b := range bonds {
		ms, ok, err := decode[[]MonitorSlave](raw, MonitorFile(b.Name), false)
		if err != nil {
			return nil, err
		}
		if !ok && b.Mode == "802.3ad" {
			snap.Warnf("bond %s: monitor-slaves not read, LACP partner unknown", b.Name)
		}
		for _, m := range ms {
			partner[m.Interface] = m
		}
	}

	// Faceplate order: physical ports sorted naturally by their factory name.
	var phys []Iface
	for _, i := range ifs {
		if i.Type == "ether" {
			phys = append(phys, i)
		}
	}
	sort.SliceStable(phys, func(a, b int) bool { return naturalLess(defName(phys[a]), defName(phys[b])) })
	index := map[string]int{}
	for n, i := range phys {
		index[i.Name] = n + 1
	}

	known := map[string]bool{}
	for _, i := range ifs {
		x := model.Interface{
			DeviceKey:  dev.Key,
			Name:       i.Name,
			Label:      i.Comment,
			MAC:        model.MustMAC(i.MAC),
			Kind:       ifKind(i),
			PortIndex:  index[i.Name],
			OperUp:     i.Running == "true" && i.Disabled != "true",
			BondParent: bondOf[i.Name],
			Source:     src,
		}
		if i.DefaultName != "" && i.DefaultName != i.Name {
			x.Aliases = []string{i.DefaultName}
		}
		v, ok := pvl[i.Name]
		if !ok {
			v, ok = pvl[bondOf[i.Name]] // a bond member carries its bond's VLANs
		}
		if ok {
			x.NativeVLAN, x.TaggedVLANs, x.VLANAll = v.native, v.tagged, v.all
		}
		if p, ok := partner[i.Name]; ok {
			if m := model.MustMAC(p.PartnerSysID); model.UsableMAC(m) {
				x.LACPPartner = m
				x.LACPPartnerPort, _ = strconv.Atoi(p.PartnerPortNumber)
			}
		}
		if i.Type == "bridge" && x.MAC != "" && !slices.Contains(dev.MACs, x.MAC) {
			dev.MACs = append(dev.MACs, x.MAC)
		}
		known[i.Name] = true
		snap.Interfaces = append(snap.Interfaces, x)
	}

	for _, a := range addrs {
		if a.Disabled == "true" || a.Invalid == "true" {
			continue
		}
		p, err := netip.ParsePrefix(a.Address)
		if err != nil {
			continue
		}
		ip := p.Addr().String()
		snap.Addresses = append(snap.Addresses, model.Address{
			DeviceKey: dev.Key, Interface: a.Interface, IP: ip, PrefixLen: p.Bits(), Source: src,
		})
		if ip == host || dev.MgmtIP == "" {
			dev.MgmtIP = ip
		}
	}
	if dev.MgmtIP == "" {
		if a, err := netip.ParseAddr(host); err == nil {
			dev.MgmtIP = a.String()
		}
	}
	snap.Devices = append(snap.Devices, dev)
	if u := res.usage(dev.Key); !u.Empty() {
		snap.Usage = append(snap.Usage, u)
	}

	if !haveFDB {
		snap.Warnf("interface/bridge/host not read: no MAC table")
	}
	for _, h := range hosts {
		if h.Local == "true" || h.Disabled == "true" || h.Invalid == "true" {
			continue // the switch's own MACs
		}
		port := h.OnInterface
		if port == "" {
			port = h.Interface
		}
		m := model.MustMAC(h.MAC)
		if m == "" || port == "" {
			continue
		}
		vid, _ := strconv.Atoi(h.VID)
		snap.FDB = append(snap.FDB, model.FDBEntry{DeviceKey: dev.Key, Port: port, MAC: m, VLAN: vid, Source: src})
	}

	for _, n := range neigh {
		local := localPort(n.Interface, known, bondOf)
		if local == "" {
			snap.Warnf("ip/neighbor: entry on unknown interface %q", n.Interface)
			continue
		}
		proto := "mndp"
		switch by := n.DiscoveredBy; {
		case strings.Contains(by, "lldp"):
			proto = "lldp"
		case strings.Contains(by, "cdp"):
			proto = "cdp"
		}
		nb := model.Neighbor{
			DeviceKey: dev.Key,
			LocalPort: local,
			Protocol:  proto,
			ChassisID: macOr(n.MAC),
			PortID:    macOr(n.InterfaceName),
			SysName:   n.Identity,
			Source:    src,
		}
		for _, a := range []string{n.Address4, n.Address} {
			if ip, err := netip.ParseAddr(a); err == nil && !slices.Contains(nb.MgmtIPs, ip.String()) {
				nb.MgmtIPs = append(nb.MgmtIPs, ip.String())
			}
		}
		snap.Neighbors = append(snap.Neighbors, nb)
	}
	wifi, err := readWiFi(snap, raw, dev.Key)
	if err != nil {
		return nil, err
	}
	if err := parseClients(snap, raw, ifs, bports, hosts, addrs, dev.Kind == model.KindRouter, wifi.seen); err != nil {
		return nil, err
	}
	wifi.finish(snap)
	if m, ok := raw["_missing.txt"]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	if err := parseConfig(snap, raw, dev.Key); err != nil {
		return nil, err
	}
	snap.Sort()
	return snap, nil
}

// localPort picks the physical port from ip/neighbor's "interface", which can
// list several ("sfp-sfpplus1,bridge"). A bond member beats its bond.
func localPort(s string, known map[string]bool, bondOf map[string]string) string {
	var best string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if !known[p] {
			continue
		}
		if _, member := bondOf[p]; member || best == "" {
			best = p
		}
	}
	return best
}

func defName(i Iface) string {
	if i.DefaultName != "" {
		return i.DefaultName
	}
	return i.Name
}

func ifKind(i Iface) model.InterfaceKind {
	switch i.Type {
	case "bond":
		return model.IfBond
	case "bridge":
		return model.IfBridge
	case "vlan":
		return model.IfVLAN
	case "wlan", "wifi":
		return model.IfWireless
	case "ether":
	default:
		return model.IfVirtual
	}
	n := defName(i)
	switch {
	case strings.HasPrefix(n, "qsfp"):
		return model.IfQSFP
	case strings.HasPrefix(n, "sfp28"):
		return model.IfSFP28
	case strings.HasPrefix(n, "sfp-sfpplus"), strings.HasPrefix(n, "sfpplus"):
		return model.IfSFPPlus
	case strings.HasPrefix(n, "sfp"):
		return model.IfSFP
	case strings.HasPrefix(n, "ether"):
		return model.IfRJ45
	}
	return model.IfEthernet
}

// naturalLess compares strings with embedded numbers numerically
// ("sfp-sfpplus2" < "sfp-sfpplus10"); "ether" ports sort before the rest.
func naturalLess(a, b string) bool {
	ea, eb := strings.HasPrefix(a, "ether"), strings.HasPrefix(b, "ether")
	if ea != eb {
		return ea
	}
	for a != "" && b != "" {
		da, db := isDigit(a[0]), isDigit(b[0])
		if da && db {
			na, ra := leadingNum(a)
			nb, rb := leadingNum(b)
			if na != nb {
				return na < nb
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func leadingNum(s string) (int, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	n, _ := strconv.Atoi(s[:i])
	return n, s[i:]
}

func macOr(s string) string {
	if m := model.MustMAC(s); m != "" {
		return m
	}
	return s
}

func firstWord(s string) string {
	w, _, _ := strings.Cut(strings.TrimSpace(s), " ")
	return w
}
