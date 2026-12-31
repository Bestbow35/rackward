// Package unraid reads an Unraid server over its GraphQL API (built into
// Unraid 7.2+, or the Unraid Connect plugin) with a Viewer API key (M12,
// decision 0026): the system, its NICs, Docker containers and VMs every run;
// the array, disks, shares and parity history when health is due
// (collector.HealthDue). Only the fixed read queries below are sent.
package unraid

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "unraid"

// Raw file names: one GraphQL answer each.
const (
	FileInfo    = "info.json"
	FileNetwork = "network.json"
	FileDocker  = "docker.json"
	FileVMs     = "vms.json"
	FileArray   = "array.json"
	FileDisks   = "disks.json"
	FileShares  = "shares.json"
	FileParity  = "parity.json"
	FileMissing = "_missing.txt" // sections that weren't read, one per line
)

// section is one query; alternatives are tried in order (an older API
// rejects a field a newer one has, and GraphQL refuses the whole document).
type section struct {
	file     string
	health   bool // only when health is due
	required bool // the collection fails without it
	queries  []string
}

// sections are the only documents ever sent: queries, no mutations
// (TestQueriesAreReadOnly).
var sections = []section{
	{file: FileInfo, required: true, queries: []string{
		`query { info { os { hostname release } system { manufacturer model serial } versions { core { unraid } } } }`,
		`query { info { os { hostname release } system { manufacturer model serial } } }`,
	}},
	{file: FileNetwork, queries: []string{
		`query { info { networkInterfaces { name macAddress operstate speed virtual ipAddress netmask } } }`,
	}},
	{file: FileDocker, queries: []string{
		`query { docker { containers { id names image state status autoStart ports { ip privatePort publicPort type } networkSettings hostConfig { networkMode } webUiUrl } } }`,
		`query { docker { containers { id names image state status autoStart ports { ip privatePort publicPort type } networkSettings } } }`,
	}},
	{file: FileVMs, queries: []string{
		`query { vms { domains { id name state } } }`,
	}},
	{file: FileArray, health: true, queries: []string{
		`query { array { state capacity { kilobytes { free used total } } boot { device }` +
			` parities { name device size status temp numErrors type isSpinning }` +
			` disks { name device size status temp numErrors fsSize fsUsed fsType type isSpinning }` +
			` caches { name device size status temp numErrors fsSize fsUsed fsType type isSpinning } } }`,
	}},
	{file: FileDisks, health: true, queries: []string{
		`query { disks { device name vendor size serialNum interfaceType smartStatus temperature } }`,
	}},
	{file: FileShares, health: true, queries: []string{
		`query { shares { name free used cache } }`,
	}},
	{file: FileParity, health: true, queries: []string{
		`query { parityHistory { date duration status errors } }`,
	}},
}

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Unraid {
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

// Collector reads one Unraid server.
type Collector struct {
	name string
	base *url.URL
	hc   *http.Client
	log  *slog.Logger

	mu      sync.Mutex
	checked bool // the key's roles were checked (once per collector)
}

// meQuery asks which roles the key has (checked once: a warning if it can do more than read).
const meQuery = `query { me { name roles } }`

// New builds a collector from its config entry.
func New(c config.Unraid, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host, got %q", c.URL)
	}
	key := c.APIKey
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 15 * time.Second, AllowWrite: []string{"POST /graphql"},
		Auth: func(r *http.Request) { r.Header.Set("x-api-key", key) }})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: u, hc: hc, log: log}, nil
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
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return parse(c.name, raw, c.base.Hostname())
}

// Parse is the registered parser (probe -replay, tests).
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) { return parse(name, raw, "") }

