package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// npm reads Nginx Proxy Manager's API with a View Only user: one login POST
// (/api/tokens), then GETs with the token. NPMplus, a fork with the same API,
// gives the token as a cookie instead, which the client's jar sends back.
type npm struct {
	base, email, password string
	hc                    *http.Client
	mu                    sync.Mutex
	token                 string
}

// NewNPM builds a Nginx Proxy Manager collector.
func NewNPM(c config.NPM, log *slog.Logger) (collector.Collector, error) {
	f := &npm{base: strings.TrimRight(c.URL, "/"), email: c.Email, password: c.Password}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second, Cookies: true, AllowWrite: []string{"POST /api/tokens"},
		Auth: func(r *http.Request) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.token != "" && r.URL.Path != "/api/tokens" {
				r.Header.Set("Authorization", "Bearer "+f.token)
			}
		}})
	if err != nil {
		return nil, err
	}
	f.hc = hc
	return &base{name: c.Name, kind: KindNPM, host: hostOf(c.URL), tlsPort: c.TLSPort, f: f, parse: ParseNPM}, nil
}

func (n *npm) fetch(ctx context.Context, raw collector.Raw) error {
	if err := n.login(ctx); err != nil {
		return err
	}
	body, err := httpx.Get(ctx, n.hc, n.base+"/api/nginx/proxy-hosts?expand=certificate")
	if err != nil {
		return err
	}
	raw["proxy-hosts.json"] = body
	return nil
}

func (n *npm) login(ctx context.Context) error {
	n.mu.Lock()
	n.token = ""
	n.mu.Unlock()
	body, _ := json.Marshal(map[string]string{"identity": n.email, "secret": n.password})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.base+"/api/tokens", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, _, err := httpx.Do(n.hc, req)
	if err != nil {
		return fmt.Errorf("npm login: %w", err)
	}
	var t struct {
		Token   string `json:"token"`
		Expires string `json:"expires"` // NPMplus: this, and the token in a cookie
		TOTP    *bool  `json:"requiresTotp"`
	}
	err = json.Unmarshal(resp, &t)
	switch {
	case err == nil && t.Token == "" && t.TOTP != nil:
		return errors.New("npm login: this user has two-step sign-in on, which Rackward can't answer; use a user without it")
	case err != nil || (t.Token == "" && t.Expires == ""):
		return errors.New("npm login: no token in the answer")
	}
	n.mu.Lock()
	n.token = t.Token
	n.mu.Unlock()
	return nil
}

// flexBool reads true/false/1/0, as NPM and Pangolin send them.
type flexBool bool

func (b *flexBool) UnmarshalJSON(d []byte) error {
	s := strings.Trim(string(d), `"`)
	*b = flexBool(s == "true" || s == "1")
	return nil
}

type npmHost struct {
	ID            int      `json:"id"`
	DomainNames   []string `json:"domain_names"`
	ForwardScheme string   `json:"forward_scheme"`
	ForwardHost   string   `json:"forward_host"`
	ForwardPort   int      `json:"forward_port"`
	CertificateID any      `json:"certificate_id"` // 0, an ID, or "new" while it is created
	Enabled       flexBool `json:"enabled"`
	Locations     []struct {
		Path          string `json:"path"`
		ForwardScheme string `json:"forward_scheme"`
		ForwardHost   string `json:"forward_host"`
		ForwardPort   int    `json:"forward_port"`
	} `json:"locations"`
	Certificate *struct {
		NiceName  string   `json:"nice_name"`
		Provider  string   `json:"provider"`
		ExpiresOn string   `json:"expires_on"`
		Domains   []string `json:"domain_names"`
	} `json:"certificate"`
}

// ParseNPM turns NPM's proxy hosts into routes (one per domain, plus one per
// custom location). TLS = the host has a certificate.
func ParseNPM(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, KindNPM)
	body, ok := raw["proxy-hosts.json"]
	if !ok {
		return nil, errors.New("npm: proxy-hosts.json missing")
	}
	var hosts []npmHost
	if err := json.Unmarshal(body, &hosts); err != nil {
		return nil, fmt.Errorf("npm: proxy-hosts.json: %w", err)
	}
	for _, h := range hosts {
		tlsOn := false
		switch v := h.CertificateID.(type) {
		case float64:
			tlsOn = v > 0
		case string:
			tlsOn = v != "" && v != "0"
		}
		for _, d := range h.DomainNames {
			d = strings.ToLower(strings.TrimSpace(d))
			snap.Routes = append(snap.Routes, model.Route{Proxy: KindNPM, Name: fmt.Sprintf("proxy host %d", h.ID), Host: d,
				Backend: backendURL(h.ForwardScheme, h.ForwardHost, h.ForwardPort), TLS: tlsOn, Enabled: bool(h.Enabled),
				Source: snap.Collector})
			for _, l := range h.Locations {
				if l.ForwardHost == "" || l.Path == "" || l.Path == "/" {
					continue
				}
				snap.Routes = append(snap.Routes, model.Route{Proxy: KindNPM, Name: fmt.Sprintf("proxy host %d", h.ID),
					Host: d, Path: l.Path, Backend: backendURL(l.ForwardScheme, l.ForwardHost, l.ForwardPort), TLS: tlsOn,
					Enabled: bool(h.Enabled), Source: snap.Collector})
			}
		}
	}
	if err := finish(snap, raw, "Nginx Proxy Manager"); err != nil {
		return nil, fmt.Errorf("npm: %w", err)
	}
	// A certificate the handshake couldn't read: NPM's own record of its expiry.
	byDomain := map[string]string{}
	for _, h := range hosts {
		if h.Certificate != nil && h.Certificate.ExpiresOn != "" {
			for _, d := range h.DomainNames {
				byDomain[strings.ToLower(d)] = h.Certificate.ExpiresOn
			}
		}
	}
	for i := range snap.Health {
		it := &snap.Health[i]
		if it.NotAfter != nil {
			continue
		}
		if t, err := parseNPMTime(byDomain[it.Name]); err == nil {
			it.NotAfter = &t
			it.Status = model.HealthOK
			it.Reasons = []string{"expiry from Nginx Proxy Manager (the handshake failed)"}
		}
	}
	snap.Sort()
	return snap, nil
}

func parseNPMTime(s string) (time.Time, error) {
	for _, f := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05.000Z"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("npm: time %q", s)
}
