// Package kubernetes reads a Kubernetes or K3s cluster over its read-only REST
// API (GET only): nodes as observed servers, the cluster with its apps
// (Deployments and the like, never single pods) as its guests, what in it uses
// what, NodePort/LoadBalancer services as service hints, and
// Ingresses and the Gateway API's HTTPRoutes as routes (decisions 0139, 0192).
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
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/collector/proxy"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Kind is the registered collector kind.
const Kind = "kubernetes"

// Raw files recorded by Fetch and consumed by Parse.
const (
	FileNodes     = "nodes.json"
	FilePods      = "pods.json"
	FileServices  = "services.json"
	FileIngresses = "ingresses.json"

	FileDeployments  = "deployments.json"
	FileStatefulSets = "statefulsets.json"
	FileDaemonSets   = "daemonsets.json"
	FileDomains      = "domainmappings.json" // Knative, when the cluster has it
	FileGateways     = "gateways.json"       // Gateway API, when the cluster has it
	FileHTTPRoutes   = "httproutes.json"
	FileListenerSets = "listenersets.json" // listeners kept apart from their Gateway
	FileTraffic      = "traffic.json"      // Istio's numbers, from the Prometheus given
	FileCerts        = "certs.json"        // what the cluster serves for its HTTPS names, when health is due

	FileMissing = "_missing.txt"
)

const (
	inClusterTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token" //nolint:gosec // where Kubernetes mounts it, not a token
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
	extra      bool // not part of every cluster: a 404 is no problem
	warnDenied bool // of an extra part: a refusal is a warning when the cluster has the list
	name       string
}

const gatewayAPI = "/apis/gateway.networking.k8s.io"

var apiParts = []part{
	{file: FileNodes, path: "/api/v1/nodes", required: true, name: "nodes"},
	{file: FilePods, path: "/api/v1/pods", required: true, name: "pods"},
	{file: FileServices, path: "/api/v1/services", name: "services"},
	{file: FileIngresses, path: "/apis/networking.k8s.io/v1/ingresses", name: "ingresses"},
	{file: FileDeployments, path: "/apis/apps/v1/deployments", name: "deployments"},
	{file: FileStatefulSets, path: "/apis/apps/v1/statefulsets", name: "statefulsets"},
	{file: FileDaemonSets, path: "/apis/apps/v1/daemonsets", name: "daemonsets"},
	{file: FileDomains, path: "/apis/serving.knative.dev/v1beta1/domainmappings", extra: true, name: "Knative domain mappings"},
	{file: FileGateways, path: gatewayAPI + "/v1/gateways", extra: true, warnDenied: true, name: "Gateways"},
	{file: FileListenerSets, path: gatewayAPI + "/v1/listenersets", extra: true, warnDenied: true, name: "ListenerSets"},
	{file: FileHTTPRoutes, path: gatewayAPI + "/v1/httproutes", extra: true, warnDenied: true, name: "HTTPRoutes"},
}

// trafficQuery is the one question asked of Prometheus: the requests between workloads in the last hour, as Istio counts them.
const trafficQuery = `sum by (source_workload_namespace, source_workload, destination_workload_namespace, destination_workload, response_code) (increase(istio_requests_total[1h])) > 0`

const (
	pageSize = 500 // objects per answer
	maxPages = 100
)

