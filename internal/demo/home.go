package demo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/model"
)

// demoPage is what a demo app's web page answers (M10, decision 0024).
type demoPage struct {
	title  string
	status int
	header map[string]string
	color  string // the generated icon's color; "" = no icon
}

// pages by guest name and port. Icons are plain generated tiles, not logos.
var pages = map[string]demoPage{
	"dns-01:80":         {title: "Pi-hole - dns-01", color: "#96060c"},
	"proxy-01:80":       {title: "Nginx Proxy Manager", color: "#f15833"},
	"proxy-01:443":      {title: "Nginx Proxy Manager", color: "#f15833"},
	"media-01:32400":    {title: "Unauthorized", status: http.StatusUnauthorized, header: map[string]string{"X-Plex-Protocol": "1.0"}},
	"media-01:8181":     {title: "Tautulli - Home", color: "#e5a00d"},
	"wiki-01:8000":      {title: "BookStack", color: "#206ea7"},
	"monitor-01:3000":   {title: "Grafana", color: "#f05a28"},
	"monitor-01:9090":   {title: "Prometheus Time Series Collection and Processing Server", color: "#e6522c"},
	"homeauto-01:8123":  {title: "Home Assistant", color: "#18bcf2"},
	"homepage:3000":     {title: "Homepage", color: "#334155"},
	"seerr:5055":        {title: "Seerr", color: "#6366f1"},
	"prowlarr:9696":     {title: "Prowlarr", color: "#e66000"},
	"qbittorrent:8080":  {title: "qBittorrent WebUI", color: "#2f67ba"},
	"radarr:7878":       {title: "Radarr", color: "#ffc230"},
	"sonarr:8989":       {title: "Sonarr", color: "#35c5f4"},
	"immich:2283":       {title: "Immich", color: "#4250af"},
	"actualbudget:5006": {title: "Actual", color: "#8719e0"},
	"openwrt-01:80":     {title: "OpenWrt - LuCI", color: "#00a3e0"},
	"fileflows:19200":   {title: "FileFlows", color: "#ff4500"},
	"web-01:80":         {title: "Welcome to nginx!"},
}

// appAnswers are what the demo's apps say about their version, by guest, port
// and path (decision 0147). Home Assistant says it only after a login.
var appAnswers = map[string]string{
	"immich:2283/api/server/version": `{"major":3,"minor":2,"patch":0,"prerelease":null}`,
	"actualbudget:5006/info":         `{"build":{"name":"@actual-app/sync-server","version":"26.10.0"}}`,
}

// Fetch answers the app version loop.
func (l *Lab) Fetch(ctx context.Context, target string, _ bool) (int, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	u, err := url.Parse(target)
	if err != nil {
		return 0, nil, err
	}
	n, _ := strconv.Atoi(cmp.Or(u.Port(), map[string]string{"https": "443"}[u.Scheme], "80"))
	g, _, found := findPort(u.Hostname(), n)
	if !found || !g.running(l.state()) {
		return 0, nil, errors.New("connection refused")
	}
	if a, ok := appAnswers[fmt.Sprintf("%s:%d%s", g.name, n, u.Path)]; ok {
		return http.StatusOK, []byte(a), nil
	}
	return http.StatusNotFound, nil, nil
}

// gatewayIP is the lab's UniFi gateway (lab.go), its default gateway.
const gatewayIP = "10.10.0.1"

// Gateway is the lab's default gateway, for "Find my router" (decision 0107).
func (l *Lab) Gateway() (string, error) { return gatewayIP, nil }

// Read is the start page's page reader against the lab.
func (l *Lab) Read(ctx context.Context, target string, _ bool) (home.Page, *home.Icon, error) {
	if err := ctx.Err(); err != nil {
		return home.Page{}, nil, err
	}
	u, err := url.Parse(target)
	if err != nil {
		return home.Page{}, nil, err
	}
	if u.Hostname() == gatewayIP { // UniFi OS sends http to https
		return home.Page{Status: http.StatusOK, Header: http.Header{}, Title: "UniFi OS", URL: "https://" + gatewayIP + "/"}, nil, nil
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443"}[u.Scheme]
		if port == "" {
			port = "80"
		}
	}
	n, _ := strconv.Atoi(port)
	g, _, found := findPort(u.Hostname(), n)
	if !found {
		return home.Page{}, nil, errors.New("connection refused")
	}
	if !g.running(l.state()) {
		return home.Page{}, nil, fmt.Errorf("dial tcp %s: i/o timeout", net.JoinHostPort(u.Hostname(), port))
	}
	p, ok := pages[g.name+":"+port]
	if !ok {
		return home.Page{Status: http.StatusOK, Header: http.Header{}, URL: target}, nil, nil
	}
	h := http.Header{}
	for k, v := range p.header {
		h.Set(k, v)
	}
	status := p.status
	if status == 0 {
		status = http.StatusOK
	}
	page := home.Page{Status: status, Header: h, Title: p.title, URL: target}
	if p.color == "" {
		return page, nil, nil
	}
	letter := string([]rune(p.title)[0])
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="` +
		p.color + `"/><text x="32" y="43" font-family="sans-serif" font-size="32" font-weight="700" fill="#fff" ` +
		`text-anchor="middle">` + letter + `</text></svg>`
	return page, &home.Icon{Type: "image/svg+xml", Data: []byte(svg)}, nil
}

// buildProxy is the demo's reverse proxy (M11): Nginx Proxy Manager on
// proxy-01, four names, one certificate close to expiring.
func buildProxy(s *collector.Snapshot, st state, health bool) {
	s.Devices = append(s.Devices, model.Device{Key: "proxy", Kind: model.KindOther, Name: "demo-proxy", Observed: true,
		MgmtIP: "10.10.1.12", OS: "Nginx Proxy Manager", Status: model.StatusUp})
	type site struct {
		host, backend string
		left          time.Duration
	}
	sites := []site{
		{"grafana.lab.example.com", "http://10.10.1.15:3000", 61 * 24 * time.Hour},
		{"wiki.lab.example.com", "http://10.10.1.14:8000", 9 * 24 * time.Hour},
		{"ha.lab.example.com", "http://10.10.1.21:8123", 47 * 24 * time.Hour},
		{"plex.lab.example.com", "http://10.10.1.13:32400", 61 * 24 * time.Hour},
	}
	for _, x := range sites {
		s.Routes = append(s.Routes, model.Route{DeviceKey: "proxy", Proxy: "npm", Name: "proxy host", Host: x.host,
			Backend: x.backend, TLS: true, Enabled: true, Source: s.Collector})
		if !health {
			continue
		}
		na := st.at.UTC().Add(x.left).Truncate(time.Hour)
		nb := na.Add(-90 * 24 * time.Hour)
		s.Health = append(s.Health, model.Health{DeviceKey: "proxy", Kind: model.HealthCert, Name: x.host,
			Status: model.HealthOK, NotBefore: &nb, NotAfter: &na, Source: "npm",
			Detail: map[string]any{"issuer": "Let's Encrypt E6", "trusted": true}})
	}
	if health {
		s.HealthRead = append(s.HealthRead, "proxy")
	}
}
