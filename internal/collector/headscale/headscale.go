// Package headscale reads the machines of a Headscale server (decision 0178).
// Headscale's API keys can't be limited, so all that keeps this read-only is
// that nothing but GET is sent (httpx refuses the rest). See README.md.
package headscale

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "headscale"

// Raw file names.
const (
	FileNodes   = "nodes.json"
	FileKeys    = "apikeys.json" // only the key Rackward uses
	FileVersion = "version.json"
	FileServer  = "_server.json"
)

const (
	callTimeout = 20 * time.Second
	serverKey   = "server"
	// staleKey: a machine whose key ran out this long ago isn't used any more;
	// telling it for ever helps nobody.
	staleKey = 30 * 24 * time.Hour
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Headscale {
			if !c.Enabled {
				continue
			}
			x, err := New(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

// Nodes is GET /api/v1/node. Keys, and the pre-auth key a node signed in
// with, are left out: Fetch keeps only what is named here.
type Nodes struct {
	Nodes []Node `json:"nodes"`
}

// Node is one machine.
type Node struct {
	ID        string   `json:"id"`
	Name      string   `json:"name" scrub:"host"`      // what it calls itself
	GivenName string   `json:"givenName" scrub:"host"` // its name in the network
	Addresses []string `json:"ipAddresses" scrub:"ip"`
	User      struct {
		Name string `json:"name" scrub:"label"`
	} `json:"user"`
	Online     bool    `json:"online"`
	LastSeen   *string `json:"lastSeen"`
	Expiry     *string `json:"expiry"`
	PreAuthKey *struct {
		Ephemeral bool `json:"ephemeral"`
	} `json:"preAuthKey"`
	Tags []string `json:"tags" scrub:"label"`
	// Since 0.26; before that they were a list of their own.
	Approved  *[]string `json:"approvedRoutes,omitempty" scrub:"ip"`
	Available []string  `json:"availableRoutes" scrub:"ip"`
}

// Keys is GET /api/v1/apikey.
type Keys struct {
	Keys []Key `json:"apiKeys"`
}

// Key is an API key: its first characters and when it ends.
type Key struct {
	Prefix     string  `json:"prefix" scrub:"label"`
	Expiration *string `json:"expiration"`
}

// Version is GET /version.
type Version struct {
	Version string `json:"version"`
}

// Server is where the source is read.
type Server struct {
	Host string    `json:"host" scrub:"host"`
	Read time.Time `json:"read"`
}

// WireType is the type of a raw file, for the scrubber.
func WireType(file string) any {
	switch file {
	case FileNodes:
		return &Nodes{}
	case FileKeys:
		return &Keys{}
	case FileVersion:
		return &Version{}
	case FileServer:
		return &Server{}
	}
	return nil
}

// Collector reads one Headscale server.
type Collector struct {
	name, base, host, key string
	hc                    *http.Client
	now                   func() time.Time
}

// New builds a collector.
func New(c config.Headscale, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Timeout: callTimeout, Log: log,
		Auth: func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+c.APIKey) }})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/"), host: u.Hostname(), key: c.APIKey, hc: hc, now: time.Now}, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) { return Parse(c.name, raw) }

// Fetch implements collector.Fetcher.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	keep := func(file string, v any) error {
		b, err := json.MarshalIndent(v, "", " ")
		raw[file] = b
		return err
	}
	b, err := c.get(ctx, "/api/v1/node")
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			return nil, errors.New("headscale refused the API key: it is wrong, or it has expired (headscale apikeys list)")
		}
		return nil, fmt.Errorf("headscale: %w", err)
	}
	var in struct {
		Nodes *[]Node `json:"nodes"`
	}
	if json.Unmarshal(b, &in) != nil || in.Nodes == nil {
		return nil, errors.New("headscale: this address doesn't answer as a Headscale server (/api/v1/node)")
	}
	if err := keep(FileNodes, Nodes{Nodes: *in.Nodes}); err != nil {
		return nil, err
	}
	// The rest is welcome, not needed: older versions don't have all of it.
	if b, err := c.get(ctx, "/api/v1/apikey"); err == nil {
		var ks Keys
		if json.Unmarshal(b, &ks) == nil {
			ks.Keys = slices.DeleteFunc(ks.Keys, func(k Key) bool { return !k.is(c.key) })
			if err := keep(FileKeys, ks); err != nil {
				return nil, err
			}
		}
	}
	if b, err := c.get(ctx, "/version"); err == nil {
		var v Version
		if json.Unmarshal(b, &v) == nil && v.Version != "" {
			if err := keep(FileVersion, v); err != nil {
				return nil, err
			}
		}
	}
	return raw, keep(FileServer, Server{Host: c.host, Read: c.now().UTC().Truncate(time.Second)})
}

