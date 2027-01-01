// Package docker reads Docker hosts (M14, decision 0029): one host over its
// Engine API (kind docker; through a read-only socket proxy, or a local unix
// socket), or every Docker environment a manager looks after: Portainer (kind
// portainer), Komodo, Arcane and Dockhand (decision 0158). All report each host as an observed device (it merges with the
// VM, LXC or server that has its address) and its containers as guests, with
// their image, published ports (service hints, probed on the host's address
// at those ports only), own LAN address on macvlan/ipvlan networks, and their
// health check as a health item. GET only, but for Komodo's /read.
package docker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kinds.
const (
	Kind          = "docker"
	KindPortainer = "portainer"
)

// Raw files. A Portainer environment's files live under env/<id>/.
const (
	FileInfo         = "info.json"        // GET /info
	FileContainers   = "containers.json"  // GET /containers/json?all=1
	FileImages       = "images.json"      // GET /images/json
	FileNetworks     = "networks.json"    // GET /networks
	FileImagePorts   = "image-ports.json" // from GET /images/<id>/json, for containers on the host's network
	FileStatus       = "status.json"      // Portainer: GET /api/system/status
	FileEnvironments = "endpoints.json"   // Portainer: GET /api/endpoints
	FileHost         = "_host.txt"        // the host's addresses (one per line), or its name
	FileMissing      = "_missing.txt"     // parts that weren't read: "<part>: <why>"
)

func init() {
	collector.RegisterParser(Kind, ParseEngine)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Docker {
			if c.Enabled {
				x, err := NewEngine(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
	collector.RegisterParser(KindPortainer, ParsePortainer)
	collector.Register(KindPortainer, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Portainer {
			if c.Enabled {
				x, err := NewPortainer(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
	registerManagers()
}

// part is one Engine API read. The hint says what to do about a 403 (the
// socket proxy's setting for that section).
type part struct {
	file, path string
	required   bool
	name, hint string
}

var engineParts = []part{
	{file: FileInfo, path: "/info", required: true, name: "host info", hint: "INFO=1"},
	{file: FileContainers, path: "/containers/json?all=1", required: true, name: "containers", hint: "CONTAINERS=1"},
	{file: FileImages, path: "/images/json", name: "images (digests)", hint: "IMAGES=1"},
	{file: FileNetworks, path: "/networks", name: "networks (macvlan/ipvlan addresses)", hint: "NETWORKS=1"},
}

// Engine reads one Docker host's Engine API.
type Engine struct {
	name  string
	base  string
	local bool   // a unix socket: the host is the machine Rackward runs on
	host  string // the URL's host (an address or a name)
	hc    *http.Client
	ports imagePorts
}

// NewEngine builds the collector from its config entry: tcp://host:port and
// http:// are plain HTTP (a socket proxy), https:// verifies TLS (ca_file,
// insecure), unix:///path is a local socket.
func NewEngine(c config.Docker, log *slog.Logger) (*Engine, error) {
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil {
		return nil, fmt.Errorf("url: %w", err)
	}
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 15 * time.Second}
	e := &Engine{name: c.Name}
	switch u.Scheme {
	case "unix":
		if u.Path == "" {
			return nil, fmt.Errorf("url: unix:// needs a socket path, got %q", c.URL)
		}
		o.UnixSocket, e.base, e.local = u.Path, "http://docker", true
	case "tcp", "http":
		e.base = "http://" + u.Host
	case "https":
		e.base = "https://" + u.Host
	default:
		return nil, fmt.Errorf("url must be tcp://, http(s):// or unix://, got %q", c.URL)
	}
	if u.Scheme != "unix" && u.Host == "" {
		return nil, fmt.Errorf("url has no host: %q", c.URL)
	}
	e.host = u.Hostname()
	// tcp://127.0.0.1:2375 (a proxy on this machine): the host is this
	// machine, and a loopback address identifies nothing.
	if a, err := netip.ParseAddr(e.host); (err == nil && a.IsLoopback()) || e.host == "localhost" {
		e.local = true
	}
	if e.hc, err = httpx.New(o); err != nil {
		return nil, err
	}
	return e, nil
}

// Name implements collector.Collector.
func (e *Engine) Name() string { return e.name }

// Kind implements collector.Collector.
func (e *Engine) Kind() string { return Kind }

// Collect implements collector.Collector.
func (e *Engine) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := e.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return e.Parse(raw)
}

// Parse implements collector.Fetcher.
func (e *Engine) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseEngine(e.name, raw)
}

// Fetch implements collector.Fetcher: GETs only.
func (e *Engine) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	missing, err := fetchParts(ctx, e.hc, e.base, "", engineParts, raw)
	if err != nil {
		return nil, fmt.Errorf("docker: %w", err)
	}
	x, err := e.ports.fetch(ctx, engineAsk(e.hc, e.base), "", "IMAGES=1", raw)
	if err != nil {
		return nil, fmt.Errorf("docker: %w", err)
	}
	if x != "" {
		missing = append(missing, x)
	}
	hosts := []string{e.host}
	if e.local {
		hosts = localAddrs()
	}
	setHost(raw, "", hosts)
	setMissing(raw, missing)
	return raw, nil
}

// fetchParts GETs each part into raw[dir+file], re-encoded through its wire
// type. A required part that fails is an error; any other is listed.
func fetchParts(ctx context.Context, hc *http.Client, base, dir string, parts []part, raw collector.Raw) ([]string, error) {
	var missing []string
	for _, p := range parts {
		body, err := httpx.Get(ctx, hc, base+p.path)
		if err == nil {
			body, err = reencode(body, p.file)
		}
		if err == nil {
			raw[dir+p.file] = body
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.required {
			return nil, fmt.Errorf("%s: %w", p.name, explain(err, p.hint))
		}
		missing = append(missing, p.name+": "+explain(err, p.hint).Error())
	}
	return missing, nil
}

// explain turns a 403 into what to change.
func explain(err error, hint string) error {
	var se *httpx.StatusError
	if errors.As(err, &se) && se.Code == http.StatusForbidden && hint != "" {
		return fmt.Errorf("not allowed (%s)", hint)
	}
	return err
}

// setHost records the host's addresses (or name) for dir ("" or env/<id>/).
func setHost(raw collector.Raw, dir string, hosts []string) {
	var keep []string
	for _, h := range hosts {
		if h = strings.TrimSpace(h); h != "" {
			keep = append(keep, h)
		}
	}
	if len(keep) > 0 {
		raw[dir+FileHost] = []byte(strings.Join(keep, "\n") + "\n")
	}
}

func setMissing(raw collector.Raw, missing []string) {
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
}

// localAddrs are this machine's LAN addresses (IPv4 first), for a Docker
// host reached over a local socket. Docker's and other virtual bridges are
// left out: they're the same on every host and identify nothing.
func localAddrs() []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var v4, v6 []string
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || virtualIf(ifc.Name) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil || p.Addr().IsLinkLocalUnicast() {
				continue
			}
			if p.Addr().Is4() {
				v4 = append(v4, p.Addr().String())
			} else {
				v6 = append(v6, p.Addr().String())
			}
		}
	}
	return append(v4, v6...)
}

func virtualIf(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "cni", "flannel", "podman", "vxlan"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
