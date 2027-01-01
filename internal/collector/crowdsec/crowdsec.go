// Package crowdsec reads which addresses CrowdSec blocks, and why, from its
// Local API (decision 0211). A bouncer's key can only read decisions. See
// README.md.
package crowdsec

import (
	"bytes"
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
const Kind = "crowdsec"

// Raw file names.
const (
	FileDecisions = "decisions.json"
	FileLists     = "lists.json" // counts only
	FileServer    = "_server.json"
)

const (
	callTimeout = 20 * time.Second
	serverKey   = "server"
	maxLists    = 20

	// What CrowdSec decided itself, and what the user blocked. The rest are
	// lists with tens of thousands of addresses.
	ownOrigins  = "crowdsec,cscli,console,appsec,remediation_sync"
	listOrigins = "CAPI,lists,cscli-import"
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.CrowdSec {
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

// Decision is one entry of GET /v1/decisions.
type Decision struct {
	ID       int64  `json:"id"`
	Origin   string `json:"origin"`
	Type     string `json:"type"`
	Scope    string `json:"scope"`
	Value    string `json:"value" scrub:"ip"`
	Scenario string `json:"scenario" scrub:"label"`
	Duration string `json:"duration"` // what is left of it: "3h59m55s"
}

// Lists is what is kept of the blocklists: how many addresses each has.
type Lists struct {
	Total int                `json:"total"`
	From  []model.BlockCount `json:"from"`
}

// Server is where the source is read.
type Server struct {
	Host string    `json:"host" scrub:"host"`
	Read time.Time `json:"read"`
}

// WireType is the type of a raw file, for the scrubber.
func WireType(file string) any {
	switch file {
	case FileDecisions:
		return &[]Decision{}
	case FileLists:
		return &Lists{}
	case FileServer:
		return &Server{}
	}
	return nil
}

// Collector reads one CrowdSec Local API.
type Collector struct {
	name, base, host string
	hc               *http.Client
	log              *slog.Logger
	now              func() time.Time
}

// New builds a collector.
func New(c config.CrowdSec, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Timeout: callTimeout, Log: log,
		Auth: func(r *http.Request) { r.Header.Set("X-Api-Key", c.APIKey) }})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/"), host: u.Hostname(), hc: hc, log: log, now: time.Now}, nil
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
	own, err := c.decisions(ctx, ownOrigins)
	if err != nil {
		return nil, err
	}
	if err := keep(FileDecisions, own); err != nil {
		return nil, err
	}
	if collector.HealthDue(ctx, c.name) {
		// Welcome, not needed: the last count stays.
		if ds, err := c.decisions(ctx, listOrigins); err != nil {
			c.log.Debug("crowdsec blocklists not read", "collector", c.name, "err", err)
		} else if err := keep(FileLists, countLists(ds)); err != nil {
			return nil, err
		}
	}
	return raw, keep(FileServer, Server{Host: c.host, Read: c.now().UTC().Truncate(time.Second)})
}

func (c *Collector) decisions(ctx context.Context, origins string) ([]Decision, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	b, err := httpx.Get(ctx, c.hc, c.base+"/v1/decisions?origins="+url.QueryEscape(origins))
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) {
			switch se.Code {
			case http.StatusUnauthorized, http.StatusForbidden:
				return nil, errors.New("crowdsec refused the key: make one with cscli bouncers add rackward")
			case http.StatusNotFound:
				return nil, errNotCrowdSec
			}
		}
		return nil, fmt.Errorf("crowdsec: %w", err)
	}
	// Nothing blocked is "null".
	var ds []Decision
	if b = bytes.TrimSpace(b); len(b) == 0 || json.Unmarshal(b, &ds) != nil {
		return nil, errNotCrowdSec
	}
	if ds == nil {
		ds = []Decision{}
	}
	return ds, nil
}

var errNotCrowdSec = errors.New("crowdsec: this address doesn't answer as CrowdSec's Local API (/v1/decisions)")

// countLists counts the addresses of each list.
func countLists(ds []Decision) Lists {
	n := map[string]int{}
	for _, d := range ds {
		if d.Origin == "CAPI" {
			n[d.Origin]++ // by scenario it would be dozens of rows
		} else {
			n[cmp.Or(d.Scenario, d.Origin)]++
		}
	}
	return Lists{Total: len(ds), From: top(n, maxLists)}
}

func top(n map[string]int, limit int) []model.BlockCount {
	out := make([]model.BlockCount, 0, len(n))
	for k, v := range n {
		out = append(out, model.BlockCount{Scenario: k, Count: v})
	}
	slices.SortFunc(out, func(a, b model.BlockCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Scenario, b.Scenario))
	})
	return out[:min(len(out), limit)]
}

func read[T any](raw collector.Raw, file string) (v T, ok bool, err error) {
	b, ok := raw[file]
	if !ok {
		return v, false, nil
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, false, fmt.Errorf("crowdsec: %s: %w", file, err)
	}
	return v, true, nil
}

// Parse turns the raw answers into a snapshot.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	ds, ok, err := read[[]Decision](raw, FileDecisions)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("crowdsec: %s missing", FileDecisions)
	}
	srv, _, err := read[Server](raw, FileServer)
	if err != nil {
		return nil, err
	}
	lists, haveLists, err := read[Lists](raw, FileLists)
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

	b := model.Blocker{DeviceKey: serverKey, Kind: Kind, Source: name, Read: srv.Read, Blocked: []model.Blocked{}}
	at := map[string]int{}
	for _, d := range ds {
		left, err := time.ParseDuration(d.Duration)
		if err != nil || left <= 0 {
			continue // over
		}
		x := model.Blocked{ID: d.ID, Scope: strings.ToLower(d.Scope), Value: d.Value, Type: d.Type, Scenario: d.Scenario,
			ByHand: d.Origin == "cscli" || d.Origin == "console", Until: srv.Read.Add(left).Truncate(time.Minute)}
		if x.ByHand {
			x.Scenario = "" // whatever was typed as the reason: it can name anybody
		}
		// Two scenarios can block one address: the longer block counts.
		k := x.Scope + "|" + x.Value
		if i, dup := at[k]; dup {
			if x.Until.After(b.Blocked[i].Until) {
				b.Blocked[i] = x
			}
			continue
		}
		at[k] = len(b.Blocked)
		b.Blocked = append(b.Blocked, x)
	}
	causes := map[string]int{}
	for i := range b.Blocked {
		if x := &b.Blocked[i]; x.ByHand {
			causes[""]++
		} else {
			causes[x.Scenario]++
		}
	}
	b.Total, b.Causes = len(b.Blocked), top(causes, maxLists)
	slices.SortFunc(b.Blocked, func(x, y model.Blocked) int {
		if px, py := x.Private(), y.Private(); px != py {
			if px {
				return -1
			}
			return 1
		}
		return cmp.Compare(y.ID, x.ID)
	})
	b.Blocked = b.Blocked[:min(len(b.Blocked), model.MaxBlocked)]
	if haveLists {
		b.Lists = &model.BlockLists{Read: srv.Read, Total: lists.Total, From: lists.From}
	}
	snap.Blockers = []model.Blocker{b}
	return snap, nil
}