func (c *Collector) get(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return httpx.Get(ctx, c.hc, c.base+path)
}

// is says whether the list's entry is this key. The list shows a key's start,
// with stars for the rest in newer versions; the key itself starts with it,
// after "hskey-api-" in newer versions.
func (k Key) is(key string) bool {
	p := strings.TrimRight(k.Prefix, "*")
	p = strings.TrimPrefix(strings.TrimSuffix(p, "-"), "hskey-api-")
	return len(p) >= 6 && strings.HasPrefix(strings.TrimPrefix(key, "hskey-api-"), p)
}

func read[T any](raw collector.Raw, file string) (v T, ok bool, err error) {
	b, ok := raw[file]
	if !ok {
		return v, false, nil
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, false, fmt.Errorf("headscale: %s: %w", file, err)
	}
	return v, true, nil
}

// Parse turns the raw answers into a snapshot: the server, its network, and
// when each machine's key ends.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	nodes, ok, err := read[Nodes](raw, FileNodes)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("headscale: %s missing", FileNodes)
	}
	srv, _, err := read[Server](raw, FileServer)
	if err != nil {
		return nil, err
	}
	ver, _, err := read[Version](raw, FileVersion)
	if err != nil {
		return nil, err
	}
	keys, haveKeys, err := read[Keys](raw, FileKeys)
	if err != nil {
		return nil, err
	}

	snap := collector.NewSnapshot(name, Kind)
	d := model.Device{Key: serverKey, Kind: model.KindOther, Name: name, Observed: true, Status: model.StatusUp, Source: Kind}
	if ip, err := netip.ParseAddr(srv.Host); err == nil {
		d.MgmtIP = ip.String()
	} else {
		d.Hostname = srv.Host
	}
	snap.Devices = append(snap.Devices, d)

	pn := model.PrivateNet{DeviceKey: serverKey, Kind: Kind, Source: name, Version: strings.TrimPrefix(ver.Version, "v"), Machines: []model.NetMachine{}}
	oldRoutes := false
	for _, n := range nodes.Nodes {
		m := model.NetMachine{ID: n.ID, Name: cmp.Or(n.GivenName, n.Name, "machine "+n.ID), Hostname: n.Name, Owner: n.User.Name, Tags: n.Tags,
			Addresses: []string{}, Online: n.Online, LastSeen: when(n.LastSeen), KeyExpires: when(n.Expiry),
			Ephemeral: n.PreAuthKey != nil && n.PreAuthKey.Ephemeral}
		for _, a := range n.Addresses {
			if ip, err := netip.ParseAddr(a); err == nil {
				m.Addresses = append(m.Addresses, ip.String())
			}
		}
		if n.Approved == nil {
			oldRoutes = true
		} else {
			m.Routes, m.ExitNode = model.SplitRoutes(*n.Approved)
			var offered []string
			offered, m.ExitWaiting = model.SplitRoutes(n.Available)
			// Approved ahead of time, and not offered (yet): leads nowhere.
			m.Routes = slices.DeleteFunc(m.Routes, func(r string) bool { return !slices.Contains(offered, r) })
			m.ExitNode, m.ExitWaiting = m.ExitNode && m.ExitWaiting, m.ExitWaiting && !m.ExitNode
			for _, r := range offered {
				if !slices.Contains(m.Routes, r) {
					m.Waiting = append(m.Waiting, r)
				}
			}
		}
		pn.Machines = append(pn.Machines, m)
	}
	if oldRoutes {
		pn.Missing = append(pn.Missing, "routes: this Headscale is older than 0.26")
	}
	slices.SortFunc(pn.Machines, func(a, b model.NetMachine) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	snap.PrivateNets = []model.PrivateNet{pn}

	snap.HealthRead = []string{serverKey}
	key := func(what string, ends *time.Time) {
		if ends != nil && srv.Read.Sub(*ends) <= staleKey {
			snap.Health = append(snap.Health, model.Health{DeviceKey: serverKey, Kind: model.HealthVPNKey, Name: what, Status: model.HealthOK,
				NotAfter: ends, Source: Kind})
		}
	}
	for i := range pn.Machines {
		if m := &pn.Machines[i]; !m.Ephemeral {
			key(m.Name, m.KeyExpires)
		}
	}
	if haveKeys && len(keys.Keys) == 1 {
		key(model.VPNKeyOwn, when(keys.Keys[0].Expiration))
	}
	return snap, nil
}

// when reads a time; the year 1, and 1970, are how older versions say "never".
func when(s *string) *time.Time {
	if s == nil {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, *s)
	if err != nil || t.Year() <= 1970 {
		return nil
	}
	t = t.UTC().Truncate(time.Second)
	return &t
}
