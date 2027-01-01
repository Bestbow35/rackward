package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Portainer reads every Docker environment a Portainer server manages,
// through Portainer's own Docker proxy (/api/endpoints/<id>/docker/…). GET
// only; the access token goes in X-API-Key.
type Portainer struct {
	name  string
	base  string
	host  string // the Portainer server's address: the host of its local-socket environment
	hc    *http.Client
	ports imagePorts
}

// NewPortainer builds the collector from its config entry.
func NewPortainer(c config.Portainer, log *slog.Logger) (*Portainer, error) {
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port], got %q", c.URL)
	}
	key := c.APIKey
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 15 * time.Second, Auth: func(r *http.Request) { r.Header.Set("X-API-Key", key) }})
	if err != nil {
		return nil, err
	}
	return &Portainer{name: c.Name, base: u.String(), host: u.Hostname(), hc: hc}, nil
}

// Name implements collector.Collector.
func (p *Portainer) Name() string { return p.name }

// Kind implements collector.Collector.
func (p *Portainer) Kind() string { return KindPortainer }

// Collect implements collector.Collector.
func (p *Portainer) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := p.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return p.Parse(raw)
}

// Parse implements collector.Fetcher.
func (p *Portainer) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParsePortainer(p.name, raw)
}

// envParts are the Docker reads per environment, through Portainer's proxy.
var envParts = []part{
	{file: FileInfo, path: "/docker/info", required: true, name: "host info"},
	{file: FileContainers, path: "/docker/containers/json?all=1", required: true, name: "containers"},
	{file: FileImages, path: "/docker/images/json", name: "images (digests)"},
	{file: FileNetworks, path: "/docker/networks", name: "networks (macvlan/ipvlan addresses)"},
}

// Fetch implements collector.Fetcher. The environment list is required; an
// environment that is down or doesn't answer is listed and skipped.
func (p *Portainer) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	// The version: /api/system/status since 2.18, /api/status before.
	for _, path := range []string{"/api/system/status", "/api/status"} {
		body, err := httpx.Get(ctx, p.hc, p.base+path)
		if err == nil {
			if body, err = reencode(body, FileStatus); err == nil {
				raw[FileStatus] = body
				break
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	// excludeSnapshots: the list otherwise carries every environment's last
	// snapshot (all its containers), which can be megabytes.
	body, err := httpx.Get(ctx, p.hc, p.base+"/api/endpoints?excludeSnapshots=true")
	if err == nil {
		body, err = reencode(body, FileEnvironments)
	}
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			return nil, fmt.Errorf("portainer: environments: %w (check the access token)", err)
		}
		return nil, fmt.Errorf("portainer: environments: %w", err)
	}
	raw[FileEnvironments] = body
	var envs []Environment
	_ = json.Unmarshal(body, &envs)
	for _, env := range envs {
		if !dockerEnv(env.Type) {
			continue
		}
		label := fmt.Sprintf("environment %s", env.Name)
		if env.Status != 1 {
			missing = append(missing, label+": down in Portainer")
			continue
		}
		dir := envDir(env.ID)
		base := fmt.Sprintf("%s/api/endpoints/%d", p.base, env.ID)
		m, err := fetchParts(ctx, p.hc, base, dir, envParts, raw)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			for f := range raw {
				if strings.HasPrefix(f, dir) {
					delete(raw, f)
				}
			}
			missing = append(missing, label+": "+err.Error())
			continue
		}
		x, err := p.ports.fetch(ctx, engineAsk(p.hc, base+"/docker"), dir, "", raw)
		if err != nil {
			return nil, err
		}
		if x != "" {
			m = append(m, x)
		}
		for _, x := range m {
			missing = append(missing, label+": "+x)
		}
		setHost(raw, dir, []string{envHost(env.URL, p.host)})
	}
	setMissing(raw, missing)
	return raw, nil
}

func dockerEnv(t int) bool { return t == envDocker || t == envAgent || t == envEdgeAgent }

// envHost is where an environment's Docker runs: the address in its URL, or
// Portainer's own for a local socket. Edge agents have none (identified by
// their host name only).
func envHost(raw, portainer string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch u.Scheme {
	case "unix", "npipe":
		return portainer
	case "tcp", "http", "https":
		return u.Hostname()
	}
	return ""
}
