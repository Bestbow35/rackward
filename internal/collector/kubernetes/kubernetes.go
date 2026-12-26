// Package kubernetes reads a Kubernetes or K3s cluster over its read-only REST
// API (GET only): nodes as observed servers, pods as container guests on their
// scheduled node, NodePort/LoadBalancer services as service hints, and
// networking.k8s.io/v1 Ingresses as routes.
//
// Authentication supports either an explicit API server URL + Bearer token or
// url: "in-cluster" when Rackward runs inside the cluster with a read-only
// ServiceAccount.
package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the registered collector kind.
const Kind = "kubernetes"

// Raw files recorded by Fetch and consumed by Parse.
const (
	FileNodes     = "nodes.json"
	FilePods      = "pods.json"
	FileServices  = "services.json"
	FileIngresses = "ingresses.json"
	FileMissing   = "_missing.txt"
)

const (
	inClusterTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	inClusterCAPath    = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Kubernetes {
			if c.Enabled {
				x, err := New(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
}

type part struct {
	file, path string
	required   bool
	name       string
}

var apiParts = []part{
	{file: FileNodes, path: "/api/v1/nodes", required: true, name: "nodes"},
	{file: FilePods, path: "/api/v1/pods", required: true, name: "pods"},
	{file: FileServices, path: "/api/v1/services", name: "services"},
	{file: FileIngresses, path: "/apis/networking.k8s.io/v1/ingresses", name: "ingresses"},
}

// Client reads one Kubernetes / K3s cluster over its REST API.
type Client struct {
	name       string
	base       string
	namespaces map[string]bool
	hc         *http.Client
}

// New builds a Kubernetes collector from its config entry.
// When c.URL is "in-cluster", it reads KUBERNETES_SERVICE_HOST,
// KUBERNETES_SERVICE_PORT, and the mounted ServiceAccount token and CA bundle.
func New(c config.Kubernetes, log *slog.Logger) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(c.URL), "/")
	token := strings.TrimSpace(c.Token)
	caFile := strings.TrimSpace(c.CAFile)

	if strings.EqualFold(base, "in-cluster") {
		host := os.Getenv("KUBERNETES_SERVICE_HOST")
		port := os.Getenv("KUBERNETES_SERVICE_PORT")
		if host == "" || port == "" {
			return nil, errors.New("in-cluster mode requires KUBERNETES_SERVICE_HOST and KUBERNETES_SERVICE_PORT")
		}
		base = "https://" + net.JoinHostPort(host, port)
		if token == "" {
			b, err := os.ReadFile(inClusterTokenPath)
			if err != nil {
				return nil, fmt.Errorf("read serviceaccount token: %w", err)
			}
			token = strings.TrimSpace(string(b))
		}
		if caFile == "" && !c.Insecure {
			if _, err := os.Stat(inClusterCAPath); err == nil {
				caFile = inClusterCAPath
			}
		}
	} else {
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("url must be http(s)://host:port or in-cluster, got %q", c.URL)
		}
	}

	opts := httpx.Options{
		Collector: c.Name,
		Insecure:  c.Insecure,
		CAFile:    caFile,
		Log:       log,
		Timeout:   20 * time.Second,
	}
	if token != "" {
		opts.Auth = func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Accept", "application/json")
		}
	}
	hc, err := httpx.New(opts)
	if err != nil {
		return nil, err
	}

	nsFilter := map[string]bool{}
	for _, ns := range strings.Split(c.Namespaces, ",") {
		if ns = strings.TrimSpace(ns); ns != "" {
			nsFilter[ns] = true
		}
	}

	return &Client{
		name:       c.Name,
		base:       base,
		namespaces: nsFilter,
		hc:         hc,
	}, nil
}

// Name implements collector.Collector.
func (c *Client) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Client) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Client) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Client) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return parseWithFilter(c.name, raw, c.namespaces)
}

// Fetch implements collector.Fetcher: GETs only, re-encoded through wire types.
func (c *Client) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	for _, p := range apiParts {
		body, err := httpx.Get(ctx, c.hc, c.base+p.path)
		if err == nil {
			body, err = reencode(body, p.file)
		}
		if err == nil {
			raw[p.file] = body
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.required {
			return nil, fmt.Errorf("kubernetes %s: %w", p.name, err)
		}
		missing = append(missing, fmt.Sprintf("%s: %v", p.name, err))
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

func reencode(b []byte, file string) ([]byte, error) {
	wt := WireType(file)
	if wt == nil {
		return b, nil
	}
	if err := json.Unmarshal(b, wt); err != nil {
		return nil, fmt.Errorf("answer not understood: %w", err)
	}
	return json.Marshal(wt)
}
