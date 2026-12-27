package checks

import (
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
)

// Name is a domain name that leads to an app of a cluster (decision 0143). Such an app usually has no port of its own
// outside the cluster: its name is the only way to ask it anything.
type Name struct {
	DeviceID string // the app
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

// Names are the names of the clusters' apps, one per app and host: the shortest path of a host that leads to several.
// Wildcards and paths that are patterns can't be asked for.
func Names(st *diff.State) []Name {
	type key struct{ device, host string }
	best := map[key]Name{}
	for _, r := range st.Routes {
		if !r.Enabled || r.Host == "" || strings.ContainsAny(r.Host, "*/ ") || strings.ContainsAny(r.Path, "*()[]|^$\\ ") {
			continue
		}
		id := st.ClusterApp(r)
		if id == "" {
			continue
		}
		n := Name{DeviceID: id, Host: strings.ToLower(r.Host), Path: strings.TrimSuffix(r.Path, "/"), TLS: r.TLS}
		k := key{id, n.Host}
		if cur, ok := best[k]; !ok || len(n.Path) < len(cur.Path) || n.Path == cur.Path && n.TLS {
			best[k] = n
		}
	}
	out := make([]Name, 0, len(best))
	for _, n := range best {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b Name) int {
		if c := strings.Compare(a.Label(), b.Label()); c != 0 {
			return c
		}
		return strings.Compare(a.DeviceID, b.DeviceID)
	})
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
