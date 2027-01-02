// Package synology reads a Synology NAS (DSM 7) over its Web API with a user
// of its own (M12, decision 0026): the system, its NICs, packages, Container
// Manager containers and Virtual Machine Manager guests every run; disks,
// storage pools, volumes and Hyper Backup tasks when health is due
// (collector.HealthDue). Each attempt logs in (the only POST), makes the
// allow-listed reads below and logs out.
package synology

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "synology"

// Raw file names: one answer each.
const (
	FileAPIs          = "apis.json"
	FileInfo          = "dsm-info.json"
	FileNetwork       = "network.json"
	FileSystemNetwork = "system-network.json"
	FileBonds         = "bonds.json"
	FilePackages      = "packages.json"
	FileContainers    = "containers.json"
	FileVMs           = "vms.json"
	FileStorage       = "storage.json"
	FileShares        = "shares.json"
	// FileSharesFailed marks a shared folder read that may work next time.
	FileSharesFailed = "_shares_failed.txt"
	FileBackups      = "backup-tasks.json"
	FileMissing      = "_missing.txt" // parts that weren't read, one per line
)

// BackupStatusFile is one Hyper Backup task's status.
func BackupStatusFile(id int) string { return fmt.Sprintf("backup-status-%d.json", id) }

const (
	apiAuth = "SYNO.API.Auth"
	apiInfo = "SYNO.API.Info"
)

// read is one allow-listed read: an API, its method and the newest version
// whose answers the parser knows.
type read struct {
	file, api, method string
	version           int
	params            url.Values
	health            bool
	required          bool
	optional          bool // skipped silently when the NAS doesn't list this API
	extra             bool // a health read that nothing else depends on: its failure keeps the rest
}

var reads = []read{
	{file: FileInfo, api: "SYNO.DSM.Info", method: "getinfo", version: 2, required: true},
	{file: FileNetwork, api: "SYNO.DSM.Network", method: "list", version: 2},
	{file: FileSystemNetwork, api: "SYNO.Core.System", method: "info", version: 1, optional: true,
		params: url.Values{"type": {`"network"`}}},
	{file: FileBonds, api: "SYNO.Core.Network.Bond", method: "list", version: 1, optional: true},
	{file: FilePackages, api: "SYNO.Core.Package", method: "list", version: 2,
		params: url.Values{"additional": {`["install_type","status"]`}}},
	{file: FileContainers, api: "SYNO.Docker.Container", method: "list", version: 1, optional: true,
		params: url.Values{"limit": {"-1"}, "offset": {"0"}, "type": {"all"}}},
	{file: FileVMs, api: "SYNO.Virtualization.Guest", method: "list", version: 1, optional: true},
	{file: FileStorage, api: "SYNO.Storage.CGI.Storage", method: "load_info", version: 1, health: true},
	// Shared folders with how much each uses (decision 0046; btrfs reports it).
	{file: FileShares, api: "SYNO.Core.Share", method: "list", version: 1, health: true, extra: true,
		params: url.Values{"additional": {`["share_quota"]`}}},
	{file: FileBackups, api: "SYNO.Backup.Task", method: "list", version: 1, health: true, optional: true},
}

// backupStatus is the per-task read (SYNO.Backup.Task status).
var backupStatus = read{api: "SYNO.Backup.Task", method: "status", version: 1, health: true, optional: true,
	params: url.Values{"blOnline": {"false"},
		"additional": {`["last_bkp_time","next_bkp_time","last_bkp_result","is_modified","last_bkp_progress"]`}}}

// maxBackupTasks caps the per-task reads.
const maxBackupTasks = 50

// allowed is every (api, method) this collector sends: reads only, plus the
// session's own login and logout (TestOnlyReads).
func allowed(api, method string) bool {
	if api == apiAuth {
		return method == "login" || method == "logout"
	}
	if api == apiInfo {
		return method == "query"
	}
	if api == backupStatus.api && method == backupStatus.method {
		return true
	}
	return slices.ContainsFunc(reads, func(r read) bool { return r.api == api && r.method == method })
}

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Synology {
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

// Collector reads one Synology NAS.
type Collector struct {
	name, user, password string
	base                 *url.URL
	hc                   *http.Client
	log                  *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.Synology, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port], got %q", c.URL)
	}
	// The login is the only POST (credentials in the body, not the URL).
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 20 * time.Second, AllowWrite: []string{"POST /webapi/entry.cgi", "POST /webapi/auth.cgi"}})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, user: c.Username, password: c.Password, base: u, hc: hc, log: log}, nil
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

// apiError is a {"success": false} answer.
type apiError struct {
	api  string
	code int
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s: DSM error %d (%s)", e.api, e.code, codeText(e.code))
}

