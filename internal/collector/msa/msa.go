// Package msa reads an HP P2000 G3 / MSA disk array over the XML API of its
// management controllers (decision 0197): the array and its management ports,
// and with health its vdisks, disks, volumes, controllers, power supplies,
// fans, temperatures and host ports.
//
// Read-only: a user of the level "monitor" can't change anything. The API
// makes changes with GET as well, so Rackward's usual rule (GET only) isn't
// enough here: httpx lets nothing through but the paths listed below.
package msa

import (
	"context"
	"crypto/md5" //nolint:gosec // the array's own login scheme
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "msa"

// FileMissing lists the parts that couldn't be read.
const FileMissing = "_missing.txt"

// The commands, "/" for the CLI's space.
var (
	always     = []string{"show/system", "show/network-parameters", "show/versions"}
	withHealth = []string{"show/controllers", "show/enclosures", "show/vdisks", "show/disks", "show/volumes", "show/power-supplies",
		"show/fans", "show/sensor-status", "show/ports"}
)

// File is a command's raw file: "show/disks" → "disks.xml".
func File(cmd string) string { return strings.TrimPrefix(cmd, "show/") + ".xml" }

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.MSA {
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

// Collector reads one array through one of its two controllers.
type Collector struct {
	name, user, pass string
	base             *url.URL
	hc               *http.Client
	log              *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.MSA, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("msa: bad address %q", c.URL)
	}
	u.Path = ""
	only := []string{"/api/login/*", "/api/exit"}
	for _, cmd := range append(append([]string{}, always...), withHealth...) {
		only = append(only, "/api/"+cmd)
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 45 * time.Second,
		OldTLS: true, OnlyPaths: only})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, user: c.Username, pass: c.Password, base: u, hc: hc, log: log}, nil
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

func (c *Collector) get(ctx context.Context, cmd, session string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base.String()+"/api/"+cmd, nil)
	if err != nil {
		return nil, errors.New("msa: bad request")
	}
	req.Header.Set("dataType", "api")
	if session != "" {
		req.Header.Set("sessionKey", session)
		req.AddCookie(&http.Cookie{Name: "wbisessionkey", Value: session}) //nolint:gosec // a request cookie: those attributes are only for answers
		req.AddCookie(&http.Cookie{Name: "wbiusername", Value: c.user})    //nolint:gosec // a request cookie: those attributes are only for answers
	}
	b, _, err := httpx.Do(c.hc, req)
	return b, err
}

// login returns a session key. The P2000 wants an MD5 hash, later MSAs SHA-256.
// The hash is in the address, so an error here never repeats the address.
func (c *Collector) login(ctx context.Context) (string, error) {
	in := []byte(c.user + "_" + c.pass)
	m, s := md5.Sum(in), sha256.Sum256(in) //nolint:gosec // the array's own login scheme
	said := ""
	for _, hash := range []string{hex.EncodeToString(m[:]), hex.EncodeToString(s[:])} {
		b, err := c.get(ctx, "login/"+hash, "")
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) {
				if se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden {
					continue
				}
				return "", fmt.Errorf("msa: no XML API at this address (HTTP %d): use the address of the array's management port", se.Code)
			}
			if in := errors.Unwrap(err); in != nil {
				err = in
			}
			return "", fmt.Errorf("msa: %w", err)
		}
		objs, err := objects(b)
		if err != nil {
			return "", errors.New("msa: the answer isn't an array's: use the address of its management port")
		}
		for _, o := range objs {
			if o.base != "status" {
				continue
			}
			if key := o.p["response"]; o.p["return-code"] == "1" && key != "" {
				return key, nil
			}
			said = o.p["response"]
		}
	}
	if said != "" {
		said = " (" + said + ")"
	}
	return "", fmt.Errorf("msa: the account was refused%s: check the username and password, and that the user may use the web interface (WBI)", said)
}

// Fetch logs in, reads, and logs out.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	key, err := c.login(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		octx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := c.get(octx, "exit", key); err != nil {
			c.log.Debug("msa logout failed", "collector", c.name, "err", err)
		}
	}()
	cmds := always
	if collector.HealthDue(ctx, c.name) {
		cmds = append(append([]string{}, always...), withHealth...)
	}
	raw := collector.Raw{}
	var missing []string
	for _, cmd := range cmds { // one after the other: the controller is slow
		b, err := c.get(ctx, cmd, key)
		if err == nil {
			err = failed(b)
		}
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err != nil && cmd == always[0]:
			return nil, fmt.Errorf("msa: %w", err)
		case err != nil:
			missing = append(missing, strings.ReplaceAll(cmd, "/", " ")+": "+err.Error())
		default:
			raw[File(cmd)] = b
		}
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}
