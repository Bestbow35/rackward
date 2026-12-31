package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// traefik reads Traefik's API (/api/http/routers and /api/http/services).
type traefik struct {
	base string
	hc   *http.Client
}

// NewTraefik builds a Traefik collector.
func NewTraefik(c config.Traefik, log *slog.Logger) (collector.Collector, error) {
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 10 * time.Second}
	if c.Username != "" || c.Password != "" {
		u, p := c.Username, c.Password
		o.Auth = func(r *http.Request) { r.SetBasicAuth(u, p) }
	}
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	f := &traefik{base: strings.TrimRight(c.URL, "/"), hc: hc}
	return &base{name: c.Name, kind: KindTraefik, host: hostOf(c.URL), tlsPort: c.TLSPort, f: f, parse: ParseTraefik}, nil
}

func (t *traefik) fetch(ctx context.Context, raw collector.Raw) error {
	for _, p := range []string{"routers", "services"} {
		body, err := httpx.Get(ctx, t.hc, t.base+"/api/http/"+p+"?per_page=1000")
		if err != nil {
			return err
		}
		raw[p+".json"] = body
	}
	return nil
}

type traefikRouter struct {
	Name     string          `json:"name"`
	Rule     string          `json:"rule"`
	Service  string          `json:"service"`
	Provider string          `json:"provider"`
	Status   string          `json:"status"`
	TLS      json.RawMessage `json:"tls"`
}

type traefikService struct {
	Name         string `json:"name"`
	LoadBalancer *struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
	} `json:"loadBalancer"`
}

var (
	ruleHost = regexp.MustCompile(`Host\(([^)]*)\)`)
	rulePath = regexp.MustCompile("PathPrefix\\(\\s*`([^`]*)`")
	ticked   = regexp.MustCompile("`([^`]*)`")
)

// ParseTraefik turns routers and their services into routes: one per host in
// the router's rule and server of its service.
func ParseTraefik(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, KindTraefik)
	var routers []traefikRouter
	var services []traefikService
	for file, v := range map[string]any{"routers.json": &routers, "services.json": &services} {
		body, ok := raw[file]
		if !ok {
			return nil, fmt.Errorf("traefik: %s missing", file)
		}
		if err := json.Unmarshal(body, v); err != nil {
			return nil, fmt.Errorf("traefik: %s: %w", file, err)
		}
	}
	svc := map[string][]string{}
	for _, s := range services {
		if s.LoadBalancer != nil {
			for _, x := range s.LoadBalancer.Servers {
				svc[s.Name] = append(svc[s.Name], strings.TrimRight(x.URL, "/"))
			}
		}
	}
	for _, r := range routers {
		sname := r.Service
		if !strings.Contains(sname, "@") && r.Provider != "" {
			sname += "@" + r.Provider
		}
		backends := svc[sname]
		if len(backends) == 0 {
			continue // an internal service (api@internal, a redirect)
		}
		path := ""
		if m := rulePath.FindStringSubmatch(r.Rule); m != nil && m[1] != "/" {
			path = m[1]
		}
		tlsOn := len(r.TLS) > 0 && string(r.TLS) != "null"
		for _, hm := range ruleHost.FindAllStringSubmatch(r.Rule, -1) {
			for _, h := range ticked.FindAllStringSubmatch(hm[1], -1) {
				for _, b := range backends {
					snap.Routes = append(snap.Routes, model.Route{Proxy: KindTraefik, Name: r.Name,
						Host: strings.ToLower(h[1]), Path: path, Backend: b, TLS: tlsOn,
						Enabled: r.Status == "" || r.Status == "enabled", Source: snap.Collector})
				}
			}
		}
	}
	if len(routers) > 0 && len(snap.Routes) == 0 {
		snap.Warnings = append(snap.Warnings, "no router with a Host rule and a server")
	}
	if err := finish(snap, raw, "Traefik"); err != nil {
		return nil, fmt.Errorf("traefik: %w", err)
	}
	snap.Sort()
	return snap, nil
}
