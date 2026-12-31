// Package qnap reads a QNAP NAS (QTS, QuTS hero) over the CGI calls its own
// web pages use, with a user of its own (decision 0187): the system, its
// ports and its usage every run; volumes, shared folders, drives, storage
// pools and the firmware update when health is due (collector.HealthDue).
// One session per collection: login (the only POST), the allow-listed reads
// below, logout.
package qnap

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "qnap"

// Raw file names.
const (
	FileSystem  = "system.json"
	FileUpdate  = "update.json"
	FileVolumes = "volumes.json"
	FileDisks   = "disks.json"
	FilePools   = "pools.json"
	FileMissing = "_missing.txt" // parts that weren't read, one per line
)

const (
	pathLogin  = "/cgi-bin/authLogin.cgi"
	pathLogout = "/cgi-bin/authLogout.cgi"

	readSystem      = "/cgi-bin/management/manaRequest.cgi?subfunc=sysinfo&hd=no&multicpu=1"
	readUpdate      = "/cgi-bin/sys/sysRequest.cgi?subfunc=firm_update"
	readVolumes     = "/cgi-bin/management/chartReq.cgi?chart_func=disk_usage&disk_select=all&include=all"
	readDisks       = "/cgi-bin/disk/qsmart.cgi?func=all_hd_data"
	readPoolIndex   = "/cgi-bin/disk/disk_manage.cgi?func=extra_get&extra_pool_index=1"
	readVolumeIndex = "/cgi-bin/disk/disk_manage.cgi?func=extra_get&extra_vol_index=1"
	readPool        = "/cgi-bin/disk/disk_manage.cgi?func=extra_get&Pool_Info=1&poolID="
)

const (
	maxNICs  = 64
	maxPools = 32
	// firstStaticVolume: pool IDs from here up are static volumes, not pools.
	firstStaticVolume = 288
)

var rePoolID = regexp.MustCompile(`^[0-9]{1,3}$`)

// allowed is every read this collector sends. These CGI scripts also change
// things, over GET too, so a path alone says nothing: the whole query must be
// one of these.
func allowed(read string) bool {
	if id, ok := strings.CutPrefix(read, readPool); ok {
		return rePoolID.MatchString(id)
	}
	return slices.Contains([]string{readSystem, readUpdate, readVolumes, readDisks, readPoolIndex, readVolumeIndex}, read)
}

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.QNAP {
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

// Collector reads one QNAP NAS.
type Collector struct {
	name, user, password string
	base                 *url.URL
	hc                   *http.Client
	log                  *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.QNAP, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port], got %q", c.URL)
	}
	// The login is the only POST (credentials in the body, not the URL).
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 20 * time.Second, AllowWrite: []string{"POST " + pathLogin}})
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

