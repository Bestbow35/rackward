// Package backupapps reads backup programs that keep their own list of runs
// (decisions 0157, 0212): Duplicati, a Kopia server, Backrest, an UrBackup
// server, Zerobyte, and Healthchecks, which other jobs report to.
// Each reports its jobs, the newest copy each one made, and that each should
// have one, so an old copy is told like a guest's.
//
// The answers of some hold more than Rackward may keep (Duplicati's hold the
// destination's login): Fetch keeps only the fields of the wire types.
package backupapps

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Collector type names.
const (
	KindDuplicati = "duplicati"
	KindKopia     = "kopia"
	KindBackrest  = "backrest"
	KindUrBackup  = "urbackup"
	KindZerobyte  = "zerobyte"

	KindHealthchecks = "healthchecks"
)

const callTimeout = 20 * time.Second

func register[C any](kind string, entries func(*config.Config) []C, common func(C) config.Common, build func(C, *slog.Logger) (*Collector, error),
	parse collector.ParseFunc) {
	collector.RegisterParser(kind, parse)
	collector.Register(kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range entries(cfg) {
			if !common(c).Enabled {
				continue
			}
			x, err := build(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", common(c).Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

func init() {
	app := func(c config.BackupApp) config.Common { return c.Common }
	register(KindDuplicati, func(c *config.Config) []config.BackupApp { return c.Collectors.Duplicati }, app, NewDuplicati, ParseDuplicati)
	register(KindKopia, func(c *config.Config) []config.BackupApp { return c.Collectors.Kopia }, app, NewKopia, ParseKopia)
	register(KindBackrest, func(c *config.Config) []config.BackupApp { return c.Collectors.Backrest }, app, NewBackrest, ParseBackrest)
	register(KindUrBackup, func(c *config.Config) []config.BackupApp { return c.Collectors.UrBackup }, app, NewUrBackup, ParseUrBackup)
	register(KindZerobyte, func(c *config.Config) []config.Zerobyte { return c.Collectors.Zerobyte },
		func(c config.Zerobyte) config.Common { return c.Common }, NewZerobyte, ParseZerobyte)
	register(KindHealthchecks, func(c *config.Config) []config.Healthchecks { return c.Collectors.Healthchecks },
		func(c config.Healthchecks) config.Common { return c.Common }, NewHealthchecks, ParseHealthchecks)
}

// Collector reads one backup program.
type Collector struct {
	name, kind, base string
	user, pass       string
	hc               *http.Client
	fetch            func(ctx context.Context, c *Collector) (collector.Raw, error)
	parse            collector.ParseFunc
}

func newCollector(kind string, c config.BackupApp, log *slog.Logger, o httpx.Options) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	o.Collector, o.Insecure, o.CAFile, o.CertSHA256, o.Log, o.Timeout = c.Name, c.Insecure, c.CAFile, c.CertSHA256, log, callTimeout
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, kind: kind, base: strings.TrimRight(c.URL, "/"), user: c.Username, pass: c.Password, hc: hc}, nil
}

func basicAuth(c config.BackupApp) func(*http.Request) {
	return func(r *http.Request) {
		if c.Username != "" {
			r.SetBasicAuth(c.Username, c.Password)
		}
	}
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return c.kind }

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
	return c.parse(c.name, raw)
}

// Fetch reads the program when health is due (schedule.health): backups run
// a few times a day, and most need a login for each read. In
// the scans between it reads nothing, and the last report is kept.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	if collector.HealthSkipped(ctx, c.name) {
		return collector.Raw{}, nil
	}
	return c.fetch(ctx, c)
}

func (c *Collector) do(ctx context.Context, method, path, contentType, body string, hdr map[string]string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	b, _, err := httpx.Do(c.hc, req)
	return b, err
}

// keep reads an answer into its wire type and writes only that: what the
// type doesn't name (a passphrase among a job's settings) goes no further.
func keep[T any](file string, b []byte, clean func(*T)) ([]byte, error) {
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s: not the answer expected; is this the program's address? (%w)", file, err)
	}
	if clean != nil {
		clean(&v)
	}
	return json.Marshal(v)
}

