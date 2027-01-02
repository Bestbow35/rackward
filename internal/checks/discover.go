package checks

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Port is a well-known port discovery tries on every guest.
type Port struct {
	Port int
	Name string // shown for non-HTTP services ("SSH"); HTTP ones are "HTTP :<port>"
	// TCP: a known non-HTTP protocol, checked by TCP connect without trying HTTP.
	TCP bool
}

// DefaultPorts are common homelab service ports (decision 0011). Only ports;
// nothing is guessed from a port about which app is behind it.
var DefaultPorts = []Port{
	{21, "FTP", true}, {22, "SSH", true}, {25, "SMTP", true}, {53, "DNS", true},
	{80, "", false}, {81, "", false}, {139, "NetBIOS", true}, {143, "IMAP", true}, {389, "LDAP", true},
	{443, "", false}, {445, "SMB", true}, {631, "", false}, {636, "LDAPS", true}, {873, "rsync", true},
	{993, "IMAPS", true}, {1880, "", false}, {1883, "MQTT", true}, {2049, "NFS", true}, {2283, "", false},
	{2342, "", false}, {3000, "", false}, {3001, "", false}, {3100, "", false}, {3306, "MySQL", true},
	{3389, "RDP", true}, {4533, "", false}, {5000, "", false}, {5001, "", false}, {5006, "", false},
	{5055, "", false}, {5201, "iperf3", true}, {5432, "PostgreSQL", true}, {5601, "", false},
	{5678, "", false}, {5900, "VNC", true}, {6262, "", false}, {6379, "Redis", true}, {6767, "", false}, {7575, "", false}, {7777, "", false},
	{7878, "", false}, {8000, "", false}, {8006, "", false}, {8007, "", false}, {8080, "", false},
	{8081, "", false}, {8083, "", false}, {8086, "", false}, {8088, "", false}, {8090, "", false},
	{8096, "", false}, {8112, "", false}, {8123, "", false}, {8181, "", false}, {8191, "", false},
	{8200, "", false}, {8265, "", false}, {8384, "", false}, {8443, "", false}, {8581, "", false},
	{8686, "", false}, {8787, "", false}, {8789, "", false}, {8883, "MQTT TLS", true}, {8888, "", false}, {8920, "", false},
	{8989, "", false}, {9000, "", false}, {9001, "", false}, {9090, "", false}, {9091, "", false},
	{9093, "", false}, {9100, "", false}, {9117, "", false}, {9443, "", false}, {9696, "", false},
	{10000, "", false}, {11434, "", false}, {13378, "", false}, {19200, "", false}, {19999, "", false}, {25565, "Minecraft", true},
	{32400, "", false}, {33333, "", false},
	// The default ports of the apps of decision 0165.
	{1221, "", false}, {3010, "", false}, {3080, "", false}, {3443, "", false}, {4096, "", false}, {5080, "", false}, {5232, "", false}, {5797, "", false},
	{6060, "", false}, {6806, "", false}, {6989, "", false}, {8042, "", false}, {8065, "", false}, {8069, "", false}, {8095, "", false}, {8188, "", false},
	{8404, "", false}, {8840, "", false}, {9119, "", false}, {11011, "", false}, {11443, "", false}, {22300, "", false}, {60072, "", false},
}

// Target is one guest to probe: its addresses and its collectors' port hints.
type Target struct {
	DeviceID string
	Name     string
	IPs      []string // IPv4, sorted
	Hints    []Hint
	// HintsOnly: a container without an address of its own, probed on its
	// host's addresses at the ports it publishes only (decision 0026). The
	// host's other ports belong to the host or to other containers.
	HintsOnly bool
	// Parent: for HintsOnly, the host whose addresses it borrows. A service
	// the host already holds at one of these ports moves to the container.
	Parent string
	// Skip: ports its containers publish on its addresses (M14, decision
	// 0029). They're the containers' services, not the host's: not probed here.
	Skip []int
}

// Hint is a port a collector named for a device (a URL in Proxmox notes).
type Hint struct {
	Port   int
	Scheme string // http | https | tcp | ""
	// Addr: the port is asked there and nowhere else (an app of a cluster, on a node: decision 0143). Claim is the device
	// that has the address: a service it held at this port moves to the app.
	Addr  string
	Claim string
}

// Key is what a probe depends on: a target is probed again when it changes.
func (t Target) Key() string {
	var b strings.Builder
	if t.HintsOnly {
		b.WriteString("hints:")
	}
	b.WriteString(strings.Join(t.IPs, ","))
	for _, h := range t.Hints {
		fmt.Fprintf(&b, "|%s:%d", h.Scheme, h.Port)
		if h.Addr != "" {
			b.WriteString("@" + h.Addr)
		}
	}
	for _, p := range t.Skip {
		fmt.Fprintf(&b, "|-%d", p)
	}
	return b.String()
}

