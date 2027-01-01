// Package truenas reads a TrueNAS host (25.04+) over its JSON-RPC 2.0
// WebSocket API with a read-only API key (decision 0005, 0016): the system,
// its NICs and its apps every run; pools, the boot pool, disks, temperatures and disk
// alerts when health is due (collector.HealthDue). Only read methods are
// sent (rpc.go allow-list).
package truenas

import (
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
const Kind = "truenas"

// Raw file names: the result payload of one call each.
const (
	FileVersions   = "api/versions.json"
	FileAPI        = "_api.txt" // the API version used (fixtures are tagged with it)
	FileSystemInfo = "system.info.json"
	FileInterfaces = "interface.query.json"
	FilePools      = "pool.query.json"
	FileBootPool   = "boot.get_state.json"
	FileDisks      = "disk.query.json"
	FileTemps      = "disk.temperatures.json"
	FileAlerts     = "alert.list.json"
)

// knownAPIs are the JSON-RPC API versions whose shapes the parser was checked
// against, newest first. The newest one the server serves is used (pinned, so
// a TrueNAS upgrade can't change a response shape under us: decision 0005).
var knownAPIs = []string{"v25.10.5", "v25.10.2", "v25.10.1", "v25.10.0", "v25.04.2", "v25.04.1", "v25.04.0"}

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.TrueNAS {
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

// Collector reads one TrueNAS host.
type Collector struct {
	name, key string
	base      *url.URL
	hc        *http.Client
	opts      httpx.Options
	log       *slog.Logger

	mu      sync.Mutex
	checked bool // the key's roles were checked (once per collector)
}

// New builds a collector from its config entry.
func New(c config.TrueNAS, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host, got %q", c.URL)
	}
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 15 * time.Second}
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, key: c.APIKey, base: u, hc: hc, opts: o, log: log}, nil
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

// Parse is the registered parser (probe -replay, tests): the management IP
// comes from the recorded system's addresses only.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) { return parse(name, raw, "") }

// apiVersion picks the newest known API version the server lists, else the
// newest it lists (logged: shapes not checked), else "current".
func (c *Collector) apiVersion(ctx context.Context, raw collector.Raw) string {
	b, err := httpx.Get(ctx, c.hc, c.base.String()+"/api/versions")
	if err != nil {
		c.log.Warn("truenas: API versions not listed; using /api/current", "collector", c.name, "err", err)
		return "current"
	}
	raw[FileVersions] = b
	var vs Versions
	if json.Unmarshal(b, &vs) != nil || len(vs) == 0 {
		c.log.Warn("truenas: API versions not understood; using /api/current", "collector", c.name)
		return "current"
	}
	for _, k := range knownAPIs {
		if slices.Contains(vs, k) {
			return k
		}
	}
	newest := vs[len(vs)-1]
	c.log.Warn("truenas: no known API version served; responses may differ", "collector", c.name,
		"using", newest, "known", knownAPIs[0])
	return newest
}

// Fetch logs in with the API key and reads every file (health only when due).
// A release can break an older API version it still serves (25.10.8 fails
// interface.query on v25.10.0–.3): when the server refuses a read on the pinned
// version, the newest it lists is tried instead.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	ver := c.apiVersion(ctx, raw)
	out, err := c.fetch(ctx, raw, ver)
	var refused *rpcError
	var served Versions
	if !errors.As(err, &refused) || json.Unmarshal(raw[FileVersions], &served) != nil || len(served) == 0 {
		return out, err
	}
	newest := served[len(served)-1]
	if newest == ver {
		return out, err
	}
	c.log.Warn("truenas: a read failed on the pinned API version; using the newest served (shapes may differ)",
		"collector", c.name, "pinned", ver, "using", newest, "err", err)
	return c.fetch(ctx, collector.Raw{FileVersions: raw[FileVersions]}, newest)
}

