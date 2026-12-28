package checks

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Name is a domain name that leads to an app of a cluster (decision 0143), or through a proxy to something without a check
// of its own (0169). Such an app usually has no port that Rackward can reach: its name is the only way to ask it anything.
type Name struct {
	DeviceID string // the app; the proxy when what it leads to isn't known
	Host     string
	Path     string // "" = the whole name
	TLS      bool
}

// Label names its service: "cloud.example.com", "example.com/shop".
func (n Name) Label() string { return n.Host + n.Path }

// Key is what a probe depends on.
func (n Name) Key() string {
	if n.TLS {
		return "https://" + n.Label()
	}
	return "http://" + n.Label()
}

// Lead says where a proxy's route goes: the device ("" = not known), and whether a service there is checked already.
type Lead func(model.Route) (device string, checked bool)

// askable: wildcards and paths that are patterns can't be asked for.
func askable(r *model.Route) bool {
	return r.Enabled && r.Host != "" && !strings.ContainsAny(r.Host, "*/ ") && !strings.ContainsAny(r.Path, "*()[]|^$\\ ")
}

// Names are the names of the clusters' apps, one per app and host (the shortest path of a host that leads to several), and
// those of the proxies that lead to something nobody checks.
func Names(st *diff.State, lead Lead) []Name {
	type key struct{ device, host string }
	best := map[key]Name{}
	taken := map[string]bool{} // hosts a cluster has
	for _, r := range st.Routes {
		if !askable(&r) {
			continue
		}
		id := st.ClusterApp(r)
		if id == "" {
			continue
		}
		n := Name{DeviceID: id, Host: strings.ToLower(r.Host), Path: strings.TrimSuffix(r.Path, "/"), TLS: r.TLS}
		k := key{id, n.Host}
		taken[n.Host] = true
		if cur, ok := best[k]; !ok || len(n.Path) < len(cur.Path) || n.Path == cur.Path && n.TLS {
			best[k] = n
		}
	}
	out := make([]Name, 0, len(best))
	for _, n := range best {
		out = append(out, n)
	}
	out = append(out, proxied(st, lead, taken)...)
	slices.SortFunc(out, func(a, b Name) int {
		if c := strings.Compare(a.Label(), b.Label()); c != 0 {
			return c
		}
		return strings.Compare(a.DeviceID, b.DeviceID)
	})
	return out
}

// proxied are the names of the reverse proxies that lead to something without a check of its own (decision 0169). A tunnel's
// names are answered on the internet, never here. A site is one name: paths beside the whole host (a login's, an API's) are
// part of it. Without a whole host, it is the shortest path per device.
func proxied(st *diff.State, lead Lead, taken map[string]bool) []Name {
	type site struct {
		name           Name
		known, checked bool
	}
	sites := map[string]map[string]*site{} // host → path
	for _, r := range st.Routes {
		host := strings.ToLower(r.Host)
		if !askable(&r) || r.Tunnel() || r.Proxy == model.ProxyKubernetes || taken[host] {
			continue
		}
		dev, checked := lead(r)
		known := dev != ""
		if dev = cmp.Or(dev, r.DeviceID); dev == "" {
			continue
		}
		if sites[host] == nil {
			sites[host] = map[string]*site{}
		}
		path := strings.TrimSuffix(r.Path, "/")
		s := sites[host][path]
		if s == nil {
			s = &site{name: Name{DeviceID: dev, Host: host, Path: path}, known: known}
			sites[host][path] = s
		}
		// Several targets for one name: a check of any of them will do, and else always the same one stands for it.
		if known && !s.known || known == s.known && dev < s.name.DeviceID {
			s.name.DeviceID, s.known = dev, known
		}
		s.name.TLS = s.name.TLS || r.TLS
		s.checked = s.checked || checked
	}
	var out []Name
	for _, paths := range sites {
		if whole := paths[""]; whole != nil {
			paths = map[string]*site{"": whole}
		}
		checked := map[string]bool{} // devices this host leads to at a port that is checked
		best := map[string]Name{}
		for _, s := range paths {
			id := s.name.DeviceID
			checked[id] = checked[id] || s.checked
			if cur, ok := best[id]; !ok || len(s.name.Path) < len(cur.Path) || len(s.name.Path) == len(cur.Path) && s.name.Path < cur.Path {
				best[id] = s.name
			}
		}
		for id, n := range best {
			if !checked[id] {
				out = append(out, n)
			}
		}
	}
	return out
}

// OwnAddresses says whether an address belongs to the network Rackward watches: a private one, or one a source reported
// (a router's public address, a cluster's nodes).
func OwnAddresses(st *diff.State) func(netip.Addr) bool {
	known := map[netip.Addr]bool{}
	add := func(s string) {
		if a, err := netip.ParseAddr(s); err == nil {
			known[a.Unmap()] = true
		}
	}
	for _, a := range st.Addresses {
		add(a.IP)
	}
	for i := range st.Devices {
		add(st.Devices[i].MgmtIP)
	}
	for i := range st.Clusters {
		for _, ip := range st.Clusters[i].Entrances {
			add(ip)
		}
	}
	shared := netip.MustParsePrefix("100.64.0.0/10") // carriers' and overlay networks' own range
	return func(a netip.Addr) bool {
		a = a.Unmap()
		return a.IsPrivate() || a.IsLoopback() || shared.Contains(a) || known[a]
	}
}

// ProbeName asks a name once. ok = false: it doesn't resolve, leads somewhere that isn't own (a chart's example name must
// never make Rackward ask a stranger's server), or nothing useful answers yet. Then it gets no check: one that never
// worked would only be a false alarm.
func (d *Discoverer) ProbeName(ctx context.Context, n Name, own func(netip.Addr) bool) (f Found, ok bool) {
	_, _, timeout, _ := d.defaults()
	lookup := d.Lookup
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	lctx, cancel := context.WithTimeout(ctx, timeout)
	ips, err := lookup(lctx, n.Host)
	cancel()
	if err != nil || len(ips) == 0 || slices.ContainsFunc(ips, func(a netip.Addr) bool { return !own(a) }) {
		return f, false
	}
	schemes := []string{"http", "https"}
	if n.TLS {
		schemes = schemes[1:]
	}
	for _, s := range schemes {
		u := s + "://" + n.Label()
		if n.Path == "" {
			u += "/"
		}
		status, insecure, err := askName(ctx, u, timeout)
		if err != nil || status >= http.StatusInternalServerError {
			continue
		}
		port := 80
		if s == "https" {
			port = 443
		}
		return Found{DeviceID: n.DeviceID, Name: n.Label(), IP: ips[0].Unmap().String(), Port: port, Protocol: s, Kind: KindHTTP,
			Target: u, Insecure: insecure, Hinted: true}, true
	}
	return f, false
}

// askName asks u, a second time without judging its certificate when that is what stood in the way.
func askName(ctx context.Context, u string, timeout time.Duration) (status int, insecure bool, err error) {
	status, err = getStatus(ctx, u, false, timeout)
	var bad *tls.CertificateVerificationError
	if errors.As(err, &bad) {
		status, err = getStatus(ctx, u, true, timeout)
		return status, true, err
	}
	return status, false, err
}

// TargetHost is the host of a check's target: a URL, or host:port.
func TargetHost(target string) string {
	if u, err := url.Parse(target); err == nil && u.Host != "" {
		return u.Hostname()
	}
	if h, _, err := net.SplitHostPort(target); err == nil {
		return h
	}
	return target
}
