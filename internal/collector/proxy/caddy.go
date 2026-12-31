package proxy

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// caddy reads GET /config/apps/http through the read-only window (setup guide §11b), never the whole config: apps.tls holds
// the DNS provider's API key in plain text when a DNS challenge is used.
type caddy struct {
	base string
	hc   *http.Client
}

// NewCaddy builds a Caddy collector.
func NewCaddy(c config.Caddy, log *slog.Logger) (collector.Collector, error) {
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 10 * time.Second}
	if c.Username != "" || c.Password != "" {
		u, p := c.Username, c.Password
		o.Auth = func(r *http.Request) { r.SetBasicAuth(u, p) }
	}
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	f := &caddy{base: strings.TrimRight(c.URL, "/"), hc: hc}
	return &base{name: c.Name, kind: KindCaddy, host: hostOf(c.URL), tlsPort: c.TLSPort, f: f, parse: ParseCaddy}, nil
}

func (c *caddy) fetch(ctx context.Context, raw collector.Raw) error {
	body, err := httpx.Get(ctx, c.hc, c.base+"/config/apps/http")
	if err != nil {
		return err
	}
	raw["http.json"] = body
	return nil
}

// Caddy's HTTP app (apps.http of its config), the parts that say where names go.
type caddyHTTP struct {
	HTTPPort int                    `json:"http_port"` // 0 = 80
	Servers  map[string]caddyServer `json:"servers"`
}

type caddyServer struct {
	Listen         []string        `json:"listen"`
	Routes         []caddyRoute    `json:"routes"`
	TLSPolicies    json.RawMessage `json:"tls_connection_policies"`
	AutomaticHTTPS *struct {
		Disable bool     `json:"disable"`
		Skip    []string `json:"skip"` // names served without HTTPS
	} `json:"automatic_https"`
}

type caddyRoute struct {
	Match  []map[string]json.RawMessage `json:"match"`
	Handle []caddyHandler               `json:"handle"`
}

type caddyHandler struct {
	Handler   string       `json:"handler"`
	Routes    []caddyRoute `json:"routes"` // subroute
	Upstreams []struct {
		Dial string `json:"dial"`
	} `json:"upstreams"`
	// A login in front (forward_auth) is a reverse_proxy too: it asks its server with a GET of its own and goes on with the
	// next handler when that says yes.
	Rewrite *struct {
		Method string `json:"method"`
	} `json:"rewrite"`
	HandleResponse []json.RawMessage `json:"handle_response"`
	Transport      *struct {
		Protocol string          `json:"protocol"`
		TLS      json.RawMessage `json:"tls"`
	} `json:"transport"`
}

// ParseCaddy turns Caddy's HTTP app into routes: every reverse_proxy under a
// host matcher, with the paths that lead to it.
func ParseCaddy(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, KindCaddy)
	body, ok := raw["http.json"]
	if !ok {
		return nil, errors.New("caddy: http.json missing")
	}
	var app caddyHTTP
	if err := json.Unmarshal(body, &app); err != nil {
		return nil, fmt.Errorf("caddy: http.json: %w", err)
	}
	seen := map[string]bool{}
	for _, srv := range app.Servers {
		tlsOn := serverTLS(srv, cmp.Or(app.HTTPPort, 80))
		var walk func(routes []caddyRoute, hosts []string, path string)
		walk = func(routes []caddyRoute, hosts []string, path string) {
			for _, rt := range routes {
				h, p := hosts, path
				for _, m := range rt.Match {
					var hs, ps []string
					if b, ok := m["host"]; ok {
						_ = json.Unmarshal(b, &hs)
					}
					if b, ok := m["path"]; ok {
						_ = json.Unmarshal(b, &ps)
					}
					if len(hs) > 0 {
						h = hs
					}
					if len(ps) > 0 {
						p = strings.TrimSuffix(ps[0], "*")
					}
				}
				for _, hd := range rt.Handle {
					switch hd.Handler {
					case "subroute":
						walk(hd.Routes, h, p)
					case "reverse_proxy":
						if hd.Rewrite != nil && hd.Rewrite.Method != "" && len(hd.HandleResponse) > 0 {
							continue // forward_auth: not where the name goes
						}
						scheme := "http"
						if hd.Transport != nil && len(hd.Transport.TLS) > 0 && string(hd.Transport.TLS) != "null" {
							scheme = "https"
						}
						for _, up := range hd.Upstreams {
							host, port, err := net.SplitHostPort(up.Dial)
							if err != nil || strings.ContainsAny(up.Dial, "{}") {
								continue // a unix socket or a placeholder
							}
							for _, name := range h {
								r := model.Route{Proxy: KindCaddy, Host: strings.ToLower(name), Path: p,
									Backend: scheme + "://" + net.JoinHostPort(host, port), TLS: tlsOn && !srv.skips(name), Enabled: true,
									Source: snap.Collector}
								if !seen[r.Key()] {
									seen[r.Key()] = true
									snap.Routes = append(snap.Routes, r)
								}
							}
						}
					}
				}
			}
		}
		walk(srv.Routes, nil, "")
	}
	if err := finish(snap, raw, "Caddy"); err != nil {
		return nil, fmt.Errorf("caddy: %w", err)
	}
	snap.Sort()
	return snap, nil
}

// skips: automatic HTTPS leaves this name alone ("http://name:8081" in a Caddyfile).
func (s caddyServer) skips(name string) bool {
	return s.AutomaticHTTPS != nil && slices.Contains(s.AutomaticHTTPS.Skip, name)
}

// serverTLS: Caddy serves its names over HTTPS on every port but the HTTP one, unless automatic HTTPS is off and there are
// no TLS connection policies.
func serverTLS(s caddyServer, httpPort int) bool {
	if len(s.TLSPolicies) > 0 && string(s.TLSPolicies) != "null" {
		return true
	}
	if s.AutomaticHTTPS != nil && s.AutomaticHTTPS.Disable {
		return false
	}
	for _, l := range s.Listen {
		if !strings.HasSuffix(l, ":"+strconv.Itoa(httpPort)) {
			return true
		}
	}
	return false
}
