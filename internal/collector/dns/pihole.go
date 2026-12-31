package dns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Pi-hole raw files.
const (
	PiFileVersion  = "version.json"     // GET /api/info/version
	PiFileHost     = "host.json"        // GET /api/info/host
	PiFileDNS      = "config-dns.json"  // GET /api/config/dns
	PiFileDHCP     = "config-dhcp.json" // GET /api/config/dhcp
	PiFileLeases   = "leases.json"      // GET /api/dhcp/leases
	PiFileBlocking = "blocking.json"    // GET /api/dns/blocking
)

var piParts = []struct {
	file, path, part string
	required         bool
}{
	{PiFileVersion, "/api/info/version", "version", true},
	{PiFileHost, "/api/info/host", "host name", false},
	{PiFileDNS, "/api/config/dns", "dns settings (local records, upstreams)", false},
	{PiFileDHCP, "/api/config/dhcp", "dhcp settings (pool, reservations)", false},
	{PiFileLeases, "/api/dhcp/leases", "dhcp leases", false},
	{PiFileBlocking, "/api/dns/blocking", "blocking", false},
}

// PiholeWireType is the wire type for a Pi-hole raw file.
func PiholeWireType(file string) any {
	switch file {
	case PiFileVersion:
		return &PiVersion{}
	case PiFileHost:
		return &PiHost{}
	case PiFileDNS:
		return &PiDNS{}
	case PiFileDHCP:
		return &PiDHCP{}
	case PiFileLeases:
		return &PiLeases{}
	case PiFileBlocking:
		return &PiBlocking{}
	}
	return nil
}

// Pihole reads one Pi-hole v6 server.
type Pihole struct {
	common
	base string
	pass string
	hc   *http.Client
	now  func() time.Time

	mu  sync.Mutex
	sid string
}

// NewPihole builds the collector from its config entry.
func NewPihole(c config.Pihole, log *slog.Logger) (*Pihole, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	p := &Pihole{common: common{name: c.Name, kind: KindPihole, url: u.String()}, base: u.String(), pass: c.Password,
		now: time.Now}
	p.hc, err = httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second, AllowWrite: []string{"POST /api/auth"},
		Auth: func(r *http.Request) {
			if p.sid != "" && r.URL.Path != "/api/auth" {
				r.Header.Set("X-FTL-SID", p.sid)
			}
		}})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// Collect implements collector.Collector.
func (p *Pihole) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := p.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return p.Parse(raw)
}

// Parse implements collector.Fetcher.
func (p *Pihole) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParsePihole(p.name, raw)
}

// Fetch logs in when the server has a password (once; the session is kept
// until Pi-hole drops it) and GETs each part.
func (p *Pihole) Fetch(ctx context.Context) (collector.Raw, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	raw := collector.Raw{}
	var missing []string
	for _, x := range piParts {
		body, err := p.get(ctx, x.path)
		if err == nil {
			body, err = reencode(body, PiholeWireType(x.file))
		}
		if err != nil {
			if x.required || ctx.Err() != nil {
				return nil, fmt.Errorf("pihole: %s: %w", x.part, err)
			}
			missing = append(missing, x.part+": "+err.Error())
			continue
		}
		raw[x.file] = body
	}
	stamp(raw, p.url, p.now(), missing)
	return raw, nil
}

// get GETs path, logging in first when needed, and once more if the session
// has expired (401).
func (p *Pihole) get(ctx context.Context, path string) ([]byte, error) {
	if p.sid == "" && p.pass != "" {
		if err := p.login(ctx); err != nil {
			return nil, err
		}
	}
	body, err := httpx.Get(ctx, p.hc, p.base+path)
	var se *httpx.StatusError
	if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
		if p.pass == "" {
			return nil, fmt.Errorf("this Pi-hole has a password: add it (or an app password) to the source")
		}
		p.sid = ""
		if err := p.login(ctx); err != nil {
			return nil, err
		}
		body, err = httpx.Get(ctx, p.hc, p.base+path)
	}
	return body, err
}

func (p *Pihole) login(ctx context.Context) error {
	payload, _ := json.Marshal(map[string]string{"password": p.pass})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/api/auth", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	body, _, err := httpx.Do(p.hc, req)
	var se *httpx.StatusError
	if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
		return fmt.Errorf("login refused (check the password or app password)")
	}
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	var r struct {
		Session struct {
			Valid bool   `json:"valid"`
			SID   string `json:"sid"`
		} `json:"session"`
	}
	if err := json.Unmarshal(body, &r); err != nil || !r.Session.Valid {
		return fmt.Errorf("login refused (check the password or app password)")
	}
	p.sid = r.Session.SID
	return nil
}

