package dns

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// AdGuard Home raw files.
const (
	AGFileStatus   = "status.json"   // GET /control/status
	AGFileDNSInfo  = "dns_info.json" // GET /control/dns_info
	AGFileRewrites = "rewrites.json" // GET /control/rewrite/list
	AGFileDHCP     = "dhcp.json"     // GET /control/dhcp/status
	AGFileClients  = "clients.json"  // GET /control/clients
)

var agParts = []struct {
	file, path, part string
	required         bool
}{
	{AGFileStatus, "/control/status", "status", true},
	{AGFileDNSInfo, "/control/dns_info", "upstreams", false},
	{AGFileRewrites, "/control/rewrite/list", "dns rewrites", false},
	{AGFileDHCP, "/control/dhcp/status", "dhcp", false},
	{AGFileClients, "/control/clients", "clients", false},
}

// AdGuardWireType is the wire type for an AdGuard Home raw file.
func AdGuardWireType(file string) any {
	switch file {
	case AGFileStatus:
		return &AGStatus{}
	case AGFileDNSInfo:
		return &AGDNSInfo{}
	case AGFileRewrites:
		return &[]AGRewrite{}
	case AGFileDHCP:
		return &AGDHCP{}
	case AGFileClients:
		return &AGClients{}
	}
	return nil
}

// AdGuard reads one AdGuard Home server. GET only, basic auth.
type AdGuard struct {
	common
	base string
	hc   *http.Client
	now  func() time.Time
}

// NewAdGuard builds the collector from its config entry.
func NewAdGuard(c config.AdGuard, log *slog.Logger) (*AdGuard, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	user, pass := c.Username, c.Password
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second, Auth: func(r *http.Request) { r.SetBasicAuth(user, pass) }})
	if err != nil {
		return nil, err
	}
	return &AdGuard{common: common{name: c.Name, kind: KindAdGuard, url: u.String()}, base: u.String(), hc: hc,
		now: time.Now}, nil
}

// Collect implements collector.Collector.
func (a *AdGuard) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := a.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return a.Parse(raw)
}

// Parse implements collector.Fetcher.
func (a *AdGuard) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseAdGuard(a.name, raw)
}

// Fetch implements collector.Fetcher.
func (a *AdGuard) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	for _, x := range agParts {
		body, err := httpx.Get(ctx, a.hc, a.base+x.path)
		if err == nil {
			body, err = reencode(body, AdGuardWireType(x.file))
		}
		if err != nil {
			if x.required || ctx.Err() != nil {
				return nil, fmt.Errorf("adguard: %s: %w", x.part, authHint(err))
			}
			missing = append(missing, x.part+": "+err.Error())
			continue
		}
		raw[x.file] = body
	}
	stamp(raw, a.base, a.now(), missing)
	return raw, nil
}

// ParseAdGuard is the registered parser.
func ParseAdGuard(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	_, at, _ := readStamp(raw)
	var st AGStatus
	if _, err := unmarshal(raw, AGFileStatus, &st, true); err != nil {
		return nil, err
	}
	in.Version, in.DNS = st.Version, true
	if st.ProtectionEnabled {
		in.Blocking = "on"
	} else {
		in.Blocking = "off"
		if st.ProtectionDisabledDuration > 0 && !at.IsZero() {
			t := at.Add(time.Duration(st.ProtectionDisabledDuration) * time.Millisecond).Truncate(time.Second)
			in.BlockingUntil = &t
		}
	}
	// The web UI answers but its DNS server doesn't run: the port check
	// catches it too; this says why.
	if !st.Running {
		in.Health = append(in.Health, model.Health{Kind: model.HealthDNS, Name: "dns server",
			Status: model.HealthDegraded, Reasons: []string{"AdGuard Home's DNS server isn't running"}})
	} else {
		in.Health = append(in.Health, model.Health{Kind: model.HealthDNS, Name: "dns server", Status: model.HealthOK})
	}

	var di AGDNSInfo
	if _, err := unmarshal(raw, AGFileDNSInfo, &di, false); err != nil {
		return nil, err
	}
	in.Upstreams = di.UpstreamDNS
	var rw []AGRewrite
	if _, err := unmarshal(raw, AGFileRewrites, &rw, false); err != nil {
		return nil, err
	}
	for _, r := range rw {
		if r.Answer == "A" || r.Answer == "AAAA" { // "keep the upstream's answer" markers
			continue
		}
		in.Records = append(in.Records, model.DNSRecord{Name: r.Domain, Type: recordType(r.Answer), Value: r.Answer,
			Enabled: r.Enabled == nil || *r.Enabled})
	}

	var dh AGDHCP
	if _, err := unmarshal(raw, AGFileDHCP, &dh, false); err != nil {
		return nil, err
	}
	if dh.Enabled {
		in.DHCP = true
		if v4 := dh.V4; v4 != nil && v4.RangeStart != "" {
			in.Pools = append(in.Pools, rangePool("dhcp", v4.RangeStart, v4.RangeEnd, v4.SubnetMask, v4.GatewayIP))
		}
	}
	for _, l := range dh.StaticLeases {
		in.Leases = append(in.Leases, model.Lease{IP: l.IP, MAC: l.MAC, Hostname: l.Hostname, Static: true})
	}
	for _, l := range dh.Leases {
		x := model.Lease{IP: l.IP, MAC: l.MAC, Hostname: l.Hostname}
		if t, err := time.Parse(time.RFC3339, l.Expires); err == nil {
			t = t.UTC()
			x.Expires = &t
		}
		in.Leases = append(in.Leases, x)
	}

	// Clients someone named in AdGuard (by address or MAC), and the names
	// AdGuard found itself (reverse DNS, DHCP, hosts files; not WHOIS).
	var cl AGClients
	if _, err := unmarshal(raw, AGFileClients, &cl, false); err != nil {
		return nil, err
	}
	for _, c := range cl.Clients {
		for _, id := range c.IDs {
			switch {
			case model.MustMAC(id) != "":
				in.Names = append(in.Names, model.NameHint{MAC: id, Name: c.Name, Rank: model.NameChosen})
			case isAddr(id):
				in.Names = append(in.Names, model.NameHint{IP: id, Name: c.Name, Rank: model.NameChosen})
			}
		}
	}
	for _, c := range cl.AutoClients {
		switch c.Source {
		case "rdns", "dhcp", "hosts", "etc_hosts":
			if isAddr(c.IP) && c.Name != "" {
				in.Names = append(in.Names, model.NameHint{IP: c.IP, Name: c.Name, Rank: model.NameLease})
			}
		}
	}
	return build(name, KindAdGuard, raw, &in), nil
}

// authHint turns a 401/403 into what to check.
func authHint(err error) error {
	var se *httpx.StatusError
	if asStatus(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
		return fmt.Errorf("%w (check the username and password)", err)
	}
	return err
}