// Fetch sends each section's query (health ones only when due). A section
// the key can't read, or this API version doesn't have, goes in
// _missing.txt; only the system info is required.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	health := collector.HealthDue(ctx, c.name)
	var missing []string
	defer c.checkRoles(ctx)
	for _, s := range sections {
		if s.health && !health {
			continue
		}
		var last error
		for _, q := range s.queries {
			body, err := c.query(ctx, q)
			if err == nil {
				raw[s.file] = body
				last = nil
				break
			}
			last = err
			if ctx.Err() != nil || !errors.Is(err, errRejected) {
				break // not a schema mismatch: the alternatives would fail the same way
			}
		}
		if last == nil {
			continue
		}
		if s.required {
			return nil, fmt.Errorf("unraid: %w", last)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		missing = append(missing, strings.TrimSuffix(s.file, ".json")+": "+last.Error())
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	if health && raw[FileArray] == nil {
		// No array, no health this time: what's stored stays.
		for _, f := range []string{FileDisks, FileShares, FileParity} {
			delete(raw, f)
		}
	}
	return raw, nil
}

// checkRoles warns (once) when the API key can do more than read. Rackward
// still only sends the queries above.
func (c *Collector) checkRoles(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checked || ctx.Err() != nil {
		return
	}
	body, err := c.query(ctx, meQuery)
	if err != nil {
		c.log.Debug("unraid: roles not checked", "collector", c.name, "err", err)
		return
	}
	c.checked = true
	if extra := writeRoles(body); len(extra) > 0 {
		c.log.Warn("unraid: the API key can do more than read; give it only the Viewer role",
			"collector", c.name, "roles", extra)
	}
}

// writeRoles lists the roles in a `me` answer that aren't read-only.
func writeRoles(b []byte) []string {
	var r Response[struct {
		Me struct {
			Roles []string `json:"roles"`
		} `json:"me"`
	}]
	if json.Unmarshal(b, &r) != nil || r.Data == nil {
		return nil
	}
	var out []string
	for _, x := range r.Data.Me.Roles {
		if x != "VIEWER" && x != "GUEST" {
			out = append(out, x)
		}
	}
	slices.Sort(out)
	return out
}

// errRejected: the server answered with errors and no data.
var errRejected = errors.New("query rejected")

// query POSTs one read query. An answer with data is kept even when it also
// has errors (a part of it the key can't read is null).
func (c *Collector) query(ctx context.Context, q string) ([]byte, error) {
	if !readOnly(q) {
		return nil, fmt.Errorf("refusing to send a non-query document")
	}
	payload, _ := json.Marshal(map[string]string{"query": q})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	body, _, err := httpx.Do(c.hc, req)
	if err != nil {
		var se *httpx.StatusError
		switch {
		case errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden):
			return nil, fmt.Errorf("%w (check the API key, and that it has the Viewer role)", err)
		case errors.As(err, &se) && se.Code == http.StatusBadRequest:
			// GraphQL validation failed (a field this API version doesn't have).
			return nil, fmt.Errorf("%w: HTTP 400 %s", errRejected, firstError([]byte(se.Body)))
		}
		return nil, err
	}
	var r Response[json.RawMessage]
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("POST /graphql: not a GraphQL answer: %w", err)
	}
	if r.Data == nil || string(*r.Data) == "null" {
		msg := "no data"
		if len(r.Errors) > 0 {
			msg = r.Errors[0].Message
		}
		if authError(msg) {
			return nil, fmt.Errorf("%s (check the API key, and that it has the Viewer role)", msg)
		}
		return nil, fmt.Errorf("%w: %s", errRejected, msg)
	}
	return body, nil
}

// firstError is the first error message of a (maybe cut) GraphQL answer.
func firstError(b []byte) string {
	var r Response[json.RawMessage]
	if json.Unmarshal(b, &r) == nil && len(r.Errors) > 0 {
		return r.Errors[0].Message
	}
	const key = `"message":"`
	if i := bytes.Index(b, []byte(key)); i >= 0 {
		rest := b[i+len(key):]
		if j := bytes.IndexByte(rest, '"'); j >= 0 {
			return string(rest[:j])
		}
		return string(rest)
	}
	return ""
}

func authError(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "unauthenticated") || strings.Contains(m, "unauthorized") ||
		strings.Contains(m, "forbidden") || strings.Contains(m, "api key")
}

// readOnly: the document is a query (no mutation, no subscription).
func readOnly(q string) bool {
	q = strings.TrimSpace(q)
	return strings.HasPrefix(q, "query ") && !strings.Contains(q, "mutation") && !strings.Contains(q, "subscription")
}