// ParsePihole is the registered parser.
func ParsePihole(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	_, at, _ := readStamp(raw)
	var ver PiVersion
	if _, err := unmarshal(raw, PiFileVersion, &ver, true); err != nil {
		return nil, err
	}
	in.Version = ver.Version.Core.Local.Version
	if f := ver.Version.FTL.Local.Version; f != "" && in.Version != "" {
		in.Version += " (FTL " + f + ")"
	}
	var host PiHost
	if _, err := unmarshal(raw, PiFileHost, &host, false); err != nil {
		return nil, err
	}
	in.Hostname = host.Host.Uname.Nodename
	in.DNS = true

	var d PiDNS
	if _, err := unmarshal(raw, PiFileDNS, &d, false); err != nil {
		return nil, err
	}
	in.Upstreams = d.Config.DNS.Upstreams
	for _, h := range d.Config.DNS.Hosts {
		for _, n := range h.Names {
			in.Records = append(in.Records, model.DNSRecord{Name: n, Type: recordType(h.IP), Value: h.IP, Enabled: true})
		}
	}
	for _, c := range d.Config.DNS.CNAMERecords {
		if c.Alias != "" && c.Target != "" {
			in.Records = append(in.Records, model.DNSRecord{Name: c.Alias, Type: "CNAME", Value: c.Target, Enabled: true})
		}
	}

	var dh PiDHCP
	dhcpRead, err := unmarshal(raw, PiFileDHCP, &dh, false)
	if err != nil {
		return nil, err
	}
	if dhcpRead && dh.Config.DHCP.Active {
		c := dh.Config.DHCP
		in.DHCP = true
		in.Pools = append(in.Pools, rangePool("dhcp", c.Start, c.End, c.Netmask, c.Router))
		for _, h := range c.Hosts {
			if h.IP != "" {
				in.Leases = append(in.Leases, model.Lease{IP: h.IP, MAC: h.MAC, Hostname: h.Name, Static: true})
			}
		}
	}
	var ls PiLeases
	if _, err := unmarshal(raw, PiFileLeases, &ls, false); err != nil {
		return nil, err
	}
	for _, l := range ls.Leases {
		x := model.Lease{IP: l.IP, MAC: l.HWAddr, Hostname: l.Name}
		if l.Expires > 0 {
			t := time.Unix(l.Expires, 0).UTC()
			x.Expires = &t
		}
		in.Leases = append(in.Leases, x)
	}
	if len(ls.Leases) > 0 {
		in.DHCP = true
	}

	var b PiBlocking
	if ok, err := unmarshal(raw, PiFileBlocking, &b, false); err != nil {
		return nil, err
	} else if ok {
		switch b.Blocking {
		case "enabled":
			in.Blocking = "on"
		case "disabled":
			in.Blocking = "off"
			if b.Timer != nil && *b.Timer > 0 && !at.IsZero() {
				t := at.Add(time.Duration(*b.Timer * float64(time.Second))).Truncate(time.Second)
				in.BlockingUntil = &t
			}
		case "failed":
			in.Blocking = "failed"
		}
	}
	return build(name, KindPihole, raw, &in), nil
}

// dnsmasqHost reads a dnsmasq dhcp-host line ("02:00:..,10.0.0.9,name,24h";
// the parts can come in any order, "id:"/"set:" tags and times are skipped).
func dnsmasqHost(s string) (model.Lease, bool) {
	l := model.Lease{Static: true}
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		switch {
		case f == "" || strings.Contains(f, ":") && model.MustMAC(f) == "" && !strings.Contains(f, "."):
			// "id:…", "set:…", an IPv6 address: not read
		case model.MustMAC(f) != "":
			l.MAC = model.MustMAC(f)
		case isAddr(f):
			l.IP = f
		case isLeaseTime(f):
		default:
			if l.Hostname == "" {
				l.Hostname = f
			}
		}
	}
	return l, l.IP != ""
}

func isLeaseTime(s string) bool {
	if s == "infinite" {
		return true
	}
	s = strings.TrimRight(s, "smhdw")
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
