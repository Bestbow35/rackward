// Package proxy reads reverse proxies and tunnels (M11, decision 0025):
// Caddy, Nginx Proxy Manager, Traefik and Cloudflare Tunnel. Each reports the
// names it answers for and where it sends them (model.Route), and, for the
// proxies on the network, the certificate it serves for each name, read with
// a TLS handshake (a model.Health item of kind cert). Read-only: GETs, plus
// NPM's login POST.
package proxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Kinds.
const (
	KindCaddy      = "caddy"
	KindNPM        = "npm"
	KindTraefik    = "traefik"
	KindCloudflare = "cloudflare"
	KindPangolin   = "pangolin"
)

// deviceKey is the proxy's own device in a snapshot.
const deviceKey = "proxy"

func init() {
	reg := func(kind string, build func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error),
		parse func(name string, raw collector.Raw) (*collector.Snapshot, error)) {
		collector.RegisterParser(kind, parse)
		collector.Register(kind, build)
	}
	reg(KindCaddy, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Caddy {
			if c.Enabled {
				x, err := NewCaddy(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseCaddy)
	reg(KindNPM, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.NPM {
			if c.Enabled {
				x, err := NewNPM(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseNPM)
	reg(KindTraefik, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Traefik {
			if c.Enabled {
				x, err := NewTraefik(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseTraefik)
	reg(KindCloudflare, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Cloudflare {
			if c.Enabled {
				x, err := NewCloudflare(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParseCloudflare)
	reg(KindPangolin, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Pangolin {
			if c.Enabled {
				x, err := NewPangolin(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	}, ParsePangolin)
}

// fetcher is what each proxy kind does on the network.
type fetcher interface {
	fetch(ctx context.Context, raw collector.Raw) error
}

// base is shared by the proxies on the network (not the tunnels).
type base struct {
	name, kind string
	host       string // the proxy's address (from its URL): certificates are read there
	tlsPort    int
	f          fetcher
	parse      func(name string, raw collector.Raw) (*collector.Snapshot, error)
}

// Name implements collector.Collector.
func (b *base) Name() string { return b.name }

// Kind implements collector.Collector.
func (b *base) Kind() string { return b.kind }

// Collect implements collector.Collector.
func (b *base) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := b.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return b.Parse(raw)
}

// Parse implements collector.Fetcher.
func (b *base) Parse(raw collector.Raw) (*collector.Snapshot, error) { return b.parse(b.name, raw) }

// Fetch reads the proxy's configuration and, when health is due, the
// certificate it serves for each TLS name.
func (b *base) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	if err := b.f.fetch(ctx, raw); err != nil {
		return nil, err
	}
	if b.host == "" {
		return raw, nil
	}
	info, _ := json.Marshal(proxyInfo{Host: b.host, TLSPort: b.tlsPort})
	raw["_proxy.json"] = info
	if !collector.HealthDue(ctx, b.name) {
		return raw, nil
	}
	snap, err := b.parse(b.name, raw)
	if err != nil {
		return nil, err
	}
	var hosts []string
	seen := map[string]bool{}
	for _, r := range snap.Routes {
		h := CertHost(r.Host)
		if r.TLS && r.Enabled && h != "" && !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	sort.Strings(hosts)
	certs := ReadCerts(ctx, b.host, b.tlsPort, hosts)
	body, _ := json.Marshal(certs)
	raw["certs.json"] = body
	return raw, nil
}

// proxyInfo is where the proxy is (raw "_proxy.json").
type proxyInfo struct {
	Host    string `json:"host"`
	TLSPort int    `json:"tls_port"`
}

// hostOf returns the host part of a proxy's URL.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// CertHost is the name to ask for in the handshake: a wildcard route is
// asked for by a name it covers.
func CertHost(h string) string {
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	if strings.HasPrefix(h, "*.") {
		h = "rackward-check" + h[1:]
	}
	if h == "" || strings.ContainsAny(h, "*{}/ ") {
		return ""
	}
	return h
}

// Cert is what a TLS handshake for one name showed (raw "certs.json").
type Cert struct {
	Host      string    `json:"host"`
	Subject   string    `json:"subject,omitempty"`
	Issuer    string    `json:"issuer,omitempty"`
	SANs      []string  `json:"sans,omitempty"`
	NotBefore time.Time `json:"not_before,omitzero"`
	NotAfter  time.Time `json:"not_after,omitzero"`
	Trusted   bool      `json:"trusted"` // verifies against the system roots for this name
	Error     string    `json:"error,omitempty"`
}

// ReadCerts connects to host:port once per name (SNI = the name, 5 s each,
// 4 at a time) and records the certificate the server sends. Nothing is sent
// after the handshake.
func ReadCerts(ctx context.Context, host string, port int, names []string) []Cert {
	out := make([]Cert, len(names))
	sem := make(chan struct{}, 4)
	var wg safe.Group
	for i, n := range names {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				out[i] = Cert{Host: n, Error: ctx.Err().Error()}
				return
			}
			defer func() { <-sem }()
			out[i] = readCert(ctx, net.JoinHostPort(host, strconv.Itoa(port)), n)
		})
	}
	wg.Wait()
	return out
}

func readCert(ctx context.Context, addr, name string) Cert {
	c := Cert{Host: name}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	d := tls.Dialer{Config: &tls.Config{
		ServerName: name,
		// The certificate is inspected, not trusted: nothing is read or sent
		// over this connection. Whether it verifies is recorded below.
		InsecureSkipVerify: true, //nolint:gosec // reading the certificate is the point
		MinVersion:         tls.VersionTLS12,
	}}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		c.Error = err.Error()
		return c
	}
	defer func() { _ = conn.Close() }()
	tc, ok := conn.(*tls.Conn)
	if !ok {
		c.Error = "not a TLS connection"
		return c
	}
	chain := tc.ConnectionState().PeerCertificates
	if len(chain) == 0 {
		c.Error = "no certificate"
		return c
	}
	leaf := chain[0]
	c.Subject, c.Issuer = leaf.Subject.CommonName, issuerName(leaf)
	c.SANs, c.NotBefore, c.NotAfter = leaf.DNSNames, leaf.NotBefore.UTC(), leaf.NotAfter.UTC()
	inter := x509.NewCertPool()
	for _, x := range chain[1:] {
		inter.AddCert(x)
	}
	_, verr := leaf.Verify(x509.VerifyOptions{DNSName: name, Intermediates: inter})
	c.Trusted = verr == nil
	return c
}

func issuerName(c *x509.Certificate) string {
	if c.Issuer.CommonName != "" {
		if len(c.Issuer.Organization) > 0 && !strings.Contains(c.Issuer.CommonName, c.Issuer.Organization[0]) {
			return c.Issuer.Organization[0] + " " + c.Issuer.CommonName
		}
		return c.Issuer.CommonName
	}
	if len(c.Issuer.Organization) > 0 {
		return c.Issuer.Organization[0]
	}
	return ""
}

// finish adds what every proxy snapshot has: the proxy's own device (an
// observed record that merges with the machine it runs on by its address)
// and a certificate health item per TLS name when certs.json was read.
func finish(snap *collector.Snapshot, raw collector.Raw, kindLabel string) error {
	var pi proxyInfo
	if b, ok := raw["_proxy.json"]; ok {
		if err := json.Unmarshal(b, &pi); err != nil {
			return fmt.Errorf("_proxy.json: %w", err)
		}
	}
	if pi.Host != "" {
		d := model.Device{Key: deviceKey, Kind: model.KindOther, Name: snap.Collector, Observed: true,
			Status: model.StatusUp, OS: kindLabel}
		if ip := net.ParseIP(pi.Host); ip != nil {
			d.MgmtIP = ip.String()
		} else {
			d.Hostname = pi.Host
		}
		snap.Devices = append(snap.Devices, d)
		for i := range snap.Routes {
			snap.Routes[i].DeviceKey = deviceKey
		}
	}
	b, ok := raw["certs.json"]
	if !ok || pi.Host == "" {
		return nil
	}
	var certs []Cert
	if err := json.Unmarshal(b, &certs); err != nil {
		return fmt.Errorf("certs.json: %w", err)
	}
	snap.HealthRead = append(snap.HealthRead, deviceKey)
	snap.Health = append(snap.Health, CertHealth(deviceKey, snap.Kind, certs)...)
	return nil
}

// CertHealth is one health item per certificate read, kept with the device deviceKey.
func CertHealth(deviceKey, source string, certs []Cert) []model.Health {
	var out []model.Health
	for _, c := range certs {
		h := model.Health{DeviceKey: deviceKey, Kind: model.HealthCert, Name: c.Host, Status: model.HealthOK,
			Source: source, Detail: map[string]any{}}
		if c.Error != "" {
			h.Status, h.Reasons = model.HealthUnknown, []string{"no certificate read: " + c.Error}
		} else {
			nb, na := c.NotBefore, c.NotAfter
			h.NotBefore, h.NotAfter = &nb, &na
			h.Detail["issuer"], h.Detail["subject"], h.Detail["trusted"] = c.Issuer, c.Subject, c.Trusted
			if len(c.SANs) > 0 {
				h.Detail["sans"] = c.SANs
			}
			if !coversName(c.SANs, c.Subject, c.Host) {
				h.Status, h.Reasons = model.HealthWarning, []string{"the certificate doesn't name " + c.Host}
			}
		}
		out = append(out, h)
	}
	return out
}

// coversName reports whether a certificate's names include host.
func coversName(sans []string, cn, host string) bool {
	names := sans
	if len(names) == 0 && cn != "" {
		names = []string{cn}
	}
	for _, n := range names {
		n = strings.ToLower(n)
		if n == host {
			return true
		}
		if strings.HasPrefix(n, "*.") {
			if _, rest, ok := strings.Cut(host, "."); ok && rest == n[2:] {
				return true
			}
		}
	}
	return false
}

// backendURL builds "scheme://host:port" from parts.
func backendURL(scheme, host string, port int) string {
	if scheme == "" {
		scheme = "http"
	}
	if port > 0 {
		host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
	}
	return scheme + "://" + host
}
