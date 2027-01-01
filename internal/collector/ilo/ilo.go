// Package ilo reads an HP iLO 3, the management controller of ProLiant G7
// servers, over its XML interface (RIBCL): iLO 3 has no Redfish. It gives what
// the redfish collector gives for newer ones: whether the server is on, its
// name, watts, temperatures, fans, power supplies, processors, memory and
// drives (decision 0197).
//
// Read-only: one POST address (/ribcl) reads and writes, so httpx only lets
// the two fixed requests below through, byte for byte. Both open the server's
// data with MODE="read", which the iLO itself enforces.
package ilo

import (
	"context"
	"encoding/xml"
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
const Kind = "ilo"

// Raw file names.
const (
	FileServer = "server.xml" // name, power state, watts, SMBIOS (serial, NICs)
	FileHealth = "health.xml" // GET_EMBEDDED_HEALTH
)

const (
	ribclPath   = "/ribcl"
	callTimeout = 60 * time.Second // an iLO 3 can take half a minute for its health
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.ILO {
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

// Collector reads one iLO.
type Collector struct {
	name, base     string
	server, health string // the only two requests
	hc             *http.Client
}

// request is a RIBCL document that asks the given questions in read mode.
func request(user, pass string, ask ...string) string {
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return "<?xml version=\"1.0\"?>\r\n<RIBCL VERSION=\"2.0\"><LOGIN USER_LOGIN=\"" + esc(user) + "\" PASSWORD=\"" + esc(pass) +
		"\"><SERVER_INFO MODE=\"read\"><" + strings.Join(ask, "/><") + "/></SERVER_INFO></LOGIN></RIBCL>\r\n"
}

// New builds a collector from its config entry.
func New(c config.ILO, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("ilo: bad address %q", c.URL)
	}
	u.Path = ""
	x := &Collector{name: c.Name, base: u.String(),
		server: request(c.Username, c.Password, "GET_SERVER_NAME", "GET_HOST_POWER_STATUS", "GET_POWER_READINGS", "GET_HOST_DATA"),
		health: request(c.Username, c.Password, "GET_EMBEDDED_HEALTH")}
	x.hc, err = httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: callTimeout, OldTLS: true,
		AllowBody: []string{"POST " + ribclPath + " " + x.server, "POST " + ribclPath + " " + x.health}})
	if err != nil {
		return nil, err
	}
	return x, nil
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

func (c *Collector) post(ctx context.Context, body string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+ribclPath, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/xml")
	req.Close = true // an iLO 3 serves few connections: leave none open
	b, _, err := httpx.Do(c.hc, req)
	var se *httpx.StatusError
	switch {
	case errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusMethodNotAllowed || se.Code/100 == 3):
		return nil, fmt.Errorf("ilo: no XML interface at this address (HTTP %d): is it the iLO's own address, and an iLO 3? Newer ones use the Server controller (Redfish) source", se.Code)
	case err != nil:
		return nil, fmt.Errorf("ilo: %w", err)
	}
	return b, nil
}

// Fetch asks for the server every time and for its health when due.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	b, err := c.post(ctx, c.server)
	if err != nil {
		return nil, err
	}
	docs := parseTags(b)
	if err := refusal(docs); err != nil {
		return nil, err
	}
	raw := collector.Raw{FileServer: b}
	// Without the network cards in its SMBIOS data, only the health has them:
	// they tell which server this is, so it's read every time then.
	if collector.HealthDue(ctx, c.name) || len(hostData(docs).macs) == 0 {
		if b, err = c.post(ctx, c.health); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			b = []byte("<RESPONSE STATUS=\"0xFFFF\" MESSAGE='" + strings.Map(func(r rune) rune {
				if strings.ContainsRune("'<>&\"", r) {
					return ' '
				}
				return r
			}, err.Error()) + "'/>")
		}
		raw[FileHealth] = b
	}
	return raw, nil
}
