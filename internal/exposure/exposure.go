// Package exposure lists what the internet can reach in a lab and grades it
// (M17, decision 0032): port forwards, UPnP mappings, tunnels' names, VPN
// servers, and names on a reverse proxy that a forward makes reachable.
//
// It is pure and depends on model only: internal/diff uses Collect to raise
// exposure_new / exposure_gone, and the API uses Collect + Grade (with the
// services and web pages it knows) for the Exposure page.
package exposure

import (
	"cmp"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Kinds of exposure.
const (
	KindForward = "forward" // a port forward on a router
	KindUPnP    = "upnp"    // a port a device opened through UPnP / NAT-PMP
	KindTunnel  = "tunnel"  // a name or port a tunnel (Cloudflare, Pangolin) serves
	KindDomain  = "domain"  // a name on a reverse proxy that a forward reaches
	KindVPN     = "vpn"     // a VPN server
)

// Item is one thing the internet can reach.
type Item struct {
	Key      string `json:"key"` // stable across cycles
	Kind     string `json:"kind"`
	Source   string `json:"source"`              // the router / proxy / tunnel source
	RouterID string `json:"router_id,omitempty"` // the router's device (forwards, UPnP, VPN)
	ProxyID  string `json:"proxy_id,omitempty"`  // the proxy's device (domains)
	Label    string `json:"label"`               // one line: "TCP 443 → 10.0.0.12:443"

	Protocol string `json:"protocol,omitempty"` // tcp | udp | tcp/udp
	ExtPort  string `json:"ext_port,omitempty"` // the port the internet connects to
	Host     string `json:"host,omitempty"`     // a domain (tunnel, domain)
	Path     string `json:"path,omitempty"`

	// Where it goes: an address and port (forward, UPnP), or a backend URL
	// (tunnel, domain). Empty for a VPN server (the router itself).
	TargetIP   string `json:"target_ip,omitempty"`
	TargetPort int    `json:"target_port,omitempty"`
	Backend    string `json:"backend,omitempty"`
	TLS        bool   `json:"tls,omitempty"` // the internet side is TLS (a proxy's HTTPS name, a tunnel)

	Via  string `json:"via,omitempty"`  // how it's reached: "TCP 443 forward on gw-01", "Cloudflare Tunnel home"
	Peer string `json:"peer,omitempty"` // a site-to-site VPN: the only address it accepts

	Login string `json:"login,omitempty"` // what its proxy asks a visitor for first (model.Route.Login)
}

// Collect lists every exposure. owner tells which device has an address
// ("" = none known): a reverse proxy's names are exposed when a forward goes
// to the proxy's device on 80 or 443, or to another address the source answers its names at (entrances, which may be nil:
// a cluster's nodes or its load balancer, decision 0143).
func Collect(routers []model.RouterInfo, routes []model.Route, owner func(ip string) string, entrances func(source string) []string) []Item {
	var out []Item
	type fwdTo struct {
		item  Item
		proto string
	}
	byDev, byIP := map[string][]fwdTo{}, map[string][]fwdTo{}
	for _, ri := range routers {
		for _, f := range ri.Forwards {
			if !f.Enabled || f.IntIP == "" {
				continue
			}
			port := f.IntPort
			if port == "" {
				port = f.ExtPort
			}
			it := Item{Key: KindForward + "|" + ri.Source + "|" + f.Key(), Kind: KindForward, Source: ri.Source,
				RouterID: ri.DeviceID, Protocol: f.Protocol, ExtPort: f.ExtPort, TargetIP: f.IntIP,
				TargetPort: firstPort(port), Via: "forward on " + ri.Source}
			it.Label = protoText(f.Protocol) + " " + f.ExtPort + " → " + hostPort(f.IntIP, port)
			if f.Name != "" {
				it.Label += " (" + f.Name + ")"
			}
			if f.FromNet != "" {
				it.Peer = f.FromNet
			}
			out = append(out, it)
			byIP[f.IntIP] = append(byIP[f.IntIP], fwdTo{it, f.Protocol})
			if owner != nil {
				if d := owner(f.IntIP); d != "" {
					byDev[d] = append(byDev[d], fwdTo{it, f.Protocol})
				}
			}
		}
		if ri.UPnP != nil {
			for _, m := range ri.UPnP.Mappings {
				port := m.IntPort
				if port == "" {
					port = m.ExtPort
				}
				it := Item{Key: KindUPnP + "|" + ri.Source + "|" + m.Key(), Kind: KindUPnP, Source: ri.Source,
					RouterID: ri.DeviceID, Protocol: strings.ToLower(m.Protocol), ExtPort: m.ExtPort, TargetIP: m.IntIP,
					TargetPort: firstPort(port), Via: "UPnP on " + ri.Source}
				it.Label = protoText(it.Protocol) + " " + m.ExtPort + " → " + hostPort(m.IntIP, port)
				if m.Description != "" {
					it.Label += " (" + m.Description + ")"
				}
				out = append(out, it)
			}
		}
		for _, v := range ri.VPNServers {
			if !v.Enabled {
				continue
			}
			it := Item{Key: KindVPN + "|" + ri.Source + "|" + v.Key(), Kind: KindVPN, Source: ri.Source,
				RouterID: ri.DeviceID, Protocol: v.Protocol, ExtPort: v.Port, Peer: v.Peer, Via: "VPN on " + ri.Source}
			it.Label = vpnText(v.Kind) + " " + v.Name
			if v.Port != "" {
				it.Label += " (" + protoText(v.Protocol) + " " + v.Port + ")"
			}
			if v.Peer != "" {
				it.Label += " from " + v.Peer
			}
			out = append(out, it)
		}
	}
	for _, r := range routes {
		if !r.Enabled {
			continue
		}
		if r.Tunnel() {
			out = append(out, tunnelItem(&r))
			continue
		}
		// A proxy's name is reachable when a forward on 80 / 443 goes to the proxy.
		var to []fwdTo
		if r.DeviceID != "" {
			to = append(to, byDev[r.DeviceID]...)
		}
		if entrances != nil {
			for _, ip := range entrances(r.Source) {
				to = append(to, byIP[ip]...)
			}
		}
		for _, f := range to {
			if !ProtoTCP(f.proto) {
				continue
			}
			ext := f.item.ExtPort
			if want := map[bool]int{true: 443, false: 80}[r.TLS]; f.item.TargetPort != want {
				continue
			}
			it := Item{Key: KindDomain + "|" + r.Source + "|" + r.Host + r.Path + "|" + f.item.Key, Kind: KindDomain,
				Source: r.Source, ProxyID: r.DeviceID, RouterID: f.item.RouterID, Host: r.Host, Path: r.Path,
				Backend: r.Backend, TLS: r.TLS, Login: r.Login, Protocol: "tcp", ExtPort: ext, Label: r.Host + r.Path,
				Via: "proxy " + r.Source + ", reached by " + f.item.Label + " on " + f.item.Source}
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return dedupe(out)
}

// tunnelItem is a name or port that is public without a forward on this network's router.
func tunnelItem(r *model.Route) Item {
	it := Item{Key: KindTunnel + "|" + r.Source + "|" + r.Public(), Kind: KindTunnel, Source: r.Source, Host: r.Host, Path: r.Path,
		Backend: r.Backend, TLS: r.TLS || r.Proxy == "cloudflare", Login: r.Login, Protocol: "tcp", ExtPort: "80", Label: r.Public(),
		Via: "Cloudflare Tunnel " + r.Name}
	if it.TLS {
		it.ExtPort = "443"
	}
	if r.Proxy == "pangolin" {
		it.Via = "Pangolin " + cmp.Or(r.Name, r.Source)
	}
	if r.Port > 0 {
		it.Protocol, it.ExtPort = r.Protocol, strconv.Itoa(r.Port)
		it.Label = protoText(r.Protocol) + " " + it.ExtPort
		if r.Backend != "" {
			it.Label += " → " + r.Backend
		}
	}
	return it
}

func dedupe(in []Item) []Item {
	seen := map[string]bool{}
	out := in[:0]
	for _, x := range in {
		if !seen[x.Key] {
			seen[x.Key] = true
			out = append(out, x)
		}
	}
	return out
}

func firstPort(p string) int {
	lo, _, _ := strings.Cut(p, "-")
	lo, _, _ = strings.Cut(lo, ":")
	n, _ := strconv.Atoi(strings.TrimSpace(lo))
	return n
}

func hostPort(ip, port string) string {
	if port == "" {
		return ip
	}
	if a, err := netip.ParseAddr(ip); err == nil && a.Is6() {
		return "[" + ip + "]:" + port
	}
	return ip + ":" + port
}

func protoText(p string) string {
	switch strings.ToLower(p) {
	case "", "any":
		return "TCP/UDP"
	case "tcp/udp", "tcp_udp", "tcpudp":
		return "TCP/UDP"
	}
	return strings.ToUpper(p)
}

func vpnText(k string) string {
	switch k {
	case "wireguard":
		return "WireGuard"
	case "openvpn":
		return "OpenVPN"
	case "ipsec":
		return "IPsec"
	case "l2tp":
		return "L2TP"
	case "pptp":
		return "PPTP"
	case "ssl vpn":
		return "SSL VPN"
	}
	return k
}

// BackendHostPort splits a backend URL into host and port (the scheme's
// default when it has none).
func BackendHostPort(backend string) (string, int) {
	u, err := model.ParseBackend(backend)
	if err != nil || u.Host == "" {
		return "", 0
	}
	p := u.Port()
	if p == "" {
		p = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	n, _ := strconv.Atoi(p)
	return u.Hostname(), n
}
