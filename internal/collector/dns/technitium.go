package dns

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Technitium raw files. Each zone's records go in zones/<n>.json and each scope's settings in scopes/<n>.json
// (numbered, so no name is in a file name).
const (
	TFileSettings = "settings.json" // GET /api/settings/get
	TFileZones    = "zones.json"    // GET /api/zones/list
	TFileScopes   = "scopes.json"   // GET /api/dhcp/scopes/list
	TFileLeases   = "leases.json"   // GET /api/dhcp/leases/list
	TZoneDir      = "zones/"
	TScopeDir     = "scopes/" // GET /api/dhcp/scopes/get
)

// maxZones bounds the zones whose records are read per cycle, maxScopes the DHCP scopes.
const (
	maxZones  = 20
	maxScopes = 20
)

// TechnitiumWireType is the wire type for a Technitium raw file.
func TechnitiumWireType(file string) any {
	switch {
	case file == TFileSettings:
		return &TResponse[TSettings]{}
	case file == TFileZones:
		return &TResponse[TZones]{}
	case file == TFileScopes:
		return &TResponse[TScopes]{}
	case file == TFileLeases:
		return &TResponse[TLeases]{}
	case strings.HasPrefix(file, TZoneDir):
		return &TResponse[TRecords]{}
	case strings.HasPrefix(file, TScopeDir):
		return &TResponse[TScope]{}
	}
	return nil
}

// Technitium reads one Technitium DNS Server. GET only; the token goes in
// the query string (as its API expects), never in a log or an error.
type Technitium struct {
	common
	base  string
	token string
	hc    *http.Client
	now   func() time.Time
}

// NewTechnitium builds the collector from its config entry.
func NewTechnitium(c config.Technitium, log *slog.Logger) (*Technitium, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second})
	if err != nil {
		return nil, err
	}
	return &Technitium{common: common{name: c.Name, kind: KindTechnitium, url: u.String()}, base: u.String(),
		token: c.Token, hc: hc, now: time.Now}, nil
}

// Collect implements collector.Collector.
func (t *Technitium) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := t.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return t.Parse(raw)
}

// Parse implements collector.Fetcher.
func (t *Technitium) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseTechnitium(t.name, raw)
}

