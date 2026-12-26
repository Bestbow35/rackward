// Package router reads routers and firewalls (M13, decision 0028): OpenWrt
// (ubus over rpcd's JSON-RPC, a read-only ACL), OPNsense (its API, GET only)
// and pfSense (the REST API package v2, GET only). Each reports the router as
// a device with its ports and addresses, the hosts in its ARP table (observed
// records that feed correlation, like a controller's client list), its WAN
// gateways as health items, and its networks, VLANs, DHCP leases, port
// forwards and VPN peers (model.RouterInfo).
//
// Every reader parses its answers into one vendor-neutral shape (info), and
// build turns that into the snapshot, so the three behave the same.
package router

import (
	"cmp"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kinds.
const (
	KindOpenWrt  = "openwrt"
	KindOPNsense = "opnsense"
	KindPfSense  = "pfsense"
	// KindFritzBox is in fritzbox.go, KindVelop in velop.go.
)

// Shared raw file names.
const (
	FileMissing = "_missing.txt" // parts that weren't read, one per line: "<part>: <why>"
	FileHost    = "_host.txt"    // the router's address from its URL (management IP)
	FileAt      = "_at.txt"      // when it was read (RFC 3339): relative times are made absolute with it
)

// deviceKey is the router's own device in a snapshot.
const deviceKey = "router"

func init() {
	reg := func(kind string, build func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error),
		parse collector.ParseFunc) {
		collector.RegisterParser(kind, parse)
		collector.Register(kind, build)
	}
	reg(KindOpenWrt, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.OpenWrt {
			if c.Enabled {
				x, err := NewOpenWrt(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseOpenWrt)
	reg(KindOPNsense, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.OPNsense {
			if c.Enabled {
				x, err := NewOPNsense(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseOPNsense)
	reg(KindPfSense, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.PfSense {
			if c.Enabled {
				x, err := NewPfSense(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParsePfSense)
	reg(KindFritzBox, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.FritzBox {
			if c.Enabled {
				x, err := NewFritzBox(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseFritzBox)
	reg(KindVelop, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Velop {
			if c.Enabled {
				x, err := NewVelop(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseVelop)
}

// info is one router's state, vendor-neutral.
type info struct {
	Hostname, Vendor, Model, OS, OSVersion, Serial string

	Ports        []port
	Networks     []model.Network
	Gateways     []gateway
	GatewaysRead bool // the gateway status was read (else stored gateway health stays)
	Neighbors    []neighbor
	Leases       []model.Lease
	Forwards     []model.Forward
	Peers        []model.VPNPeer
	VPNServers   []model.VPNServer  // M17
	UPnP         *model.UPnP        // M17; nil = not read
	Updates      []model.UpdateInfo // what it says about its own firmware (FRITZ!Box, decision 0080)
	Missing      []string
}

// port is one of the router's interfaces: a NIC, a bridge, a VLAN, a tunnel.
type port struct {
	Name      string
	Label     string // the router's own description ("LAN", "IoT")
	MAC       string
	Kind      model.InterfaceKind
	Up        bool
	SpeedMbps int
	VLAN      int
	Parent    string   // a VLAN's parent, a bridge member's bridge
	Addrs     []string // "10.0.0.1/24"
}

// gateway is one upstream gateway as the router monitors it.
type gateway struct {
	Kind      model.HealthKind // "" = a WAN gateway; model.HealthVPN = a tunnel
	Rx, Tx    *uint64          // a tunnel's traffic counters, when read
	Name      string
	Interface string
	Address   string
	Monitor   string
	Status    model.HealthStatus
	Reason    string // why it isn't ok: "down", "packet loss 12 %"
	LossPct   *float64
	DelayMs   *float64
}

// neighbor is an ARP entry: a host the router can see on one of its networks.
type neighbor struct {
	MAC      string
	IP       string
	Iface    string
	Hostname string
}

// common is what every reader keeps about its source.
type common struct {
	name, kind string
	host       string // the router's address from its URL
}

func (c *common) Name() string { return c.name }
func (c *common) Kind() string { return c.kind }

// parseBase checks a source URL and returns it without a trailing slash.
func parseBase(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host, got %q", raw)
	}
	return u, nil
}

// stamp records the router's address and the read time in raw.
func stamp(raw collector.Raw, host string, now time.Time, missing []string) {
	if host != "" {
		raw[FileHost] = []byte(host + "\n")
	}
	raw[FileAt] = []byte(now.UTC().Format(time.RFC3339) + "\n")
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
}

// readStamp is stamp's inverse.
func readStamp(raw collector.Raw) (host string, at time.Time, missing []string) {
	host = strings.TrimSpace(string(raw[FileHost]))
	at, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(raw[FileAt])))
	for _, l := range strings.Split(string(raw[FileMissing]), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			missing = append(missing, l)
		}
	}
	return host, at, missing
}

// build turns a router's info into its snapshot.
func build(name, kind string, raw collector.Raw, in *info) *collector.Snapshot {
	snap := collector.NewSnapshot(name, kind)
	host, _, missing := readStamp(raw)
	in.Missing = append(missing, in.Missing...)
	for _, m := range in.Missing {
		snap.Warnf("%s", m)
	}

	dev := model.Device{Key: deviceKey, Kind: model.KindRouter, Name: in.Hostname, Hostname: in.Hostname,
		Vendor: in.Vendor, Model: in.Model, OS: in.OS, OSVersion: in.OSVersion, Serial: in.Serial,
		Status: model.StatusUp, MayBeGuest: true, Source: kind}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.Unmap().String()
	}
	if dev.Name == "" {
		dev.Name = name
	}

	// Ports. Bridges, VLANs and bonds share a NIC's MAC: only the first port
	// with a MAC carries it (physical ones first), so correlation reaches the
	// rest through it and no MAC appears twice on the device.
	ports := append([]port(nil), in.Ports...)
	sort.SliceStable(ports, func(i, j int) bool {
		pi, pj := ports[i].Kind.IsPhysical(), ports[j].Kind.IsPhysical()
		if pi != pj {
			return pi
		}
		return ports[i].Name < ports[j].Name
	})
	own := map[string]bool{}
	for _, p := range ports {
		mac := model.MustMAC(p.MAC)
		if mac != "" && (own[mac] || mac == "00:00:00:00:00:00") { // tunnels report all zeros
			mac = ""
		}
		if mac != "" {
			own[mac] = true
			if !slices.Contains(dev.MACs, mac) {
				dev.MACs = append(dev.MACs, mac)
			}
		}
		iface := model.Interface{DeviceKey: deviceKey, Name: p.Name, Label: p.Label, MAC: mac, Kind: p.Kind,
			OperUp: p.Up, SpeedMbps: p.SpeedMbps, Source: kind}
		if p.Kind == model.IfVLAN {
			iface.NativeVLAN = p.VLAN
		}
		if p.Kind != model.IfVLAN && p.Parent != "" {
			iface.Bridge = p.Parent
		}
		snap.Interfaces = append(snap.Interfaces, iface)
		for _, a := range p.Addrs {
			if pf, err := netip.ParsePrefix(a); err == nil {
				snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: deviceKey, Interface: p.Name,
					IP: pf.Addr().Unmap().String(), PrefixLen: pf.Bits(), VLAN: p.VLAN, Source: kind})
			} else if ad, err := netip.ParseAddr(a); err == nil {
				snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: deviceKey, Interface: p.Name,
					IP: ad.Unmap().String(), VLAN: p.VLAN, Source: kind})
			}
		}
	}
	snap.Devices = append(snap.Devices, dev)

	// The ARP table: hosts the router sees, as observed records (like a
	// controller's client list). They merge into known devices and guests by
	// MAC; unknown ones are clients. The router's own MACs are left out.
	names := map[string]string{}
	for _, l := range in.Leases {
		if m := model.MustMAC(l.MAC); m != "" && l.Hostname != "" {
			names[m] = l.Hostname
		}
	}
	byMAC := map[string]*model.Device{}
	var order []string
	for _, n := range in.Neighbors {
		mac := model.MustMAC(n.MAC)
		ip, err := netip.ParseAddr(n.IP)
		if mac == "" || own[mac] || err != nil || mac == "ff:ff:ff:ff:ff:ff" || mac == "00:00:00:00:00:00" {
			continue
		}
		d := byMAC[mac]
		if d == nil {
			d = &model.Device{Key: "client:" + mac, Kind: model.KindClient, Status: model.StatusUp,
				Observed: true, Source: kind}
			byMAC[mac] = d
			order = append(order, mac)
			snap.Interfaces = append(snap.Interfaces, model.Interface{DeviceKey: d.Key, MAC: mac,
				Kind: model.IfEthernet, OperUp: true, Source: kind})
		}
		ipS := ip.Unmap().String()
		if d.MgmtIP == "" {
			d.MgmtIP = ipS
		}
		if h := clean(n.Hostname); d.Hostname == "" && h != "" {
			d.Hostname = h
		}
		snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: d.Key, IP: ipS, Source: kind})
	}
	for _, mac := range order {
		d := byMAC[mac]
		if h := clean(names[mac]); h != "" {
			d.Hostname = h
		}
		d.Name, d.NameRank = d.Hostname, model.NameLease // announced (DHCP, the router's host hints)
		snap.Devices = append(snap.Devices, *d)
	}

	// WAN gateways: health items, read every cycle (the status costs one
	// call), so a WAN going down raises health_degraded at once.
	if in.GatewaysRead {
		snap.HealthRead = append(snap.HealthRead, deviceKey)
		for _, g := range in.Gateways {
			h := model.Health{DeviceKey: deviceKey, Kind: cmp.Or(g.Kind, model.HealthGateway), Name: g.Name, Status: g.Status,
				Source: kind, Detail: map[string]any{}}
			if g.Rx != nil && g.Tx != nil {
				h.Detail["rx_bytes"], h.Detail["tx_bytes"] = *g.Rx, *g.Tx
			}
			if g.Reason != "" {
				h.Reasons = []string{g.Reason}
			}
			for k, v := range map[string]string{"interface": g.Interface, "address": g.Address, "monitor": g.Monitor} {
				if v != "" {
					h.Detail[k] = v
				}
			}
			if g.LossPct != nil {
				h.Detail["loss_pct"] = *g.LossPct
			}
			if g.DelayMs != nil {
				h.Detail["delay_ms"] = *g.DelayMs
			}
			snap.Health = append(snap.Health, h)
		}
	}

	ri := model.RouterInfo{DeviceKey: deviceKey, Kind: kind, Source: name,
		Networks: in.Networks, Leases: in.Leases, Forwards: in.Forwards, Peers: in.Peers, Missing: in.Missing,
		VPNServers: in.VPNServers, UPnP: in.UPnP}
	sortInfo(&ri)
	if ri.Networks == nil {
		ri.Networks = []model.Network{}
	}
	if ri.Leases == nil {
		ri.Leases = []model.Lease{}
	}
	if ri.Forwards == nil {
		ri.Forwards = []model.Forward{}
	}
	if ri.Peers == nil {
		ri.Peers = []model.VPNPeer{}
	}
	snap.Routers = []model.RouterInfo{ri}
	for _, u := range in.Updates {
		u.DeviceKey, u.Source = deviceKey, name
		snap.Updates = append(snap.Updates, u)
	}
	snap.Sort()
	return snap
}

func sortInfo(ri *model.RouterInfo) {
	sort.SliceStable(ri.Networks, func(i, j int) bool {
		a, b := ri.Networks[i], ri.Networks[j]
		if ra, rb := roleRank(a.Role), roleRank(b.Role); ra != rb {
			return ra < rb
		}
		if a.VLAN != b.VLAN {
			return a.VLAN < b.VLAN
		}
		return a.Key() < b.Key()
	})
	sort.SliceStable(ri.Leases, func(i, j int) bool { return ipLess(ri.Leases[i].IP, ri.Leases[j].IP) })
	sort.SliceStable(ri.Forwards, func(i, j int) bool { return ri.Forwards[i].Key() < ri.Forwards[j].Key() })
	sort.SliceStable(ri.Peers, func(i, j int) bool { return ri.Peers[i].Key() < ri.Peers[j].Key() })
}

func roleRank(r string) int {
	switch r {
	case model.RoleWAN:
		return 0
	case model.RoleLAN:
		return 1
	case model.RoleVPN:
		return 2
	}
	return 3
}

func ipLess(a, b string) bool {
	x, e1 := netip.ParseAddr(a)
	y, e2 := netip.ParseAddr(b)
	if e1 != nil || e2 != nil {
		return a < b
	}
	return x.Less(y)
}

// --- small helpers shared by the readers ---

// clean is a hostname as people would use it, or "" ("*", "?", "-" are no name).
func clean(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "", "*", "?", "-", "unknown":
		return ""
	}
	return s
}

// cidrOf is the network of an "address/bits" ("10.0.20.1/24" → "10.0.20.0/24").
func cidrOf(a string) string {
	p, err := netip.ParsePrefix(a)
	if err != nil {
		return ""
	}
	return p.Masked().String()
}

// addrOf is the address of an "address/bits" (or a bare address).
func addrOf(a string) string {
	if p, err := netip.ParsePrefix(a); err == nil {
		return p.Addr().String()
	}
	if ad, err := netip.ParseAddr(a); err == nil {
		return ad.String()
	}
	return ""
}

// withMask joins an address and a dotted or numeric mask: "10.0.0.1/24".
func withMask(ip, mask string) string {
	if ip == "" {
		return ""
	}
	if strings.Contains(ip, "/") {
		return ip
	}
	if mask == "" {
		return ip
	}
	if n, err := strconv.Atoi(mask); err == nil {
		return ip + "/" + strconv.Itoa(n)
	}
	if m := net.ParseIP(mask).To4(); m != nil {
		ones, _ := net.IPv4Mask(m[0], m[1], m[2], m[3]).Size()
		return ip + "/" + strconv.Itoa(ones)
	}
	return ip
}

// num parses "12.5 %", "3.2 ms", "12.5", "~" (unknown) into a number.
func num(s string) *float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(s), "%"), "ms"))
	if s == "" || s == "~" {
		return nil
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return nil
	}
	return &f
}

