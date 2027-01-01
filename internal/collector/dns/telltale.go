package dns

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// TelltaleDNS raw files (decision 0170).
const (
	TTFileInfo      = "info.json"      // GET /api/v1/system/info
	TTFileBlocking  = "blocking.json"  // GET /api/v1/blocking
	TTFileUpstreams = "upstreams.json" // GET /api/v1/upstreams
	TTFileRecords   = "records.json"   // GET /api/v1/records
	TTFileClients   = "clients.json"   // GET /api/v1/clients
	TTFileLeases    = "leases.json"    // GET /api/v1/dhcp/leases
)

var ttParts = []struct {
	file, path, part string
	required         bool
}{
	{TTFileInfo, "/api/v1/system/info", "system info", true},
	{TTFileBlocking, "/api/v1/blocking", "blocking", false},
	{TTFileUpstreams, "/api/v1/upstreams", "upstreams", false},
	{TTFileRecords, "/api/v1/records", "local names", false},
	{TTFileClients, "/api/v1/clients?lastSeen=false", "named devices", false}, // with lastSeen it asks every node of a cluster
	{TTFileLeases, "/api/v1/dhcp/leases", "device names", false},
}

// TelltaleWireType is the wire type for a TelltaleDNS raw file.
func TelltaleWireType(file string) any {
	switch file {
	case TTFileInfo:
		return &TTInfo{}
	case TTFileBlocking:
		return &TTItems[TTBlocking]{}
	case TTFileUpstreams:
		return &TTItems[TTUpstream]{}
	case TTFileRecords:
		return &TTItems[TTName]{}
	case TTFileClients:
		return &TTItems[TTClient]{}
	case TTFileLeases:
		return &TTItems[TTLease]{}
	}
	return nil
}

// TTInfo is GET /api/v1/system/info.
type TTInfo struct {
	Version string `json:"version"`
	Node    string `json:"node" scrub:"name"`
}

// TTItems wraps every TelltaleDNS list.
type TTItems[T any] struct {
	Items []T `json:"items"`
}

// TTBlocking is one node's pauses. In a cluster the node asked comes first.
type TTBlocking struct {
	Pauses []struct {
		Group string `json:"group,omitempty" scrub:"name"` // "": everyone
		Until string `json:"until"`                        // RFC 3339
	} `json:"pauses"`
}

// TTUpstream is an upstream server.
type TTUpstream struct {
	Endpoint string `json:"endpoint"` // "tls://9.9.9.9:853"
}

// TTName is a name TelltaleDNS answers itself.
type TTName struct {
	Name    string    `json:"name" scrub:"name"`
	Records TTRecords `json:"records"`
}

// TTRecord is one record of a local name.
type TTRecord struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// TTRecords keeps A, AAAA and CNAME only: a TXT record can hold a secret.
type TTRecords []TTRecord

// UnmarshalJSON drops the other types as they arrive.
func (r *TTRecords) UnmarshalJSON(b []byte) error {
	var all []TTRecord
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*r = TTRecords{}
	for _, x := range all {
		switch x.Type {
		case "A", "AAAA", "CNAME":
			*r = append(*r, x)
		}
	}
	return nil
}

// TTClient is a device someone named.
type TTClient struct {
	Name  string   `json:"name" scrub:"name"`
	Match []string `json:"match"` // IPs, CIDRs, MACs, "id:<client ID>"
}

// TTLease is a device named by the router TelltaleDNS reads, or by mDNS (no MAC).
type TTLease struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname,omitempty" scrub:"name"`
}

// Telltale reads one TelltaleDNS node. GET only, with a read token.
type Telltale struct {
	common
	base string
	hc   *http.Client
	now  func() time.Time
}

// NewTelltale builds the collector from its config entry.
func NewTelltale(c config.TelltaleDNS, log *slog.Logger) (*Telltale, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	token := c.Token
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 10 * time.Second, Auth: func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }})
	if err != nil {
		return nil, err
	}
	return &Telltale{common: common{name: c.Name, kind: KindTelltale, url: u.String()}, base: u.String(), hc: hc,
		now: time.Now}, nil
}

// Collect implements collector.Collector.
func (t *Telltale) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := t.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return t.Parse(raw)
}

// Parse implements collector.Fetcher.
func (t *Telltale) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseTelltale(t.name, raw)
}

// Fetch implements collector.Fetcher.
func (t *Telltale) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	for _, x := range ttParts {
		body, err := httpx.Get(ctx, t.hc, t.base+x.path)
		if err == nil {
			body, err = reencode(body, TelltaleWireType(x.file))
		}
		if err != nil {
			if x.required || ctx.Err() != nil {
				return nil, fmt.Errorf("telltaledns: %s: %w", x.part, err)
			}
			missing = append(missing, x.part+": "+err.Error())
			continue
		}
		raw[x.file] = body
	}
	stamp(raw, t.base, t.now(), missing)
	return raw, nil
}

// ParseTelltale is the registered parser.
func ParseTelltale(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	var si TTInfo
	if _, err := unmarshal(raw, TTFileInfo, &si, true); err != nil {
		return nil, err
	}
	in.Version, in.Hostname, in.DNS = si.Version, si.Node, true

	var bl TTItems[TTBlocking]
	if _, err := unmarshal(raw, TTFileBlocking, &bl, false); err != nil {
		return nil, err
	}
	if len(bl.Items) > 0 {
		in.Blocking = "on"
		for _, p := range bl.Items[0].Pauses {
			if p.Group != "" {
				continue // one group's devices only
			}
			in.Blocking = "off"
			if at, err := time.Parse(time.RFC3339, p.Until); err == nil {
				at = at.UTC().Truncate(time.Second)
				in.BlockingUntil = &at
			}
		}
	}

	var up TTItems[TTUpstream]
	if _, err := unmarshal(raw, TTFileUpstreams, &up, false); err != nil {
		return nil, err
	}
	for _, u := range up.Items {
		in.Upstreams = append(in.Upstreams, u.Endpoint)
	}

	var rs TTItems[TTName]
	if _, err := unmarshal(raw, TTFileRecords, &rs, false); err != nil {
		return nil, err
	}
	for _, n := range rs.Items {
		for _, r := range n.Records {
			in.Records = append(in.Records, model.DNSRecord{Name: n.Name, Type: r.Type, Value: r.Value, Enabled: true})
		}
	}

	var cl TTItems[TTClient]
	if _, err := unmarshal(raw, TTFileClients, &cl, false); err != nil {
		return nil, err
	}
	for _, c := range cl.Items {
		for _, id := range c.Match {
			switch {
			case model.MustMAC(id) != "":
				in.Names = append(in.Names, model.NameHint{MAC: model.MustMAC(id), Name: c.Name, Rank: model.NameChosen})
			case isAddr(id):
				in.Names = append(in.Names, model.NameHint{IP: id, Name: c.Name, Rank: model.NameChosen})
			}
		}
	}

	// TelltaleDNS runs no DHCP server: these are its router's leases and mDNS names, so they only name devices.
	var ls TTItems[TTLease]
	if _, err := unmarshal(raw, TTFileLeases, &ls, false); err != nil {
		return nil, err
	}
	for _, l := range ls.Items {
		if h := clean(l.Hostname); h != "" && isAddr(l.IP) {
			in.Names = append(in.Names, model.NameHint{MAC: model.MustMAC(l.MAC), IP: l.IP, Name: h, Rank: model.NameLease})
		}
	}
	return build(name, KindTelltale, raw, &in), nil
}