// Client reads one Kubernetes / K3s cluster over its REST API.
type Client struct {
	name       string
	base       string
	namespaces map[string]bool
	hc         *http.Client
	prometheus string       // "" = not asked
	pc         *http.Client // without the cluster's token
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
		if caFile == "" && !c.Insecure && c.CertSHA256 == "" {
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
		Collector:  c.Name,
		Insecure:   c.Insecure,
		CAFile:     caFile,
		CertSHA256: c.CertSHA256,
		Log:        log,
		Timeout:    20 * time.Second,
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

	out := &Client{name: c.Name, base: base, namespaces: nsFilter, hc: hc}
	if out.prometheus = strings.TrimRight(strings.TrimSpace(c.Prometheus), "/"); out.prometheus != "" {
		// Its own client: the cluster's token isn't sent to Prometheus. Nor is the
		// remembered certificate used: that one is the API server's.
		if out.pc, err = httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, Log: log, Timeout: 10 * time.Second}); err != nil {
			return nil, err
		}
	}
	return out, nil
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
		body, err := c.list(ctx, p.path)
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
		if p.extra && notThere(err) && !c.refused(ctx, p, err) {
			continue
		}
		missing = append(missing, fmt.Sprintf("%s: %v", p.name, err))
	}
	if c.prometheus != "" {
		body, err := httpx.Get(ctx, c.pc, c.prometheus+"/api/v1/query?query="+url.QueryEscape(trafficQuery))
		if err == nil {
			body, err = reencode(body, FileTraffic)
		}
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err != nil:
			missing = append(missing, fmt.Sprintf("Prometheus: %v", err))
		default:
			raw[FileTraffic] = body
		}
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	if collector.HealthDue(ctx, c.name) {
		if err := c.certs(ctx, raw); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

// certs reads the certificate the cluster serves for each HTTPS name, at the first of its entrances that answers. With none
// answering nothing is said about them, so the last reading stays.
func (c *Client) certs(ctx context.Context, raw collector.Raw) error {
	snap, err := c.Parse(raw)
	if err != nil {
		return err
	}
	hosts := []string{}
	for _, r := range snap.Routes {
		if h := proxy.CertHost(r.Host); r.TLS && h != "" && !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	slices.Sort(hosts)
	own, err := gatewayAddresses(raw)
	if err != nil {
		return err
	}
	var ips []string
	for _, cl := range snap.Clusters {
		ips = append(ips, cl.Entrances...)
	}
	// A Gateway has addresses of its own, maybe another than the Ingresses': its names are asked there.
	at := map[string][]string{}
	where := map[string][]string{}
	for _, h := range hosts {
		to := ips
		if len(own[h]) > 0 {
			to = own[h]
		}
		key := strings.Join(to[:min(3, len(to))], " ")
		at[key], where[key] = to[:min(3, len(to))], append(where[key], h)
	}
	certs := []proxy.Cert{}
	silent := false
	for _, key := range slices.Sorted(maps.Keys(at)) {
		ip := firstAnswering(ctx, at[key])
		if ip == "" {
			silent = true
			continue
		}
		certs = append(certs, proxy.ReadCerts(ctx, ip, httpsPort, where[key])...)
	}
	if silent && len(certs) == 0 {
		return ctx.Err()
	}
	raw[FileCerts], err = json.Marshal(certs)
	return err
}

func firstAnswering(ctx context.Context, ips []string) string {
	open := make([]bool, len(ips))
	var wg safe.Group
	for i, ip := range ips {
		wg.Go(func() { open[i] = answers(ctx, ip) })
	}
	wg.Wait()
	if i := slices.Index(open, true); i >= 0 {
		return ips[i]
	}
	return ""
}

const httpsPort = 443

func answers(ctx context.Context, ip string) bool {
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(httpsPort)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// list reads a list whole: the server hands a long one out in pages.
func (c *Client) list(ctx context.Context, path string) ([]byte, error) {
	var all struct {
		Items []json.RawMessage `json:"items"`
	}
	next := ""
	for range maxPages {
		q := url.Values{"limit": {strconv.Itoa(pageSize)}}
		if next != "" {
			q.Set("continue", next)
		}
		body, err := httpx.Get(ctx, c.hc, c.base+path+"?"+q.Encode())
		if err != nil {
			return nil, err
		}
		var page struct {
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("answer not understood: %w", err)
		}
		all.Items = append(all.Items, page.Items...)
		if next = page.Metadata.Continue; next == "" {
			return json.Marshal(all)
		}
	}
	return nil, fmt.Errorf("more than %d objects", maxPages*pageSize)
}

// refused: the login may not read a list the cluster does have. A server says 403 for a list it doesn't have too, so it is
// asked what the list's group holds, which every login may see.
func (c *Client) refused(ctx context.Context, p part, err error) bool {
	var se *httpx.StatusError
	if !p.warnDenied || !errors.As(err, &se) || se.Code != http.StatusForbidden {
		return false
	}
	at := strings.LastIndex(p.path, "/")
	body, err := httpx.Get(ctx, c.hc, c.base+p.path[:at])
	if err != nil {
		return false
	}
	var have struct {
		Resources []struct {
			Name string `json:"name"`
		} `json:"resources"`
	}
	if json.Unmarshal(body, &have) != nil {
		return false
	}
	for _, r := range have.Resources {
		if r.Name == p.path[at+1:] {
			return true
		}
	}
	return false
}

// notThere: the server has no such list, or doesn't say so to a login that may not read it.
func notThere(err error) bool {
	var se *httpx.StatusError
	return errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusForbidden)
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
