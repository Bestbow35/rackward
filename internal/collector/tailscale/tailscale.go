// Package tailscale reads a Tailscale tailnet over either the local tailscaled
// Unix socket (GET /localapi/v0/status, zero API keys) or the read-only
// Tailscale Cloud API (GET /api/v2/tailnet/{tailnet}/devices).
package tailscale

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
)

const (
	DefaultSocket  = "/var/run/tailscale/tailscaled.sock"
	DefaultAPIURL  = "https://api.tailscale.com"
	WireType       = "tailscale"
	FileLocal      = "local_status.json"
	FileCloud      = "cloud_devices.json"
	maxResponseLen = 16 << 20
)

func init() {
	collector.Register(Kind, func(cfg *config.Config, _ *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Tailscale {
			if c.Enabled {
				x, err := New(c)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
}

// Collector reads Tailscale peers into a Rackward snapshot.
type Collector struct {
	name    string
	mode    string // "local" | "cloud"
	sock    string
	apiURL  string
	tailnet string
	token   string
	client  *http.Client
}

// New constructs a read-only Tailscale collector from config.
func New(cfg config.Tailscale) (*Collector, error) {
	u := strings.TrimSpace(cfg.URL)
	if u == "" || strings.EqualFold(u, "local") {
		u = "unix://" + DefaultSocket
	}
	timeout := 10 * time.Second
	c := &Collector{
		name:    cfg.Name,
		tailnet: strings.TrimSpace(cfg.Tailnet),
		token:   strings.TrimSpace(cfg.Token),
	}
	if c.tailnet == "" {
		c.tailnet = "-"
	}
	if strings.HasPrefix(u, "unix://") || strings.HasPrefix(u, "/") {
		c.mode = "local"
		c.sock = strings.TrimPrefix(u, "unix://")
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", c.sock)
			},
		}
		c.client = &http.Client{Transport: tr, Timeout: timeout}
	} else {
		c.mode = "cloud"
		c.apiURL = strings.TrimRight(u, "/")
		c.client = &http.Client{Timeout: timeout}
	}
	return c, nil
}

func (c *Collector) Name() string { return c.name }
func (c *Collector) Kind() string { return Kind }

func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	now := time.Now().UTC()
	if c.mode == "local" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local-tailscaled.sock/localapi/v0/status", nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("tailscale localapi %s: %w", c.sock, err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseLen))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("tailscale localapi: HTTP %d", resp.StatusCode)
		}
		tn, peers, err := parseLocalStatus(body)
		if err != nil {
			return nil, err
		}
		return buildSnapshot(c.name, tn, peers, now), nil
	}

	endpoint := c.apiURL + "/api/v2/tailnet/" + url.PathEscape(c.tailnet) + "/devices?fields=all"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tailscale api: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseLen))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tailscale api: HTTP %d", resp.StatusCode)
	}
	peers, err := parseCloudDevices(body, now)
	if err != nil {
		return nil, err
	}
	tn := c.tailnet
	if tn == "-" {
		tn = ""
	}
	return buildSnapshot(c.name, tn, peers, now), nil
}