// gatewayStatus grades a dpinger-style status word (OPNsense, pfSense).
func gatewayStatus(status string, loss, delay *float64) (model.HealthStatus, string) {
	s := strings.ToLower(strings.TrimSpace(status))
	switch {
	case s == "none" || s == "online" || s == "up":
		return model.HealthOK, ""
	case strings.Contains(s, "down"):
		return model.HealthDegraded, "gateway down"
	case strings.Contains(s, "loss"):
		if loss != nil {
			return model.HealthWarning, fmt.Sprintf("packet loss %.0f %%", *loss)
		}
		return model.HealthWarning, "packet loss"
	case strings.Contains(s, "delay") || strings.Contains(s, "latency"):
		if delay != nil {
			return model.HealthWarning, fmt.Sprintf("high latency (%.0f ms)", *delay)
		}
		return model.HealthWarning, "high latency"
	case s == "pending" || s == "":
		return model.HealthUnknown, ""
	}
	return model.HealthUnknown, "status " + s
}

// portOnly is a forward's port as written by people ("443", "8000-8010",
// "8000:8010" → "8000-8010"); "" for any.
func portOnly(p string) string {
	p = strings.TrimSpace(p)
	switch strings.ToLower(p) {
	case "", "any", "*":
		return ""
	}
	return strings.ReplaceAll(p, ":", "-")
}

// proto is a forward's protocol in Rackward's words.
func proto(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	p = strings.ReplaceAll(p, " ", "/")
	switch p {
	case "", "all", "any":
		return "any"
	case "udp/tcp":
		return "tcp/udp"
	}
	return p
}
