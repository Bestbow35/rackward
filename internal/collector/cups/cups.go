package cups

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "cups"

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.CUPS {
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

// Collector reads one CUPS server.
type Collector struct {
	name, username, password string
	base                     *url.URL // scheme, host and path only
	hc                       *http.Client
	resolve                  func(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// New builds a collector from its config entry.
func New(c config.CUPS, log *slog.Logger) (*Collector, error) {
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port][/path], got %q", c.URL)
	}
	// CUPS answers on any path, so this one only matters to a proxy in front.
	path := strings.TrimRight(u.Path, "/") + "/"
	// IPP is always a POST: allow this one request, byte for byte.
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		AllowBody: []string{"POST " + path + " " + string(getPrinters)}})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, username: c.Username, password: c.Password,
		base: &url.URL{Scheme: u.Scheme, Host: u.Host, Path: path}, hc: hc, resolve: net.DefaultResolver.LookupNetIP}, nil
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

// Fetch asks for the printers and looks up the addresses of the server and of
// the network printers.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	answer, err := c.ask(ctx)
	if err != nil {
		return nil, err
	}
	printers, err := decode(answer)
	if err != nil {
		return nil, fmt.Errorf("the server didn't list its printers (is this a CUPS server?): %w", err)
	}
	f := printersFile{ServerIP: c.lookup(ctx, c.base.Hostname()), Printers: []printerWire{}}
	if a, err := netip.ParseAddr(f.ServerIP); err == nil {
		f.Loopback = a.IsLoopback()
	}
	for _, a := range printers {
		p := queue(a)
		if a.str("device-uri") == "" && !leftOut(p.Type) {
			f.Hidden++
		}
		if p.Host != "" {
			p.IP = c.lookup(ctx, p.Host)
		}
		f.Printers = append(f.Printers, p)
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return collector.Raw{filePrinters: b}, nil
}

// ask sends the one request.
func (c *Collector) ask(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String(), bytes.NewReader(getPrinters))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/ipp")
	if c.username != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	body, _, err := httpx.Do(c.hc, req)
	var se *httpx.StatusError
	if !errors.As(err, &se) {
		return body, err
	}
	switch se.Code {
	case http.StatusBadRequest:
		return nil, errors.New("CUPS refused the request (HTTP 400): it may not know itself by this address. Add a ServerAlias line with it to cupsd.conf and restart CUPS")
	case http.StatusUnauthorized:
		return nil, errors.New("CUPS asks for a user name and password, or refused them (HTTP 401): check the username and password of this source")
	case http.StatusForbidden:
		return nil, errors.New("CUPS doesn't let Rackward in (HTTP 403): allow Rackward's address in the <Location /> part of cupsd.conf")
	case http.StatusUpgradeRequired:
		return nil, errors.New("CUPS wants an encrypted connection (HTTP 426): start the address with https://")
	}
	return nil, err
}

// queue is what is kept of one printer group.
func queue(a attrs) printerWire {
	con := parseURI(a.str("device-uri"))
	number := func(name string, i, absent int) int {
		if v := a[name]; i < len(v) && !v[i].None {
			return v[i].Int
		}
		return absent
	}
	p := printerWire{
		Queue: a.str("printer-name"), Info: a.str("printer-info"), Location: a.str("printer-location"),
		MakeModel: a.str("printer-make-and-model"),
		Type:      number("printer-type", 0, 0), State: number("printer-state", 0, 0),
		USB: con.USB, Serial: con.Serial, Vendor: con.Vendor, Model: con.Model, Key: con.Key, Host: con.Host,
	}
	for _, r := range a["printer-state-reasons"] {
		if !r.None {
			p.Reasons = append(p.Reasons, r.Str)
		}
	}
	types := a["marker-types"]
	for i, n := range a["marker-names"] {
		if n.None {
			continue
		}
		s := supply{Name: n.Str, Level: number("marker-levels", i, -1), Low: number("marker-low-levels", i, 0)}
		if i < len(types) {
			s.Type = types[i].Str
		}
		p.Supplies = append(p.Supplies, s)
	}
	return p
}

// lookup is the host's address (IPv4 when it has one), "" when it isn't found.
func (c *Collector) lookup(ctx context.Context, host string) string {
	// Each name gets its own short time, so a slow resolver can't use up the scan.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	addrs, err := c.resolve(ctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return ""
	}
	for _, a := range addrs {
		if a.Unmap().Is4() {
			return a.Unmap().String()
		}
	}
	return addrs[0].String()
}
