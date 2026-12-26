// Where a request comes from and which name it was sent to (decision 0131).
package api

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// localNames are the ends of names that no website can point somewhere: they
// aren't handed out on the internet, or only by the maker of the router or
// VPN that answers for them.
var localNames = []string{".localhost", ".local", ".lan", ".home", ".home.arpa", ".internal", ".intranet", ".private", ".corp",
	".localdomain", ".test", ".example", ".fritz.box", ".ts.net"}

// knownHost reports whether a request was sent to a name of Rackward's own. A
// website can point its own name at a private address (DNS rebinding) and
// would then count as the same origin; it can't do that with an IP address, a
// name without a dot, a local name, or one from the config.
func (a *auth) knownHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		return true
	}
	return slices.ContainsFunc(localNames, func(end string) bool { return strings.HasSuffix(host, end) }) ||
		slices.ContainsFunc(a.cfg.Hosts, func(h string) bool { return strings.EqualFold(strings.TrimSuffix(h, "."), host) })
}

// hostGuard refuses names Rackward doesn't know where no login stands between
// a website and Rackward: with server.auth none, and for creating the admin
// account. With a login the browser holds no session for the website's name.
func (a *auth) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		open := a.cfg.Mode == AuthNone && r.URL.Path != "/healthz" && !a.cfg.Demo // the demo has nothing to protect
		if (!open && r.URL.Path != "/api/setup") || a.knownHost(r.Host) {
			next.ServeHTTP(w, r)
			return
		}
		why := "Rackward has no login (server.auth: none), so it answers only to names a website can't misuse."
		if !open {
			why = "Until there is an account, Rackward answers only to names a website can't misuse."
		}
		host := r.Host[:min(len(r.Host), 200)]
		msg := why + " It doesn't know \"" + host + "\": open it by its IP address, or add the name to server.allowed_hosts in config.yaml and restart Rackward."
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
			writeError(w, http.StatusForbidden, msg)
			return
		}
		http.Error(w, msg, http.StatusForbidden) // as plain text
	})
}

// forwarded lists the addresses X-Forwarded-For names, nearest first.
func forwarded(r *http.Request) []netip.Addr {
	var out []netip.Addr
	parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, p := range slices.Backward(parts) {
		ip, err := netip.ParseAddr(strings.TrimSpace(p))
		if err != nil {
			break // what stands further left isn't worth more
		}
		out = append(out, ip.Unmap().WithZone(""))
	}
	return out
}

// clientAddr is where a request came from: the peer, or, when that is a
// trusted proxy, the last address in X-Forwarded-For that isn't one. What
// stands before it was written by the client itself and proves nothing.
func (a *auth) clientAddr(r *http.Request) string {
	ip, ok := remoteIP(r)
	if !ok {
		return ""
	}
	if a.trusted(ip) {
		for _, f := range forwarded(r) {
			ip = f
			if !a.trusted(f) {
				break
			}
		}
	}
	return ip.String()
}

func (a *auth) trusted(ip netip.Addr) bool {
	return slices.ContainsFunc(a.cfg.TrustedProxies, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// fromNearby reports whether a request comes from this network: its peer and
// every address it was forwarded for are private, or on one of this host's own
// networks (IPv6 has public addresses at home too).
func fromNearby(r *http.Request) bool {
	ip, ok := remoteIP(r)
	if !ok {
		return false
	}
	var own []netip.Prefix
	addrs, _ := net.InterfaceAddrs()
	for _, x := range addrs {
		if p, err := netip.ParsePrefix(x.String()); err == nil {
			own = append(own, p.Masked())
		}
	}
	for _, x := range append(forwarded(r), ip) {
		near := x.IsLoopback() || x.IsPrivate() || x.IsLinkLocalUnicast() || sharedRange.Contains(x) ||
			slices.ContainsFunc(own, func(p netip.Prefix) bool { return p.Contains(x) })
		if !near {
			return false
		}
	}
	return true
}

// sharedRange is the carrier-grade NAT range, which VPNs like Tailscale use.
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")
