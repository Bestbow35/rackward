package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Cloudflare reads Cloudflare Tunnels: each tunnel's public hostnames and the
// service each one goes to (remotely managed tunnels; a tunnel run from a
// local config file has no configuration in the API and is listed only).
type Cloudflare struct {
	name, base, account string
	hc                  *http.Client
}

// NewCloudflare builds a Cloudflare Tunnel collector.
func NewCloudflare(c config.Cloudflare, log *slog.Logger) (collector.Collector, error) {
	tok := c.APIToken
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 15 * time.Second, Auth: func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }})
	if err != nil {
		return nil, err
	}
	return &Cloudflare{name: c.Name, base: strings.TrimRight(c.URL, "/"), account: c.AccountID, hc: hc}, nil
}

// Name implements collector.Collector.
func (c *Cloudflare) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Cloudflare) Kind() string { return KindCloudflare }

// Collect implements collector.Collector.
func (c *Cloudflare) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Cloudflare) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseCloudflare(c.name, raw)
}

type cfEnvelope struct {
	Success bool            `json:"success"`
	Errors  []cfMessage     `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type cfMessage struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Cloudflare) get(ctx context.Context, path string) ([]byte, error) {
	body, err := httpx.Get(ctx, c.hc, c.base+path)
	if err != nil {
		return nil, err
	}
	var env cfEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("cloudflare %s: %w", path, err)
	}
	if !env.Success {
		msgs := make([]string, 0, len(env.Errors))
		for _, e := range env.Errors {
			msgs = append(msgs, fmt.Sprintf("%d %s", e.Code, e.Message))
		}
		return nil, fmt.Errorf("cloudflare %s: %s", path, strings.Join(msgs, "; "))
	}
	return body, nil
}

// Fetch lists the accounts (unless one is set), each account's tunnels and
// each tunnel's configuration. GET only.
func (c *Cloudflare) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	accounts := []string{c.account}
	if c.account == "" {
		body, err := c.get(ctx, "/accounts?per_page=50")
		if err != nil {
			return nil, err
		}
		raw["accounts.json"] = body
		var env struct {
			Result []struct {
				ID string `json:"id"`
			} `json:"result"`
		}
		_ = json.Unmarshal(body, &env)
		accounts = accounts[:0]
		for _, a := range env.Result {
			accounts = append(accounts, a.ID)
		}
		if len(accounts) == 0 {
			// A token with only Cloudflare Tunnel: Read can't list accounts.
			return nil, errors.New("cloudflare: the token can't list your accounts: set account_id (Cloudflare dashboard → your account's home → Account ID)")
		}
	}
	var missing []string
	for _, a := range accounts {
		body, err := c.get(ctx, "/accounts/"+url.PathEscape(a)+"/cfd_tunnel?is_deleted=false&per_page=100")
		if err != nil {
			return nil, err
		}
		raw["tunnels-"+a+".json"] = body
		var env struct {
			Result []cfTunnel `json:"result"`
		}
		_ = json.Unmarshal(body, &env)
		for _, t := range env.Result {
			cb, err := c.get(ctx, "/accounts/"+url.PathEscape(a)+"/cfd_tunnel/"+url.PathEscape(t.ID)+"/configurations")
			if err != nil {
				if ctx.Err() != nil {
					return nil, err
				}
				missing = append(missing, fmt.Sprintf("tunnel %s: %v", t.Name, err))
				continue
			}
			raw["config-"+t.ID+".json"] = cb
		}
	}
	if len(missing) > 0 {
		raw["_missing.txt"] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

type cfTunnel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"` // healthy | degraded | down | inactive
}

// ParseCloudflare turns tunnels and their ingress rules into routes. The
// catch-all rule (no hostname) and http_status: services are not routes.
func ParseCloudflare(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, KindCloudflare)
	files := raw.Files()
	for _, f := range files {
		if !strings.HasPrefix(f, "tunnels-") {
			continue
		}
		var env struct {
			Result []cfTunnel `json:"result"`
		}
		if err := json.Unmarshal(raw[f], &env); err != nil {
			return nil, fmt.Errorf("cloudflare: %s: %w", f, err)
		}
		for _, t := range env.Result {
			body, ok := raw["config-"+t.ID+".json"]
			if !ok {
				continue
			}
			var cenv struct {
				Result struct {
					Config *struct {
						Ingress []struct {
							Hostname string `json:"hostname"`
							Path     string `json:"path"`
							Service  string `json:"service"`
						} `json:"ingress"`
					} `json:"config"`
				} `json:"result"`
			}
			if err := json.Unmarshal(body, &cenv); err != nil {
				return nil, fmt.Errorf("cloudflare: config of tunnel %s: %w", t.Name, err)
			}
			if cenv.Result.Config == nil {
				snap.Warnings = append(snap.Warnings, "tunnel "+t.Name+" is run from a local config file: its hostnames aren't in the API")
				continue
			}
			for _, in := range cenv.Result.Config.Ingress {
				svc := strings.TrimRight(in.Service, "/")
				if in.Hostname == "" || strings.HasPrefix(svc, "http_status:") || svc == "" {
					continue
				}
				snap.Routes = append(snap.Routes, model.Route{Proxy: KindCloudflare, Name: t.Name,
					Host: strings.ToLower(in.Hostname), Path: cfPath(in.Path),
					Backend: svc, TLS: true, Enabled: t.Status != "inactive" && t.Status != "down", Source: snap.Collector})
			}
		}
	}
	if m, ok := raw["_missing.txt"]; ok {
		snap.Warnings = append(snap.Warnings, strings.Split(strings.TrimSpace(string(m)), "\n")...)
	}
	sort.Strings(snap.Warnings)
	snap.Sort()
	return snap, nil
}

// cfPath turns an ingress path regex ("^/api/.*") into the prefix it means.
func cfPath(p string) string {
	p = strings.TrimSuffix(strings.TrimPrefix(p, "^"), "$")
	p = strings.TrimSuffix(strings.TrimSuffix(p, ".*"), "*")
	return p
}