func codeText(code int) string {
	switch code {
	case 102:
		return "API not on this NAS"
	case 103, 104:
		return "method or version not supported"
	case 105, 160:
		return "this user isn't allowed to read it"
	case 106, 107, 119:
		return "session expired"
	case 150:
		return "the NAS refuses this address"
	}
	return "see Synology's API error codes"
}

// permanent: an answer that will be the same next time (no permission, not installed).
func permanent(err error) bool {
	var e *apiError
	return errors.As(err, &e) && (e.code == 102 || e.code == 103 || e.code == 104 || e.code == 105 || e.code == 160)
}

func denied(err error) bool {
	var e *apiError
	return errors.As(err, &e) && (e.code == 105 || e.code == 160)
}

// DSM can reject a newly issued SID on the very first read. Only a read
// returning 119 warrants a second session, never a failed login.
func rejectedSID(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.code == 119 && ae.api != apiAuth
}

// Fetch reuses only unauthenticated API discovery across attempts.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	discovery := collector.Raw{}
	apis := c.apiInfo(ctx, discovery)
	health := collector.HealthDue(ctx, c.name)
	raw, err := c.fetchSession(ctx, apis, maps.Clone(discovery), health)
	if ctx.Err() == nil && rejectedSID(err) {
		return c.fetchSession(ctx, apis, discovery, health)
	}
	return raw, err
}