// Targets lists the running, present guests with an IPv4 address (plan M5:
// "services from Proxmox guests"). Other devices are probed only at the ports
// a source names for them (HintsOnly: a DNS server's, M15). A container with
// no address of its own but published ports is probed on its host's
// addresses at those ports only (HintsOnly).
func Targets(st *diff.State) []Target {
	byID := map[string]*Target{}
	parentOf := map[string]string{} // containers: device → host
	notGuest := map[string]bool{}   // probed at their hinted ports only
	var order []string
	for i := range st.Devices {
		d := &st.Devices[i]
		if !d.Present {
			continue
		}
		// A device that isn't a guest is probed only at the ports a source
		// names for it (a DNS server's port 53 and web UI: M15, decision
		// 0030), unless a source reports it down.
		if !d.IsGuest() {
			if d.Status == model.StatusDown {
				continue
			}
			notGuest[d.ID] = true
		} else if d.Status != model.StatusUp {
			continue
		}
		name := d.Name
		if name == "" {
			name = d.Hostname
		}
		byID[d.ID] = &Target{DeviceID: d.ID, Name: name}
		order = append(order, d.ID)
		if (d.GuestKind == model.GuestContainer || d.GuestKind == model.GuestApp) && d.ParentID != "" {
			parentOf[d.ID] = d.ParentID
		}
	}
	v4 := map[string][]string{} // device → its usable IPv4 addresses
	inside, vpn := InternalIPs(st), vpnIPs(st)
	for _, a := range st.Addresses {
		ip, err := netip.ParseAddr(a.IP)
		if err != nil || !ip.Is4() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || inside[a.DeviceID][ip.String()] {
			continue
		}
		if !slices.Contains(v4[a.DeviceID], ip.String()) {
			v4[a.DeviceID] = append(v4[a.DeviceID], ip.String())
		}
	}
	for id, ips := range v4 { // home addresses first: the first one that answers is the one checked and opened
		slices.SortFunc(ips, func(a, b string) int {
			if x, y := vpn[id][a], vpn[id][b]; x != y {
				if x {
					return 1
				}
				return -1
			}
			return strings.Compare(a, b)
		})
	}
	for id, t := range byID {
		t.IPs = v4[id]
	}
	for _, v := range st.Services {
		if t := byID[v.DeviceID]; t != nil && v.Port > 0 && v.Port < 65536 {
			h := Hint{Port: v.Port, Scheme: v.Protocol, Addr: v.Addr}
			if !slices.Contains(t.Hints, h) {
				t.Hints = append(t.Hints, h)
			}
		}
	}
	sort.Strings(order)
	owner := diff.Owner(st.Devices, st.Addresses)
	for _, id := range order {
		t := byID[id]
		for i := range t.Hints {
			h := &t.Hints[i]
			if h.Addr == "" {
				continue
			}
			if !slices.Contains(t.IPs, h.Addr) {
				t.HintsOnly = t.HintsOnly || len(t.IPs) == 0
				t.IPs = append(t.IPs, h.Addr)
			}
			// The port is the app's, not the node's (a node that is a VM is probed too).
			if h.Claim = owner(h.Addr); h.Claim == id {
				h.Claim = ""
			} else if n := byID[h.Claim]; n != nil && !slices.Contains(n.Skip, h.Port) {
				n.Skip = append(n.Skip, h.Port)
			}
		}
		if notGuest[id] {
			t.HintsOnly = true
			if len(t.Hints) == 0 {
				t.IPs = nil // nothing named: not probed
			}
			continue
		}
		if len(t.IPs) == 0 && len(t.Hints) > 0 && parentOf[id] != "" {
			t.IPs, t.HintsOnly, t.Parent = slices.Clone(v4[parentOf[id]]), true, parentOf[id]
			// Its ports are its own, not the host's (a Docker host that is a
			// guest is probed too).
			if h := byID[parentOf[id]]; h != nil {
				for _, x := range t.Hints {
					if !slices.Contains(h.Skip, x.Port) {
						h.Skip = append(h.Skip, x.Port)
					}
				}
			}
		}
	}
	var out []Target
	for _, id := range order {
		t := byID[id]
		slices.Sort(t.Skip)
		if len(t.IPs) == 0 {
			continue
		}
		sort.Slice(t.Hints, func(i, j int) bool {
			if t.Hints[i].Port != t.Hints[j].Port {
				return t.Hints[i].Port < t.Hints[j].Port
			}
			return t.Hints[i].Scheme < t.Hints[j].Scheme
		})
		out = append(out, *t)
	}
	return out
}

