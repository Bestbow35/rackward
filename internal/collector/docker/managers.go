package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Docker managers other than Portainer (decision 0158): Komodo, Arcane and
// Dockhand. Each has an API of its own, so the raw files hold its answers (only
// the fields read), and the parser turns every environment into the Engine API's
// shapes. From there on parseHost does the same for all of them.

// Kinds.
const (
	KindKomodo   = "komodo"
	KindArcane   = "arcane"
	KindDockhand = "dockhand"
)

// FileManagerEnvs lists a manager's environments: Komodo's servers, Arcane's and Dockhand's environments.
const FileManagerEnvs = "environments.json"

// manager is what the three share.
type manager struct {
	name, kind string
	base       string
	host       string // the manager's own address: the host of the Docker it runs on
	port       int    // the port of that address
	hc         *http.Client
	ports      imagePorts
	read       func(ctx context.Context, m *manager, raw collector.Raw) ([]string, error)
}

func registerManagers() {
	reg := func(kind string, list func(*config.Config) []config.DockerManager, build func(config.DockerManager, *slog.Logger) (collector.Collector, error),
		envs func(collector.Raw) ([]envFiles, error)) {
		collector.RegisterParser(kind, func(name string, raw collector.Raw) (*collector.Snapshot, error) {
			return parseManager(name, kind, raw, envs)
		})
		collector.Register(kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
			var out []collector.Collector
			for _, c := range list(cfg) {
				if c.Enabled {
					x, err := build(c, log)
					if err != nil {
						return nil, fmt.Errorf("%s: %w", c.Name, err)
					}
					out = append(out, x)
				}
			}
			return out, nil
		})
	}
	reg(KindKomodo, func(c *config.Config) []config.DockerManager { return c.Collectors.Komodo }, NewKomodo, komodoEnvs)
	reg(KindArcane, func(c *config.Config) []config.DockerManager { return c.Collectors.Arcane }, NewArcane, arcaneEnvs)
	reg(KindDockhand, func(c *config.Config) []config.DockerManager { return c.Collectors.Dockhand }, NewDockhand, dockhandEnvs)
}

func newManager(kind string, c config.DockerManager, log *slog.Logger, o httpx.Options,
	read func(context.Context, *manager, collector.Raw) ([]string, error)) (*manager, error) {
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port], got %q", c.URL)
	}
	o.Collector, o.Insecure, o.CAFile, o.CertSHA256, o.Log, o.Timeout = c.Name, c.Insecure, c.CAFile, c.CertSHA256, log, 15*time.Second
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	port, _ := strconv.Atoi(cmp.Or(u.Port(), map[string]string{"http": "80", "https": "443"}[u.Scheme]))
	return &manager{name: c.Name, kind: kind, base: u.String(), host: u.Hostname(), port: port, hc: hc, read: read}, nil
}

// published: a container publishes the port the manager is read at. Behind a proxy on another machine it doesn't, and then
// the manager's address says nothing about where that container runs.
func (m *manager) published(ports []Port) bool {
	return slices.ContainsFunc(ports, func(p Port) bool {
		ip, err := netip.ParseAddr(p.IP)
		return p.PublicPort == m.port && p.Type == "tcp" && (err != nil || !ip.IsLoopback())
	})
}

// Name implements collector.Collector.
func (m *manager) Name() string { return m.name }

// Kind implements collector.Collector.
func (m *manager) Kind() string { return m.kind }

// Collect implements collector.Collector.
func (m *manager) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := m.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return m.Parse(raw)
}

// Parse implements collector.Fetcher.
func (m *manager) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	envs := map[string]func(collector.Raw) ([]envFiles, error){KindKomodo: komodoEnvs, KindArcane: arcaneEnvs, KindDockhand: dockhandEnvs}
	return parseManager(m.name, m.kind, raw, envs[m.kind])
}

// Fetch implements collector.Fetcher. The list of environments is required; one
// that is down or doesn't answer is listed and skipped.
func (m *manager) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	missing, err := m.read(ctx, m, raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m.kind, err)
	}
	setMissing(raw, missing)
	return raw, nil
}

// envID is what an environment's ID may look like: it becomes a folder and part of the containers' keys.
var envID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// managerDir is where an environment's files go: "env/3/".
func managerDir(id string) string { return "env/" + id + "/" }

// envRead is one environment to read: the answers that must arrive, and those that may be missing.
type envRead struct {
	id, label string // label: "environment nas-01"
	parts     []envPart
}

type envPart struct {
	file, name string
	required   bool
	get        func(ctx context.Context) ([]byte, error)
}

// readEnv reads an environment's parts into raw, each pruned through its wire type. A required part that fails drops the
// environment and is listed; so is an optional one, which drops nothing else.
func (m *manager) readEnv(ctx context.Context, e envRead, raw collector.Raw) (missing []string, ok bool, err error) {
	dir := managerDir(e.id)
	for _, p := range e.parts {
		body, err := p.get(ctx)
		if err == nil {
			body, err = prune(m.kind, dir+p.file, body)
		}
		if err == nil {
			raw[dir+p.file] = body
			continue
		}
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if p.required {
			for f := range raw {
				if strings.HasPrefix(f, dir) {
					delete(raw, f)
				}
			}
			return []string{e.label + ": " + p.name + ": " + err.Error()}, false, nil
		}
		missing = append(missing, e.label+": "+p.name+": "+err.Error())
	}
	return missing, true, nil
}