// fetch reads every file over one API version.
func (c *Collector) fetch(ctx context.Context, raw collector.Raw, ver string) (collector.Raw, error) {
	raw[FileAPI] = []byte(ver + "\n")
	tlsCfg, err := httpx.TLSConfig(c.opts)
	if err != nil {
		return nil, err
	}
	ws := *c.base
	ws.Scheme = map[string]string{"https": "wss", "http": "ws"}[c.base.Scheme]
	ws.Path = "/api/" + ver
	conn, err := dial(ctx, ws.String(), tlsCfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	ok, err := conn.Call(ctx, "auth.login_with_api_key", c.key)
	if err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	if string(ok) != "true" {
		return nil, fmt.Errorf("login: API key refused (check it, and that its user is enabled)")
	}
	c.checkRoles(ctx, conn)

	calls := []struct {
		file, method string
		params       []any
	}{
		{FileSystemInfo, "system.info", nil},
		{FileInterfaces, "interface.query", nil},
	}
	// Apps: a NAS or key that can't list them still gives everything else.
	if b, err := conn.Call(ctx, "app.query", appsQuery...); err == nil {
		raw[FileApps] = b
		if emptyList(b) && c.appServiceRuns(ctx, conn) {
			raw[fileAppsNone] = []byte("the app service runs, with no apps\n")
		}
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	} else {
		c.log.Warn("truenas: apps not read", "collector", c.name, "err", err)
		raw["_apps_missing.txt"] = []byte("app.query: " + err.Error() + "\n")
	}
	health := collector.HealthDue(ctx, c.name)
	if health {
		calls = append(calls, []struct {
			file, method string
			params       []any
		}{
			{FilePools, "pool.query", nil},
			{FileBootPool, "boot.get_state", nil},
			{FileDisks, "disk.query", nil},
			{FileTemps, "disk.temperatures", nil},
			{FileAlerts, "alert.list", nil},
		}...)
	}
	for _, x := range calls {
		b, err := conn.Call(ctx, x.method, x.params...)
		if err != nil {
			if x.file == FileSystemInfo || x.file == FileInterfaces || ctx.Err() != nil {
				return nil, err
			}
			// A health call that fails: no health this time (stored health stays).
			c.log.Warn("truenas: health not read", "collector", c.name, "method", x.method, "err", err)
			for _, f := range []string{FilePools, FileBootPool, FileDisks, FileTemps, FileAlerts} {
				delete(raw, f)
			}
			raw["_health_missing.txt"] = []byte(x.method + ": " + err.Error() + "\n")
			break
		}
		raw[x.file] = b
	}
	if health {
		c.fetchDatasets(ctx, conn, raw)
		c.fetchBackups(ctx, conn, raw)
		// Updates (M19): the NAS's own last update check; reading it starts none.
		if b, err := conn.Call(ctx, "update.status"); err == nil {
			raw[FileUpdate] = b
		} else {
			c.log.Warn("truenas: updates not read", "collector", c.name, "err", err)
		}
	}
	return raw, nil
}

// fetchDatasets reads the datasets with their sizes (decision 0046); backups
// use their names too.
func (c *Collector) fetchDatasets(ctx context.Context, conn *rpcConn, raw collector.Raw) {
	b, err := conn.Call(ctx, "pool.dataset.query", datasetQuery...)
	if err != nil {
		c.log.Warn("truenas: datasets not read", "collector", c.name, "err", err)
		raw["_storage_missing.txt"] = []byte("pool.dataset.query: " + err.Error() + "\n")
		return
	}
	raw[FileDatasets] = b
}

// fetchBackups reads the backup tasks (M18). All or nothing: a part missing
// would show datasets as unprotected that aren't.
func (c *Collector) fetchBackups(ctx context.Context, conn *rpcConn, raw collector.Raw) {
	files := []string{FileReplication, FileCloudSync, FileRsync, FileSnapTasks}
	for _, x := range []struct {
		file, method string
		params       []any
	}{
		{FileReplication, "replication.query", nil},
		{FileCloudSync, "cloudsync.query", nil},
		{FileRsync, "rsynctask.query", nil},
		{FileSnapTasks, "pool.snapshottask.query", nil},
	} {
		b, err := conn.Call(ctx, x.method, x.params...)
		if err != nil {
			c.log.Warn("truenas: backups not read", "collector", c.name, "method", x.method, "err", err)
			for _, f := range files {
				delete(raw, f)
			}
			raw["_backup_missing.txt"] = []byte(x.method + ": " + err.Error() + "\n")
			return
		}
		raw[x.file] = b
	}
}

// appServiceRuns: TrueNAS answers app.query with an empty list both when no
// app is installed and when its app service (Docker) isn't running. Docker
// always has networks of its own, so a list of those means it answered.
func (c *Collector) appServiceRuns(ctx context.Context, conn *rpcConn) bool {
	b, err := conn.Call(ctx, "docker.network.query", []any{}, map[string]any{"select": []string{"name"}})
	if err != nil {
		c.log.Debug("truenas: app service not checked", "collector", c.name, "err", err)
		return false
	}
	var networks []json.RawMessage
	return json.Unmarshal(b, &networks) == nil && len(networks) > 0
}

// checkRoles warns (once) when the key's user can do more than read
// (decision 0005). Rackward still only sends reads.
func (c *Collector) checkRoles(ctx context.Context, conn *rpcConn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checked {
		return
	}
	b, err := conn.Call(ctx, "auth.me")
	if err != nil {
		c.log.Warn("truenas: roles not checked", "collector", c.name, "err", err)
		return
	}
	c.checked = true
	if extra := writeRoles(b); len(extra) > 0 {
		c.log.Warn("truenas: the API key's user has more than read access; use a Read-only Administrator",
			"collector", c.name, "roles", extra)
	}
}

// writeRoles lists the roles in an auth.me result that aren't read-only.
func writeRoles(me []byte) []string {
	var x struct {
		Privilege struct {
			Roles json.RawMessage `json:"roles"`
		} `json:"privilege"`
	}
	if json.Unmarshal(me, &x) != nil {
		return nil
	}
	var roles []string
	if json.Unmarshal(x.Privilege.Roles, &roles) != nil {
		var set struct {
			Set []string `json:"$set"`
		}
		_ = json.Unmarshal(x.Privilege.Roles, &set)
		roles = set.Set
	}
	var out []string
	for _, r := range roles {
		if !strings.HasSuffix(r, "_READ") && r != "READONLY_ADMIN" {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out
}
