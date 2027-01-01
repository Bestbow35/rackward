// Package unifidrive reads a UniFi NAS (UNAS) through the API UniFi Drive's
// own web app uses (decision 0096): the system, its NICs and shared drives,
// and with health its pools and disks. A UNAS is a UniFi OS console of its
// own, so this isn't part of the unifi collector. One session per collection:
// login, the GETs below, logout.
package unifidrive

import (
	"bytes"
	"context"
	"encoding/json"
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
const Kind = "unifi_drive"

// Raw file names.
const (
	FileInfo    = "device-info.json"
	FileSystem  = "system.json" // cut to System's fields at fetch time
	FileStorage = "storage.json"
	FileDrives  = "drives.json" // shared drives only, cut at fetch time
	// FileDrivesFailed marks a shared drive read that may work next time.
	FileDrivesFailed = "_drives_failed.txt"
	FileMissing      = "_missing.txt" // parts that weren't read, one per line
)

const (
	loginPath  = "/api/auth/login"
	logoutPath = "/api/auth/logout"
	driveAPI   = "/proxy/drive/api/v2"
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.UniFiDrive {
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

// Collector reads one UniFi NAS.
type Collector struct {
	name, user, password string
	base                 *url.URL
	hc                   *http.Client
	log                  *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.UniFiDrive, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port], got %q", c.URL)
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 20 * time.Second, Cookies: true, AllowWrite: []string{"POST " + loginPath, "POST " + logoutPath}})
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

// errWebPage: UniFi OS answers an app's paths with its own web page while the
// app is starting, and when it isn't installed.
var errWebPage = errors.New("the console answered with its web page: UniFi Drive isn't installed there, or is still starting")

// Fetch logs in, reads, and logs out.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	csrf, err := c.login(ctx)
	if err != nil {
		return nil, err
	}
	defer c.logout(ctx, csrf)

	raw := collector.Raw{}
	info, err := c.get(ctx, driveAPI+"/systems/device-info")
	if err != nil {
		return nil, fmt.Errorf("unifi drive: %w", err)
	}
	raw[FileInfo] = info

	var missing []string
	miss := func(what string, err error) {
		missing = append(missing, what+": "+err.Error())
	}
	// The full answer holds the owner's account, public address and location:
	// only System's fields are kept.
	if b, err := c.get(ctx, "/api/system"); err != nil {
		miss("system", err)
	} else if b, err = cut[System](b); err != nil {
		miss("system", err)
	} else {
		raw[FileSystem] = b
	}

	if collector.HealthDue(ctx, c.name) {
		if b, err := c.get(ctx, driveAPI+"/storage"); err != nil {
			miss("storage", err)
		} else {
			raw[FileStorage] = b
		}
		if b, err := c.get(ctx, driveAPI+"/drives"); err != nil {
			if refused(err) {
				err = fmt.Errorf("%w: this account may not see the shared drives (setup guide §6c)", err)
			} else {
				raw[FileDrivesFailed] = []byte(err.Error() + "\n")
			}
			miss("shared drives", err)
		} else if b, err = cutDrives(b); err != nil {
			miss("shared drives", err)
		} else {
			raw[FileDrives] = b
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

// refused: an answer that will be the same next time. Drive says 500 to some
// callers it doesn't let in (seen with API keys).
func refused(err error) bool {
	var se *httpx.StatusError
	return errors.As(err, &se) && (se.Code == 401 || se.Code == 403 || se.Code == 404 || se.Code == 500)
}

// cut re-encodes an answer through its wire type, dropping every other field.
func cut[T any](b []byte) ([]byte, error) {
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// cutDrives keeps shared drives only: a personal drive is named after a person.
func cutDrives(b []byte) ([]byte, error) {
	var v Drives
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	out := Drives{Drives: []Drive{}}
	for _, d := range v.Drives {
		if d.Type == typeShared {
			out.Drives = append(out.Drives, d)
		}
	}
	return json.Marshal(out)
}

func (c *Collector) get(ctx context.Context, path string) ([]byte, error) {
	b, err := httpx.Get(ctx, c.hc, c.base.String()+path)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code >= 300 && se.Code < 400 {
			return nil, errWebPage
		}
		return nil, err
	}
	if !bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) {
		return nil, errWebPage
	}
	return b, nil
}

func (c *Collector) login(ctx context.Context) (csrf string, err error) {
	body, err := json.Marshal(map[string]any{"username": c.user, "password": c.password})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+loginPath, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	_, hdr, err := httpx.Do(c.hc, req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) {
			switch se.Code {
			case 400, 401, 403, 499:
				return "", fmt.Errorf("unifi drive login refused (HTTP %d): check the username and password. The account must be a local one on the NAS itself (not on your gateway), with MFA off", se.Code)
			case 429:
				return "", errors.New("unifi drive login: the NAS limits sign-ins after failed ones (HTTP 429): wait a few minutes")
			}
		}
		return "", fmt.Errorf("unifi drive login: %w", err)
	}
	if t := hdr.Get("X-Updated-Csrf-Token"); t != "" {
		return t, nil
	}
	return hdr.Get("X-Csrf-Token"), nil
}

// logout runs even when ctx has expired, on a short deadline of its own.
func (c *Collector) logout(ctx context.Context, csrf string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+logoutPath, nil)
	if err != nil {
		return
	}
	if csrf != "" {
		req.Header.Set("X-Csrf-Token", csrf)
	}
	if _, _, err := httpx.Do(c.hc, req); err != nil {
		c.log.Debug("unifi drive logout failed", "collector", c.name, "err", err)
	}
}
