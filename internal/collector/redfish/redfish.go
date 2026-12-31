// Package redfish reads a server's management controller (iDRAC, iLO,
// XClarity, Supermicro, ASRock Rack, OpenBMC…) over the DMTF Redfish API for
// M21 (decision 0036): what the server draws, its temperatures, fans and
// power supplies, whether it's on, and its NICs' MACs (so it merges with the
// server other sources see).
//
// Read-only: GET with HTTP basic auth (a session would be a POST); a
// read-only account (iDRAC "Read Only", iLO "Login" only) is enough.
// IPMI over LAN isn't read (decision 0036).
package redfish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Kind is the collector type name.
const Kind = "redfish"

// FileMissing lists the parts that couldn't be read.
const FileMissing = "_missing.txt"

// File is the raw file name of a Redfish path: "/redfish/v1/Systems/1" →
// "redfish/v1/Systems/1.json".
func File(p string) string {
	p = strings.Trim(path.Clean("/"+p), "/")
	return p + ".json"
}

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Redfish {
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

const (
	callTimeout = 20 * time.Second
	maxMembers  = 16 // systems, chassis, NICs per collection
	parallel    = 4
)

// Collector reads one management controller.
type Collector struct {
	name, base string
	hc         *http.Client
}

// New builds a collector from its config entry.
func New(c config.Redfish, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("redfish: bad address %q", c.URL)
	}
	u.Path = ""
	user, pass := c.Username, c.Password
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: callTimeout,
		Auth: func(r *http.Request) {
			r.SetBasicAuth(user, pass)
			r.Header.Set("Accept", "application/json")
		}})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: u.String(), hc: hc}, nil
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

// odata is a link.
type odata struct {
	ID string `json:"@odata.id"`
}

type fetcher struct {
	c       *Collector
	ctx     context.Context
	mu      sync.Mutex
	raw     collector.Raw
	missing []string
}

// get reads a Redfish path (only under /redfish/v1) into raw and decodes it. The address is asked as the controller wrote
// it, with or without a slash at the end. Some know only one of the two and redirect the other (iLO 5: HTTP 308 without it);
// redirects aren't followed (httpx), so the other one is asked then, always on the same controller.
func (f *fetcher) get(p string, v any) error {
	slash := strings.HasSuffix(p, "/")
	p = path.Clean("/" + p)
	if !strings.HasPrefix(p, "/redfish/v1") {
		return fmt.Errorf("redfish: refusing a link outside the API: %q", p)
	}
	ctx, cancel := context.WithTimeout(f.ctx, callTimeout)
	defer cancel()
	b, err := httpx.Get(ctx, f.c.hc, f.c.base+spell(p, slash))
	if se := (*httpx.StatusError)(nil); errors.As(err, &se) && se.Code >= 300 && se.Code < 400 {
		b, err = httpx.Get(ctx, f.c.hc, f.c.base+spell(p, !slash))
	}
	if err != nil {
		return err
	}
	if !json.Valid(b) {
		return fmt.Errorf("GET %s: not JSON", p)
	}
	f.mu.Lock()
	f.raw[File(p)] = b
	f.mu.Unlock()
	if v != nil {
		return json.Unmarshal(b, v)
	}
	return nil
}

// spell is a cleaned path with or without a slash at the end.
func spell(p string, slash bool) string {
	if slash {
		return p + "/"
	}
	return p
}

func (f *fetcher) miss(what string, err error) {
	f.mu.Lock()
	f.missing = append(f.missing, fmt.Sprintf("%s: %v", what, err))
	f.mu.Unlock()
}

func (f *fetcher) members(p string) []string {
	var coll struct {
		Members []odata `json:"Members"`
	}
	if err := f.get(p, &coll); err != nil {
		f.miss(p, err)
		return nil
	}
	var out []string
	for i, m := range coll.Members {
		if i >= maxMembers {
			break
		}
		out = append(out, m.ID)
	}
	return out
}

// Fetch reads the service root, every system (with its NICs) and every
// chassis's power and thermal data. The root and the system list must
// answer; everything else only loses its part.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	f := &fetcher{c: c, ctx: ctx, raw: collector.Raw{}}
	var root struct {
		Systems odata `json:"Systems"`
		Chassis odata `json:"Chassis"`
	}
	if err := f.get("/redfish/v1", &root); err != nil {
		return nil, fmt.Errorf("redfish: %w", err)
	}
	if root.Systems.ID == "" {
		return nil, errors.New("redfish: the service lists no systems")
	}
	var coll struct {
		Members []odata `json:"Members"`
	}
	if err := f.get(root.Systems.ID, &coll); err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == 401 || se.Code == 403) {
			return nil, fmt.Errorf("redfish: the account was refused (%d): check the username and password", se.Code)
		}
		return nil, fmt.Errorf("redfish: %w", err)
	}
	var jobs []func()
	for i, m := range coll.Members {
		if i >= maxMembers {
			break
		}
		var sys System
		if err := f.get(m.ID, &sys); err != nil {
			f.miss(m.ID, err)
			continue
		}
		if sys.EthernetInterfaces.ID != "" {
			for _, n := range f.members(sys.EthernetInterfaces.ID) {
				jobs = append(jobs, func() {
					if err := f.get(n, nil); err != nil {
						f.miss(n, err)
					}
				})
			}
		}
	}
	if root.Chassis.ID != "" {
		for _, ch := range f.members(root.Chassis.ID) {
			var cd Chassis
			if err := f.get(ch, &cd); err != nil {
				f.miss(ch, err)
				continue
			}
			for _, l := range []string{cd.Power.ID, cd.Thermal.ID, cd.EnvironmentMetrics.ID} {
				if l == "" {
					continue
				}
				jobs = append(jobs, func() {
					if err := f.get(l, nil); err != nil {
						f.miss(l, err)
					}
				})
			}
		}
	}
	sem := make(chan struct{}, parallel)
	var wg safe.Group
	for _, j := range jobs {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			j()
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(f.missing) > 0 {
		sort.Strings(f.missing)
		f.raw[FileMissing] = []byte(strings.Join(f.missing, "\n") + "\n")
	}
	return f.raw, nil
}