// get GETs one API path and checks Technitium's own status (its errors come
// with HTTP 200).
func (t *Technitium) get(ctx context.Context, path string, q url.Values, file string) ([]byte, error) {
	if q == nil {
		q = url.Values{}
	}
	q.Set("token", t.token)
	body, err := httpx.Get(ctx, t.hc, t.base+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	var st struct {
		Status       string `json:"status"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := json.Unmarshal(body, &st); err != nil {
		return nil, fmt.Errorf("answer not understood: %w", err)
	}
	switch st.Status {
	case "ok":
	case "invalid-token":
		return nil, fmt.Errorf("token refused (expired or wrong)")
	default:
		msg := st.ErrorMessage
		if msg == "" {
			msg = "status " + st.Status
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return reencode(body, TechnitiumWireType(file))
}

// Fetch implements collector.Fetcher. Settings are required; zones, DHCP
// scopes and leases are optional (a user may not have View on them).
func (t *Technitium) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	body, err := t.get(ctx, "/api/settings/get", nil, TFileSettings)
	if err != nil {
		return nil, fmt.Errorf("technitium: settings: %w", err)
	}
	raw[TFileSettings] = body
	for _, x := range []struct{ file, path, part string }{
		{TFileZones, "/api/zones/list", "zones (give the user View on Zones)"},
		{TFileScopes, "/api/dhcp/scopes/list", "dhcp scopes (give the user View on DHCP Server)"},
		{TFileLeases, "/api/dhcp/leases/list", "dhcp leases (give the user View on DHCP Server)"},
	} {
		b, err := t.get(ctx, x.path, nil, x.file)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			missing = append(missing, x.part+": "+err.Error())
			continue
		}
		raw[x.file] = b
	}
	// Records of the local zones (the ones people put their names in).
	var zs TResponse[TZones]
	_ = json.Unmarshal(raw[TFileZones], &zs)
	n := 0
	for _, z := range zs.Response.Zones {
		if !localZone(z.Name, z.Type, z.Internal, z.Disabled) {
			continue
		}
		if n++; n > maxZones {
			missing = append(missing, fmt.Sprintf("records: only the first %d zones are read", maxZones))
			break
		}
		q := url.Values{"domain": {z.Name}, "zone": {z.Name}, "listZone": {"true"}}
		file := TZoneDir + strconv.Itoa(n) + ".json"
		b, err := t.get(ctx, "/api/zones/records/get", q, file)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			missing = append(missing, "records of "+z.Name+": "+err.Error())
			continue
		}
		raw[file] = b
	}
	var sc TResponse[TScopes]
	_ = json.Unmarshal(raw[TFileScopes], &sc)
	n = 0
	for _, x := range sc.Response.Scopes {
		if !x.Enabled {
			continue
		}
		if n++; n > maxScopes {
			missing = append(missing, fmt.Sprintf("reservations: only the first %d scopes are read", maxScopes))
			break
		}
		file := TScopeDir + strconv.Itoa(n) + ".json"
		b, err := t.get(ctx, "/api/dhcp/scopes/get", url.Values{"name": {x.Name}}, file)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			missing = append(missing, "reservations of "+x.Name+": "+err.Error())
			continue
		}
		raw[file] = b
	}
	stamp(raw, t.base, t.now(), missing)
	return raw, nil
}

// localZone: a primary zone someone made (not built in, not a reverse zone).
func localZone(name, typ string, internal, disabled bool) bool {
	n := strings.ToLower(strings.TrimSuffix(name, "."))
	return typ == "Primary" && !internal && !disabled && !strings.HasSuffix(n, ".arpa") && n != "localhost"
}

// ParseTechnitium is the registered parser.
func ParseTechnitium(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	var st TResponse[TSettings]
	if _, err := unmarshal(raw, TFileSettings, &st, true); err != nil {
		return nil, err
	}
	s := st.Response
	in.Version, in.DNS, in.Upstreams = s.Version, true, s.Forwarders
	in.Hostname = s.DNSServerDomain
	in.Blocking = "off"
	if s.EnableBlocking {
		in.Blocking = "on"
	}
	if t, err := time.Parse(time.RFC3339, s.TemporaryDisableBlockingTil); err == nil && s.TemporaryDisableBlockingTil != "" {
		t = t.UTC()
		in.Blocking, in.BlockingUntil = "off", &t
	}

	for _, f := range raw.Files() {
		if !strings.HasPrefix(f, TZoneDir) {
			continue
		}
		var rs TResponse[TRecords]
		if _, err := unmarshal(raw, f, &rs, true); err != nil {
			return nil, err
		}
		for _, r := range rs.Response.Records {
			v := r.RData.IPAddress
			switch r.Type {
			case "A", "AAAA":
			case "CNAME":
				v = r.RData.CNAME
			default:
				continue
			}
			in.Records = append(in.Records, model.DNSRecord{Name: r.Name, Type: r.Type, Value: v, Enabled: !r.Disabled})
		}
	}

	var sc TResponse[TScopes]
	if _, err := unmarshal(raw, TFileScopes, &sc, false); err != nil {
		return nil, err
	}
	scopes := map[string]TScope{}
	for _, f := range raw.Files() {
		if !strings.HasPrefix(f, TScopeDir) {
			continue
		}
		var one TResponse[TScope]
		if _, err := unmarshal(raw, f, &one, true); err != nil {
			return nil, err
		}
		scopes[one.Response.Name] = one.Response
	}
	for _, x := range sc.Response.Scopes {
		if x.Enabled {
			in.DHCP = true
			in.Pools = append(in.Pools, rangePool(x.Name, x.StartingAddress, x.EndingAddress, x.SubnetMask, scopes[x.Name].RouterAddress))
		}
	}
	var ls TResponse[TLeases]
	if _, err := unmarshal(raw, TFileLeases, &ls, false); err != nil {
		return nil, err
	}
	for _, l := range ls.Response.Leases {
		x := model.Lease{Network: l.Scope, IP: l.Address, MAC: l.HardwareAddress, Hostname: l.HostName,
			Static: l.Type == "Reserved"}
		if t, err := time.Parse(time.RFC3339, l.LeaseExpires); err == nil && !x.Static {
			t = t.UTC()
			x.Expires = &t
		}
		in.Leases = append(in.Leases, x)
	}
	// A reservation nobody uses right now isn't in the lease list.
	for _, name := range sortedKeys(scopes) {
		for _, r := range scopes[name].ReservedLeases {
			if !slices.ContainsFunc(in.Leases, func(l model.Lease) bool {
				return l.Static && l.Network == name && l.IP == r.Address
			}) {
				in.Leases = append(in.Leases, model.Lease{Network: name, IP: r.Address, MAC: r.HardwareAddress, Hostname: r.HostName, Static: true})
			}
		}
	}
	return build(name, KindTechnitium, raw, &in), nil
}