// sharedRange is the carriers' own range, which Tailscale, Headscale and NetBird hand out addresses from.
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// vpnNames start the names of the interfaces VPNs make: Tailscale, WireGuard, ZeroTier, NetBird, Nebula, OpenVPN.
var vpnNames = []string{"tailscale", "wg", "zt", "wt", "nebula", "tun"}

// vpnIPs are each device's addresses in a VPN. They work only for who is in it, so a service is looked for at the
// device's other addresses first (issue #162). A container's networks are named by its owner: only the range counts.
func vpnIPs(st *diff.State) map[string]map[string]bool {
	container := map[string]bool{}
	for i := range st.Devices {
		container[st.Devices[i].ID] = st.Devices[i].GuestKind == model.GuestContainer
	}
	out := map[string]map[string]bool{}
	for _, a := range st.Addresses {
		ip, err := netip.ParseAddr(a.IP)
		named := !container[a.DeviceID] && slices.ContainsFunc(vpnNames, func(p string) bool { return strings.HasPrefix(strings.ToLower(a.Interface), p) })
		if err != nil || !named && !sharedRange.Contains(ip.Unmap()) {
			continue
		}
		if out[a.DeviceID] == nil {
			out[a.DeviceID] = map[string]bool{}
		}
		out[a.DeviceID][ip.String()] = true
	}
	return out
}

// InternalIPs are each device's IPv4 addresses on its own container and VM
// plumbing (model.InternalInterface). Every Docker host has 172.17.0.1, so from
// Rackward it leads to the machine Rackward runs on, never to that device:
// nothing is looked for there (decision 0135). A container's networks are named
// by its owner ("docker-lan" can be a macvlan on the LAN), so its own addresses
// aren't judged by their name.
func InternalIPs(st *diff.State) map[string]map[string]bool {
	container := map[string]bool{}
	for i := range st.Devices {
		if st.Devices[i].GuestKind == model.GuestContainer {
			container[st.Devices[i].ID] = true
		}
	}
	out := map[string]map[string]bool{}
	for _, a := range st.Addresses {
		ip, err := netip.ParseAddr(a.IP)
		if err != nil || !ip.Is4() || container[a.DeviceID] || !model.InternalInterface(a.Interface) {
			continue
		}
		if out[a.DeviceID] == nil {
			out[a.DeviceID] = map[string]bool{}
		}
		out[a.DeviceID][ip.String()] = true
	}
	return out
}

// Found is a service discovery found listening.
type Found struct {
	DeviceID string
	Name     string // "HTTP :3000", "SSH"
	IP       string
	Port     int
	Protocol string // http | https | tcp: what it speaks (https also when it answered only without, see classify)
	Kind     Kind   // http | tcp
	Target   string // the check target: URL or host:port
	Insecure bool   // https whose certificate doesn't verify
	Hinted   bool   // a collector named this port
	Claim    string // a container's host: its scanned service at this port moves here (Target.Parent)
}

// Discoverer finds services by connecting to ports on each target's IPs.
// It only opens TCP connections and sends one GET / per open port.
type Discoverer struct {
	Ports       []Port        // default DefaultPorts
	DialTimeout time.Duration // per connect; default 1.5s
	HTTPTimeout time.Duration // per HTTP(S) attempt; default 3s
	Parallel    int           // connects in flight; default 64
	// Lookup resolves a name (ProbeName); nil = the system's resolver.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
}

func (d *Discoverer) defaults() (ports []Port, dial, httpT time.Duration, par int) {
	ports, dial, httpT, par = d.Ports, d.DialTimeout, d.HTTPTimeout, d.Parallel
	if ports == nil {
		ports = DefaultPorts
	}
	if dial <= 0 {
		dial = 1500 * time.Millisecond
	}
	if httpT <= 0 {
		httpT = 3 * time.Second
	}
	if par <= 0 {
		par = 64
	}
	return
}