// prune keeps only the fields Rackward reads.
func prune(kind, file string, b []byte) ([]byte, error) {
	wt := ManagerWireType(kind)(file)
	if wt == nil {
		return b, nil
	}
	if err := json.Unmarshal(b, wt); err != nil {
		return nil, fmt.Errorf("answer not understood: %w", err)
	}
	return json.Marshal(wt)
}

// ManagerWireType returns a kind's wire types by raw file (the fixture scrubber uses them too).
func ManagerWireType(kind string) func(file string) any {
	return func(file string) any {
		base := path.Base(file)
		if base == FileImagePorts {
			return &[]ImagePorts{}
		}
		switch kind {
		case KindKomodo:
			switch base {
			case FileManagerEnvs:
				return &[]KomodoServer{}
			case FileInfo:
				return &KomodoSystem{}
			case FileContainers:
				return &[]KomodoContainer{}
			case FileImages:
				return &[]KomodoImage{}
			}
		case KindArcane:
			switch base {
			case FileManagerEnvs:
				return &[]ArcaneEnv{}
			case FileInfo:
				return &Info{}
			case FileContainers:
				return &[]ArcaneContainer{}
			case FileImages:
				return &[]ArcaneImage{}
			case FileNetworks:
				return &[]ManagerNetwork{}
			}
		case KindDockhand:
			switch base {
			case FileManagerEnvs:
				return &[]DockhandEnv{}
			case FileInfo:
				return &DockhandHost{}
			case FileContainers:
				return &[]DockhandContainer{}
			case FileImages:
				return &[]DockhandImage{}
			case FileNetworks:
				return &[]ManagerNetwork{}
			}
		}
		return nil
	}
}

// ManagerNetwork is a network as Arcane and Dockhand list it.
type ManagerNetwork struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Driver string `json:"driver"`
}

// envFiles is one environment in the Engine API's shapes.
type envFiles struct {
	id, name string
	info     Info
	cts      []Container
	imgs     []Image
	nets     []Network
	unread   bool // it didn't answer: it and its containers keep their last state
	whole    bool // its list has every container there is, so one that is missing was deleted (decision 0162)
}

// wholeCount: the list is as long as the number of containers Docker itself gives. A manager may leave some out (hidden ones,
// ones its key may not see).
func wholeCount(said *int, cts int) bool { return said != nil && *said == cts }

// parseManager is every manager's parser: one host per environment that answered.
func parseManager(name, kind string, raw collector.Raw, envs func(collector.Raw) ([]envFiles, error)) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, kind)
	warnMissing(snap, raw)
	list, err := envs(raw)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b envFiles) int { return strings.Compare(a.id, b.id) })
	for _, e := range list {
		dir := managerDir(e.id)
		prefix := strings.TrimSuffix(dir, "/") + ":"
		if e.unread {
			snap.Unread = append(snap.Unread, prefix)
			continue
		}
		if e.whole {
			snap.GuestLists = append(snap.GuestLists, prefix)
		}
		conv := collector.Raw{}
		for file, v := range map[string]any{FileInfo: e.info, FileContainers: e.cts, FileImages: e.imgs, FileNetworks: e.nets} {
			b, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			conv[dir+file] = b
		}
		for _, f := range []string{FileImagePorts, FileHost} {
			if b, ok := raw[dir+f]; ok {
				conv[dir+f] = b
			}
		}
		if err := parseHost(snap, conv, dir, prefix, e.name); err != nil {
			return nil, err
		}
	}
	snap.Sort()
	return snap, nil
}

func toNetworks(in []ManagerNetwork) []Network {
	out := make([]Network, 0, len(in))
	for _, n := range in {
		out = append(out, Network(n))
	}
	return out
}

// setMode sets a container's network mode ("host", "container:<id>").
func (c *Container) setMode(mode string) {
	if mode != "" {
		c.HostConfig = &struct {
			NetworkMode string `json:"NetworkMode,omitempty"`
		}{mode}
	}
}

// setNetworks sets a container's place on its networks.
func (c *Container) setNetworks(n map[string]Endpoint) {
	if len(n) > 0 {
		c.NetworkSettings = &struct {
			Networks map[string]Endpoint `json:"Networks,omitempty"`
		}{n}
	}
}

// remoteHost is the address in an environment's URL when it says where that Docker runs: an address, or a full name. A
// single word ("periphery", "agent") is a name inside the manager's own Docker network, and loopback is the manager's own.
func remoteHost(raw string) string {
	h := raw
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		h = u.Hostname()
	}
	if a, err := netip.ParseAddr(h); err == nil {
		if a.IsLoopback() || a.IsUnspecified() {
			return ""
		}
		return h
	}
	if !strings.Contains(h, ".") || strings.ContainsAny(h, "/ ") || h == "host.docker.internal" {
		return ""
	}
	return h
}