func (c *Collector) fetchSession(ctx context.Context, apis APIInfo, raw collector.Raw, health bool) (collector.Raw, error) {
	sid, err := c.login(ctx, apis)
	if err != nil {
		return nil, err
	}
	defer c.logout(ctx, apis, sid)

	var missing []string
	healthFailed := false // a health read failed for now (not for good): no health this time
	for _, r := range reads {
		if r.health && !health {
			continue
		}
		if _, listed := apis[r.api]; !listed && r.optional {
			continue // not advertised
		}
		if r.file == FileSystemNetwork || r.file == FileBonds {
			// Only try these optional reads when explicitly advertised, never
			// from apiInfo's defaults. Parse reports any malformed first reply.
			n, _ := decode[Network](raw, FileNetwork)
			if raw[FileAPIs] == nil || !n.needsSystemView() || (r.file == FileBonds && !n.hasBond()) {
				continue
			}
		}
		body, err := c.get(ctx, apis, sid, r, nil)
		if err != nil {
			if r.required || ctx.Err() != nil {
				return nil, fmt.Errorf("synology: %w", err)
			}
			var ae *apiError
			if errors.As(err, &ae) && (ae.code == 106 || ae.code == 107 || ae.code == 119) {
				return nil, fmt.Errorf("synology: %w", err)
			}
			missing = append(missing, missingLine(r, err))
			if r.health && !permanent(err) {
				if r.extra {
					raw[FileSharesFailed] = []byte(err.Error() + "\n")
				} else {
					healthFailed = true
				}
			}
			continue
		}
		raw[r.file] = body
	}
	if b, ok := raw[FileBackups]; ok {
		var env Envelope[BackupTasks]
		if json.Unmarshal(b, &env) == nil && env.Data != nil {
			tasks := append(env.Data.TaskList, env.Data.Tasks...)
			for i, t := range tasks {
				if i == maxBackupTasks {
					missing = append(missing, fmt.Sprintf("backups: only the first %d tasks were read", maxBackupTasks))
					break
				}
				body, err := c.get(ctx, apis, sid, backupStatus, url.Values{"task_id": {strconv.Itoa(t.TaskID)}})
				if err != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					if rejectedSID(err) {
						return nil, fmt.Errorf("synology: %w", err)
					}
					missing = append(missing, fmt.Sprintf("backup task %q: %v", t.Name, err))
					if !permanent(err) {
						healthFailed = true
					}
					continue
				}
				raw[BackupStatusFile(t.TaskID)] = body
			}
		}
	}
	if healthFailed {
		// Stored health stays as it was rather than items vanishing and coming back.
		for f := range raw {
			if f == FileStorage || f == FileBackups || strings.HasPrefix(f, "backup-status-") {
				delete(raw, f)
			}
		}
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

func missingLine(r read, err error) string {
	what := strings.TrimSuffix(r.file, ".json")
	if denied(err) && r.api == "SYNO.Storage.CGI.Storage" {
		return what + ": " + err.Error() + ": disks, pools and volumes need the user in the administrators group (setup guide §6b)"
	}
	return what + ": " + err.Error()
}

// apiInfo asks where each API lives (SYNO.API.Info, no login needed). When
// that fails, DSM 7's defaults are used.
func (c *Collector) apiInfo(ctx context.Context, raw collector.Raw) APIInfo {
	names := []string{apiAuth}
	for _, r := range reads {
		names = append(names, r.api)
	}
	q := url.Values{"api": {apiInfo}, "version": {"1"}, "method": {"query"}, "query": {strings.Join(names, ",")}}
	body, err := httpx.Get(ctx, c.hc, c.base.String()+"/webapi/query.cgi?"+q.Encode())
	var env Envelope[APIInfo]
	if err == nil {
		err = json.Unmarshal(body, &env)
	}
	if err != nil || !env.Success || env.Data == nil {
		c.log.Warn("synology: API list not read; assuming DSM 7 defaults", "collector", c.name, "err", err)
		def := APIInfo{}
		for _, n := range names {
			def[n] = struct {
				Path       string `json:"path"`
				MinVersion int    `json:"minVersion"`
				MaxVersion int    `json:"maxVersion"`
			}{"entry.cgi", 1, 7}
		}
		return def
	}
	raw[FileAPIs] = body
	return *env.Data
}

// version picks the newest version both sides know.
func version(apis APIInfo, api string, want int) (string, int, error) {
	a, ok := apis[api]
	if !ok {
		return "", 0, &apiError{api: api, code: 102}
	}
	v := want
	if a.MaxVersion > 0 && a.MaxVersion < v {
		v = a.MaxVersion
	}
	if v < a.MinVersion {
		return "", 0, &apiError{api: api, code: 104}
	}
	p := a.Path
	if p == "" {
		p = "entry.cgi"
	}
	return p, v, nil
}

var loginErrors = map[int]string{
	400: "wrong username or password",
	401: "the account is disabled",
	402: "the account isn't allowed to sign in",
	403: "the account uses 2-step verification: turn it off for this user (setup guide §6b)",
	404: "2-step verification failed: turn it off for this user (setup guide §6b)",
	406: "2-step verification is enforced for this user: exempt it (setup guide §6b)",
	407: "the NAS blocked this address (Control Panel › Security › Protection)",
	409: "the password has expired",
	410: "the password must be changed",
	411: "the account is locked",
}

func (c *Collector) login(ctx context.Context, apis APIInfo) (string, error) {
	path, v, err := version(apis, apiAuth, 6)
	if err != nil {
		return "", fmt.Errorf("synology login: %w", err)
	}
	form := url.Values{"api": {apiAuth}, "version": {strconv.Itoa(v)}, "method": {"login"},
		"account": {c.user}, "passwd": {c.password}, "session": {"Rackward"}, "format": {"sid"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+"/webapi/"+path, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, _, err := httpx.Do(c.hc, req)
	if err != nil {
		return "", fmt.Errorf("synology login: %w", err)
	}
	var env Envelope[struct {
		SID string `json:"sid"`
	}]
	if err := json.Unmarshal(body, &env); err != nil {
		return "", fmt.Errorf("synology login: not a DSM answer: %w", err)
	}
	if !env.Success || env.Data == nil || env.Data.SID == "" {
		code := 0
		if env.Error != nil {
			code = env.Error.Code
		}
		why := loginErrors[code]
		if why == "" {
			why = "refused"
		}
		return "", fmt.Errorf("synology login: %s (DSM error %d)", why, code)
	}
	return env.Data.SID, nil
}

func (c *Collector) logout(ctx context.Context, apis APIInfo, sid string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	r := read{api: apiAuth, method: "logout", version: 6, params: url.Values{"session": {"Rackward"}}}
	if _, err := c.get(ctx, apis, sid, r, nil); err != nil {
		c.log.Debug("synology: logout failed", "collector", c.name, "err", err)
	}
}

// get sends one allow-listed read and returns the answer when it succeeded.
// Errors never include the URL (it carries the session ID).
func (c *Collector) get(ctx context.Context, apis APIInfo, sid string, r read, extra url.Values) ([]byte, error) {
	if !allowed(r.api, r.method) {
		return nil, fmt.Errorf("%s %s: not an allow-listed read", r.api, r.method)
	}
	path, v, err := version(apis, r.api, r.version)
	if err != nil {
		return nil, err
	}
	q := url.Values{"api": {r.api}, "version": {strconv.Itoa(v)}, "method": {r.method}, "_sid": {sid}}
	for k, vs := range r.params {
		q[k] = vs
	}
	for k, vs := range extra {
		q[k] = vs
	}
	body, err := httpx.Get(ctx, c.hc, c.base.String()+"/webapi/"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", r.api, err)
	}
	var env Envelope[json.RawMessage]
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("%s: not a DSM answer", r.api)
	}
	if !env.Success {
		code := 100
		if env.Error != nil {
			code = env.Error.Code
		}
		return nil, &apiError{api: r.api, code: code}
	}
	return body, nil
}
