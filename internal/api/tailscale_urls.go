package api

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

type tailscaleResolver struct {
	byIP             map[string]string
	defaultClusterTS string
}

func (s *server) loadTailscaleResolver(ctx context.Context) *tailscaleResolver {
	r := &tailscaleResolver{byIP: map[string]string{}}
	if s.data == nil {
		return r
	}
	st, err := s.data.LoadState(ctx)
	if err != nil || st == nil {
		return r
	}

	tsDNSByDev := map[string]string{}
	for _, ifc := range st.Interfaces {
		if ifc.Name == "tailscale0" && strings.HasSuffix(strings.ToLower(ifc.Label), ".ts.net") {
			tsDNSByDev[ifc.DeviceID] = strings.TrimSuffix(ifc.Label, ".")
		}
	}
	if len(tsDNSByDev) == 0 {
		return r
	}

	for _, d := range st.Devices {
		dns := tsDNSByDev[d.ID]
		if dns == "" {
			continue
		}
		if d.Kind == model.KindServer && d.Status == model.StatusUp {
			if r.defaultClusterTS == "" || dns < r.defaultClusterTS {
				r.defaultClusterTS = dns
			}
		}
		if d.MgmtIP != "" {
			r.byIP[d.MgmtIP] = dns
		}
	}
	for _, a := range st.Addresses {
		if dns := tsDNSByDev[a.DeviceID]; dns != "" && a.IP != "" {
			r.byIP[a.IP] = dns
		}
	}
	return r
}

func (r *tailscaleResolver) rewriteURL(raw string) string {
	if r == nil || (len(r.byIP) == 0 && r.defaultClusterTS == "") || raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return raw
	}
	host := u.Hostname()
	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.Is4() || !addr.IsPrivate() {
		return raw
	}
	tsHost := r.byIP[host]
	if tsHost == "" && r.defaultClusterTS != "" {
		if p, err := strconv.Atoi(u.Port()); err == nil && p >= 30000 && p <= 32767 {
			tsHost = r.defaultClusterTS
		}
	}
	if tsHost == "" {
		return raw
	}
	if port := u.Port(); port != "" {
		u.Host = net.JoinHostPort(tsHost, port)
	} else {
		u.Host = tsHost
	}
	return u.String()
}