// Probe returns the services listening on t. A port answering on several of
// t's IPs is reported once, on the first of them.
func (d *Discoverer) Probe(ctx context.Context, t Target) []Found {
	ports, dialT, httpT, par := d.defaults()
	ports0 := ports
	known := map[int]Port{}
	var list []int
	if t.HintsOnly {
		ports = nil
	}
	for _, p := range ports {
		if _, dup := known[p.Port]; !dup {
			known[p.Port] = p
			list = append(list, p.Port)
		}
	}
	hint := map[int]string{}
	at := map[int]Hint{} // ports asked at one address only
	for _, h := range t.Hints {
		hint[h.Port] = h.Scheme
		if _, dup := at[h.Port]; h.Addr != "" && !dup {
			at[h.Port] = h
		}
		if _, ok := known[h.Port]; !ok {
			// A well-known port keeps its name ("DNS") even when only hinted.
			p := Port{Port: h.Port}
			for _, d := range ports0 {
				if d.Port == h.Port {
					p = d
				}
			}
			known[h.Port] = p
			list = append(list, h.Port)
		}
	}
	list = slices.DeleteFunc(list, func(p int) bool { return slices.Contains(t.Skip, p) })
	sort.Ints(list)

	// 1. Which (ip, port) accept a connection.
	type hit struct {
		ip   string
		port int
	}
	var mu sync.Mutex
	open := map[int]string{} // port → first IP
	sem := make(chan struct{}, par)
	var wg safe.Group
	for _, ip := range t.IPs {
		for _, port := range list {
			h := hit{ip, port}
			if x := at[port].Addr; x != "" && x != ip {
				continue
			}
			wg.Go(func() {
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()
				addr := net.JoinHostPort(h.ip, strconv.Itoa(h.port))
				cctx, cancel := context.WithTimeout(ctx, dialT)
				defer cancel()
				var dl net.Dialer
				conn, err := dl.DialContext(cctx, "tcp", addr)
				if err != nil {
					return
				}
				_ = conn.Close()
				mu.Lock()
				defer mu.Unlock()
				if cur, ok := open[h.port]; !ok || slices.Index(t.IPs, h.ip) < slices.Index(t.IPs, cur) {
					open[h.port] = h.ip
				}
			})
		}
	}
	wg.Wait()

	// 2. What each open port speaks.
	var out []Found
	for _, port := range list {
		ip, ok := open[port]
		if !ok || ctx.Err() != nil {
			continue
		}
		p := known[port]
		_, hinted := hint[port]
		f := Found{DeviceID: t.DeviceID, IP: ip, Port: port, Hinted: hinted, Claim: cmp.Or(at[port].Claim, t.Parent)}
		hostPort := net.JoinHostPort(ip, strconv.Itoa(port))
		scheme, insecure, tlsPort := "", false, false
		if !p.TCP && hint[port] != "tcp" {
			scheme, insecure, tlsPort = classify(ctx, hostPort, hint[port], httpT)
		}
		switch scheme {
		case "http", "https":
			f.Protocol, f.Kind, f.Insecure = scheme, KindHTTP, insecure
			f.Target = scheme + "://" + hostPort + "/"
			if tlsPort {
				f.Protocol = "https"
			}
			f.Name = strings.ToUpper(f.Protocol) + " :" + strconv.Itoa(port)
		default:
			f.Protocol, f.Kind, f.Target = "tcp", KindTCP, hostPort
			f.Name = p.Name
			if f.Name == "" {
				f.Name = "TCP :" + strconv.Itoa(port)
			}
		}
		out = append(out, f)
	}
	return out
}

// classify finds out whether hostPort speaks HTTPS or HTTP: HTTPS first (a
// TLS port answers a plain request with an HTTP 400, which would look like
// HTTP), then HTTP. A hint for http tries HTTP first. insecure = HTTPS whose
// certificate doesn't verify (a self-signed lab cert, or a cert for a name
// rather than the IP).
//
// tlsPort: it speaks TLS but refuses a caller without a site name or a client
// certificate, as Nginx Proxy Manager does on 443. Then scheme is how it can
// still be checked: the "400: this is an HTTPS port" a plain request gets.
func classify(ctx context.Context, hostPort, hint string, timeout time.Duration) (scheme string, insecure, tlsPort bool) {
	order := []string{"https", "http"}
	if hint == "http" {
		order = []string{"http", "https"}
	}
	for _, s := range order {
		status, err := getStatus(ctx, s+"://"+hostPort+"/", false, timeout)
		if s == "http" && status == http.StatusBadRequest && hint == "http" {
			// Maybe a TLS port all the same: ask it before believing the hint.
			if s, insecure, tlsPort := classify(ctx, hostPort, "", timeout); s != "" {
				return s, insecure, tlsPort
			}
		}
		if err == nil {
			return s, false, tlsPort
		}
		if s != "https" {
			continue
		}
		var cve *tls.CertificateVerificationError
		if errors.As(err, &cve) {
			if _, err = getStatus(ctx, s+"://"+hostPort+"/", true, timeout); err == nil {
				return s, true, false
			}
		}
		tlsPort = tlsPort || refusedTLS(err)
	}
	return "", false, false
}

// refusedTLS: the other side answered in TLS, with an alert that ends the
// connection. What doesn't speak TLS can't send one.
func refusedTLS(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "remote error"
}

// getStatus asks u once and returns the HTTP status it answered with.
func getStatus(ctx context.Context, u string, insecure bool, timeout time.Duration) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "rackward-discovery")
	resp, err := httpClient(insecure).Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}