// Fetch logs in, reads, and logs out.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	sid, err := c.login(ctx)
	if err != nil {
		return nil, err
	}
	defer c.logout(ctx, sid)

	raw := collector.Raw{}
	keep := func(file string, v any) error {
		b, err := encode(v)
		raw[file] = b
		return err
	}

	b, err := c.get(ctx, sid, readSystem)
	if err != nil {
		return nil, fmt.Errorf("qnap system: %w", err)
	}
	sys, err := systemFrom(b)
	if errors.Is(err, errDenied) {
		err = errors.New("the account isn't allowed to read the system: make it an administrator or give it the System Monitoring role (setup guide §6d)")
	}
	if err != nil {
		return nil, fmt.Errorf("qnap system: %w", err)
	}
	if err := keep(FileSystem, sys); err != nil {
		return nil, err
	}
	if !collector.HealthDue(ctx, c.name) {
		return raw, nil
	}

	var missing []string
	healthFailed := false // volumes or drives failed for now: no health this time
	note := func(what string, err error, health bool) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		missing = append(missing, what+": "+err.Error())
		if health && !errors.Is(err, errDenied) {
			healthFailed = true
		}
		return nil
	}

	usage := &Usage{}
	if err := c.read(ctx, sid, readVolumes, usage); err != nil {
		if err := note("volumes", err, true); err != nil {
			return nil, err
		}
	} else if err := keep(FileVolumes, usage); err != nil {
		return nil, err
	}

	disks := &Disks{}
	if err := c.read(ctx, sid, readDisks, disks); err != nil {
		if err := note("disks", err, true); err != nil {
			return nil, err
		}
	} else if err := keep(FileDisks, disks); err != nil {
		return nil, err
	}

	// Pools have only been seen to answer on QuTS hero: their failure never
	// takes the volumes and drives with it.
	pools, err := c.pools(ctx, sid)
	if err != nil {
		if err := note("pools", err, false); err != nil {
			return nil, err
		}
	} else if err := keep(FilePools, pools); err != nil {
		return nil, err
	}

	if b, err = c.get(ctx, sid, readUpdate); err == nil {
		var u *Update
		if u, err = updateFrom(b); err == nil {
			err = keep(FileUpdate, u)
		}
	}
	if err != nil {
		if err := note("firmware update", err, false); err != nil {
			return nil, err
		}
	}

	if healthFailed {
		// Stored health stays as it was rather than items vanishing and coming back.
		delete(raw, FileVolumes)
		delete(raw, FileDisks)
		delete(raw, FilePools)
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

func (c *Collector) pools(ctx context.Context, sid string) (*Pools, error) {
	var index poolAnswer
	if err := c.read(ctx, sid, readPoolIndex, &index); err != nil {
		return nil, err
	}
	out := &Pools{Pools: []Pool{}}
	for _, p := range index.Index.Rows {
		id := strings.TrimSpace(p.ID)
		if !rePoolID.MatchString(id) || atoi(id) >= firstStaticVolume {
			continue
		}
		if len(out.Pools) == maxPools {
			break
		}
		var a poolAnswer
		if err := c.read(ctx, sid, readPool+id, &a); err != nil {
			return nil, err
		}
		if len(a.Index.Rows) > 0 {
			pool := a.Index.Rows[0]
			pool.ID = id
			out.Pools = append(out.Pools, pool)
		}
	}
	var vols volumeAnswer
	if err := c.read(ctx, sid, readVolumeIndex, &vols); err != nil {
		return nil, err
	}
	out.Volumes = vols.Index.Rows
	return out, nil
}

func (c *Collector) read(ctx context.Context, sid, read string, v any) error {
	b, err := c.get(ctx, sid, read)
	if err != nil {
		return err
	}
	return decodeXML(b, v)
}

// get sends one allow-listed read. Errors never include the URL (it carries
// the session ID).
func (c *Collector) get(ctx context.Context, sid, read string) ([]byte, error) {
	if !allowed(read) {
		return nil, errors.New("not an allow-listed read")
	}
	return httpx.Get(ctx, c.hc, c.base.String()+read+"&sid="+url.QueryEscape(sid))
}

func (c *Collector) login(ctx context.Context) (string, error) {
	form := url.Values{"user": {c.user}, "pwd": {base64.StdEncoding.EncodeToString([]byte(c.password))}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+pathLogin, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, _, err := httpx.Do(c.hc, req)
	if err != nil {
		return "", fmt.Errorf("qnap login: %w", err)
	}
	var a struct {
		XMLName    xml.Name `xml:"QDocRoot"`
		AuthPassed string   `xml:"authPassed"`
		SID        string   `xml:"authSid"`
		Need2SV    string   `xml:"need_2sv"`
	}
	if err := xml.Unmarshal(body, &a); err != nil {
		return "", errors.New("qnap login: not a QNAP answer: check the address (QTS listens on 8080 and 443)")
	}
	if strings.TrimSpace(a.Need2SV) == "1" {
		return "", errors.New("qnap login: the account uses 2-step verification: turn it off for this user (setup guide §6d)")
	}
	sid := strings.TrimSpace(a.SID)
	if strings.TrimSpace(a.AuthPassed) != "1" || sid == "" {
		return "", errors.New("qnap login: wrong username or password, or the account is disabled")
	}
	return sid, nil
}

func (c *Collector) logout(ctx context.Context, sid string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := httpx.Get(ctx, c.hc, c.base.String()+pathLogout+"?logout=1&sid="+url.QueryEscape(sid)); err != nil {
		c.log.Debug("qnap: logout failed", "collector", c.name, "err", err)
	}
}