// report is a snapshot with one backup system, or none when nothing was read
// this time.
func report(name, kind string, raw collector.Raw, file string, fill func(*model.BackupInfo, []byte) error) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, kind)
	if len(raw) == 0 {
		return snap, nil
	}
	b, ok := raw[file]
	if !ok {
		return nil, fmt.Errorf("%s: %s missing", kind, file)
	}
	info := model.BackupInfo{Kind: kind, Source: name, Name: name, Jobs: []model.BackupJob{}, Copies: []model.BackupCopy{}}
	if err := fill(&info, b); err != nil {
		return nil, fmt.Errorf("%s: %w", kind, err)
	}
	snap.Backups = append(snap.Backups, info)
	return snap, nil
}

// add puts a job, its copy and "this should have a copy" in the report. A
// job that is off, or that nothing starts, isn't expected to have a new one.
func add(info *model.BackupInfo, j model.BackupJob, c model.BackupCopy, expected bool) {
	c.Job, c.Dest = j.ID, cmp.Or(c.Dest, j.Dest)
	c.LastRun, c.LastStatus, c.LastError, c.LastSuccess = j.LastRun, j.LastStatus, j.LastError, j.LastSuccess
	info.Jobs = append(info.Jobs, j)
	if c.LastRun != nil || c.LastSuccess != nil {
		info.Copies = append(info.Copies, c)
	}
	if expected {
		info.Protect = append(info.Protect, model.BackupTarget{Target: c.Target, Name: c.Name, Covered: true, JobRun: j.LastRun})
	}
}

// secretsInURL finds a URL's login and its query: programs put a
// destination's keys there, and repeat the address in their error messages.
var secretsInURL = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s/@]*@)?([^\s?"']*)(\?[^\s"']*)?`)

// tell shortens an error message and takes logins out of the addresses in it.
func tell(s string) string {
	s = strings.Join(strings.Fields(secretsInURL.ReplaceAllString(s, "$1$3")), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

// place is a destination without its login: "b2://bucket/folder".
func place(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return ""
	}
	return u.Scheme + "://" + strings.TrimSuffix(cmp.Or(u.Host+u.Path, u.Opaque), "/")
}

// everyWords is an interval for people: "every day", "every 6 hours".
func everyWords(d time.Duration) string {
	unit := func(n int64, one string) string {
		if n == 1 {
			return "every " + one
		}
		return "every " + strconv.FormatInt(n, 10) + " " + one + "s"
	}
	switch {
	case d <= 0:
		return ""
	case d%(7*24*time.Hour) == 0:
		return unit(int64(d/(7*24*time.Hour)), "week")
	case d%(24*time.Hour) == 0:
		return unit(int64(d/(24*time.Hour)), "day")
	case d%time.Hour == 0:
		return unit(int64(d/time.Hour), "hour")
	}
	return unit(int64(d/time.Minute), "minute")
}

func utc(t time.Time) *time.Time {
	if t.IsZero() || t.Year() < 2000 {
		return nil
	}
	t = t.UTC()
	return &t
}

// rfc reads an RFC 3339 time; nil when there is none.
func rfc(s string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	return utc(t)
}

var errLogin = errors.New("the login was refused: check the username and password")

// WireType returns a pointer to the wire type for a raw file, or nil.
func WireType(file string) any {
	switch file {
	case FileDuplicati:
		return &[]DuplicatiJob{}
	case FileDuplicatiNotes:
		return &[]DuplicatiNote{}
	case FileKopia:
		return &KopiaSources{}
	case FileBackrest:
		return &BackrestSummary{}
	case FileUrBackup:
		return &UrBackupStatus{}
	case FileZerobyte:
		return &[]ZerobyteJob{}
	case FileHealthchecks:
		return &HealthchecksList{}
	}
	return nil
}
