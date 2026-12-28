// Package dns reads DNS and DHCP servers (M15, decision 0030): Pi-hole v6,
// AdGuard Home, Technitium DNS Server, TelltaleDNS and Kea (DHCP only). Each reports the
// server as an observed device (it merges with the guest or device that has
// its address), its port 53 and web UI as service hints (checked, so a
// stopped server raises one alert, on bare metal too), its blocking state as
// a health item, its records, upstreams, pools, leases and reservations
// (model.DNSServer), and name hints that name the devices other sources
// find (never devices of their own).
//
// Every reader parses its answers into one vendor-neutral shape (info), and
// build turns that into the snapshot, so the five behave the same.
package dns

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kinds.
const (
	KindPihole     = "pihole"
	KindAdGuard    = "adguard"
	KindTechnitium = "technitium"
	KindTelltale   = "telltaledns"
	KindKea        = "kea"
)

// Shared raw files.
const (
	FileURL     = "_url.txt"     // the source's URL (where the server is, and its web UI port)
	FileAt      = "_at.txt"      // when it was read (RFC 3339): relative times are made absolute with it
	FileMissing = "_missing.txt" // parts that weren't read: "<part>: <why>"
)

const serverKey = "server"

func init() {
	register(KindPihole, ParsePihole, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Pihole {
			if c.Enabled {
				x, err := NewPihole(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
	register(KindAdGuard, ParseAdGuard, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.AdGuard {
			if c.Enabled {
				x, err := NewAdGuard(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
	register(KindTechnitium, ParseTechnitium, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Technitium {
			if c.Enabled {
				x, err := NewTechnitium(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
	register(KindTelltale, ParseTelltale, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.TelltaleDNS {
			if c.Enabled {
				x, err := NewTelltale(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
	register(KindKea, ParseKea, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Kea {
			if c.Enabled {
				x, err := NewKea(c, log)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", c.Name, err)
				}
				out = append(out, x)
			}
		}
		return out, nil
	})
}

func register(kind string, parse collector.ParseFunc, build func(*config.Config, *slog.Logger) ([]collector.Collector, error)) {
	collector.RegisterParser(kind, parse)
	collector.Register(kind, build)
}

// info is one server's state, vendor-neutral.
type info struct {
	Hostname, Version string

	DNS           bool
	Records       []model.DNSRecord
	Upstreams     []string
	Blocking      string // on | off | failed | ""
	BlockingUntil *time.Time

	DHCP   bool
	Pools  []model.DHCPPool
	Leases []model.Lease

	Names   []model.NameHint // extra hints (AdGuard's named clients)
	Health  []model.Health   // the server's own state beyond blocking (Kea's daemon)
	Missing []string
}

// common is what every reader keeps about its source.
type common struct {
	name, kind string
	url        string
}

func (c *common) Name() string { return c.name }
func (c *common) Kind() string { return c.kind }

// parseBase checks a source URL and returns it without a trailing slash.
func parseBase(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port], got %q", raw)
	}
	return u, nil
}

// stamp records where the source is and when it was read.
func stamp(raw collector.Raw, u string, now time.Time, missing []string) {
	raw[FileURL] = []byte(u + "\n")
	raw[FileAt] = []byte(now.UTC().Format(time.RFC3339) + "\n")
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
}

func readStamp(raw collector.Raw) (u *url.URL, at time.Time, missing []string) {
	u, _ = url.Parse(strings.TrimSpace(string(raw[FileURL])))
	at, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(raw[FileAt])))
	for _, l := range strings.Split(string(raw[FileMissing]), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			missing = append(missing, l)
		}
	}
	return u, at, missing
}

// reencode decodes b into wt and encodes it again (nil: as is).
func reencode(b []byte, wt any) ([]byte, error) {
	if wt == nil {
		return b, nil
	}
	if err := json.Unmarshal(b, wt); err != nil {
		return nil, fmt.Errorf("answer not understood: %w", err)
	}
	return json.Marshal(wt)
}

// unmarshal decodes raw[file] into v; a missing file is an error only when required.
func unmarshal(raw collector.Raw, file string, v any, required bool) (bool, error) {
	b, ok := raw[file]
	if !ok {
		if required {
			return false, fmt.Errorf("%s missing", file)
		}
		return false, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, fmt.Errorf("%s: %w", file, err)
	}
	return true, nil
}

// dockerName is what a container calls itself unless it is given a name: the start of its ID.
var dockerName = regexp.MustCompile(`^[0-9a-f]{12}$`)

// build turns a server's info into its snapshot.
func build(name, kind string, raw collector.Raw, in *info) *collector.Snapshot {
	snap := collector.NewSnapshot(name, kind)
	u, _, missing := readStamp(raw)
	in.Missing = append(missing, in.Missing...)
	for _, m := range in.Missing {
		snap.Warnf("%s", m)
	}

	if dockerName.MatchString(in.Hostname) {
		in.Hostname = ""
	}
	// The server: observed, by the address Rackward reached it at.
	dev := model.Device{Key: serverKey, Kind: model.KindServer, Name: in.Hostname, Hostname: in.Hostname,
		Observed: true, Status: model.StatusUp, Source: kind}
	if dev.Name == "" {
		dev.Name = name
	}
	if u != nil {
		if a, err := netip.ParseAddr(u.Hostname()); err == nil {
			dev.MgmtIP = a.Unmap().String()
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: serverKey, IP: dev.MgmtIP, Source: kind})
		} else if dev.Hostname == "" {
			dev.Hostname = u.Hostname()
		}
	}
	snap.Devices = append(snap.Devices, dev)

	// Port hints: DNS on 53 (TCP: every server here answers it too) and the
	// web UI / API port. They are checked like any service, on bare metal
	// too, so a stopped server is one alert (decision 0030).
	if in.DNS {
		snap.Services = append(snap.Services, model.Service{DeviceKey: serverKey, Name: "DNS", Port: 53, Protocol: "tcp",
			Source: kind})
	}
	if u != nil && kind != KindKea {
		port, _ := strconv.Atoi(u.Port())
		if port == 0 {
			port = map[string]int{"http": 80, "https": 443}[u.Scheme]
		}
		snap.Services = append(snap.Services, model.Service{DeviceKey: serverKey, Port: port, Protocol: u.Scheme, Source: kind})
	}

	// Blocking (Pi-hole, AdGuard, Technitium, TelltaleDNS): off is a warning, a notice
	// when it changes, never an alert.
	health := append([]model.Health(nil), in.Health...)
	if in.Blocking != "" {
		h := model.Health{DeviceKey: serverKey, Kind: model.HealthDNS, Name: "blocking", Status: model.HealthOK, Source: kind}
		switch in.Blocking {
		case "off":
			h.Status, h.Reasons = model.HealthWarning, []string{"blocking is off"}
			if in.BlockingUntil != nil {
				h.Reasons = []string{"blocking is off until " + in.BlockingUntil.Format(time.RFC3339)}
				h.Detail = map[string]any{"until": in.BlockingUntil.Format(time.RFC3339)}
			}
		case "failed":
			h.Status, h.Reasons = model.HealthWarning, []string{"blocking failed to start"}
		}
		health = append(health, h)
	}
	for i := range health {
		health[i].DeviceKey, health[i].Source = serverKey, kind
	}
	snap.Health = health
	if len(health) > 0 || in.Blocking != "" {
		snap.HealthRead = []string{serverKey}
	}

	// Leases: one per address; a reservation and its active lease are one.
	leases := mergeLeases(in.Leases)

	// Name hints: reservations' names were chosen, leases' hostnames
	// announced; a local A/AAAA record names the one address it points at,
	// unless several names point there (a reverse proxy: service names, not
	// the machine's).
	var names []model.NameHint
	for _, l := range leases {
		if l.Hostname == "" || (l.MAC == "" && l.IP == "") {
			continue
		}
		rank := model.NameLease
		if l.Static {
			rank = model.NameChosen
		}
		names = append(names, model.NameHint{MAC: l.MAC, IP: l.IP, Name: l.Hostname, Rank: rank, Source: name})
	}
	perIP := map[string][]string{}
	for _, r := range in.Records {
		if r.Enabled && (r.Type == "A" || r.Type == "AAAA") && !strings.HasPrefix(r.Name, "*") {
			if !slices.Contains(perIP[r.Value], r.Name) {
				perIP[r.Value] = append(perIP[r.Value], r.Name)
			}
		}
	}
	for _, ip := range sortedKeys(perIP) {
		if len(perIP[ip]) == 1 {
			names = append(names, model.NameHint{IP: ip, Name: perIP[ip][0], Rank: model.NameChosen, Source: name})
		}
	}
	for _, h := range in.Names {
		h.Source = name
		names = append(names, h)
	}
	snap.Names = names

	x := model.DNSServer{DeviceKey: serverKey, Kind: kind, Source: name, Version: in.Version, DNS: in.DNS,
		Records: in.Records, Upstreams: in.Upstreams, Blocking: in.Blocking, BlockingUntil: in.BlockingUntil,
		DHCP: in.DHCP, Pools: in.Pools, Leases: leases, Missing: in.Missing}
	if x.Blocking == "failed" {
		x.Blocking = "off"
	}
	sort.SliceStable(x.Records, func(i, j int) bool { return x.Records[i].Key() < x.Records[j].Key() })
	if x.Records == nil {
		x.Records = []model.DNSRecord{}
	}
	if x.Upstreams == nil {
		x.Upstreams = []string{}
	}
	if x.Pools == nil {
		x.Pools = []model.DHCPPool{}
	}
	if x.Leases == nil {
		x.Leases = []model.Lease{}
	}
	snap.DNS = []model.DNSServer{x}
	snap.Sort()
	return snap
}

// mergeLeases folds a reservation and the active lease for the same address
// into one entry (Static, with the lease's expiry), sorted by address.
func mergeLeases(in []model.Lease) []model.Lease {
	byIP := map[string]int{}
	var out []model.Lease
	for _, l := range in {
		l.MAC = model.MustMAC(l.MAC)
		l.Hostname = clean(l.Hostname)
		if _, err := netip.ParseAddr(l.IP); err != nil {
			continue
		}
		if i, ok := byIP[l.IP]; ok {
			o := &out[i]
			o.Static = o.Static || l.Static
			if o.Expires == nil {
				o.Expires = l.Expires
			}
			if o.MAC == "" {
				o.MAC = l.MAC
			}
			if l.Static && l.Hostname != "" {
				o.Hostname = l.Hostname // the name someone chose
			} else if o.Hostname == "" {
				o.Hostname = l.Hostname
			}
			continue
		}
		byIP[l.IP] = len(out)
		out = append(out, l)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, _ := netip.ParseAddr(out[i].IP)
		b, _ := netip.ParseAddr(out[j].IP)
		return a.Less(b)
	})
	return out
}

// clean is a hostname as people would use it, or "" ("*", "?", "-" are no name).
func clean(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "", "*", "?", "-", "unknown":
		return ""
	}
	return s
}

// recordType is A, AAAA or CNAME for an answer (an address or a name).
func recordType(answer string) string {
	if a, err := netip.ParseAddr(answer); err == nil {
		if a.Is4() {
			return "A"
		}
		return "AAAA"
	}
	return "CNAME"
}

// rangePool is a DHCP pool from its first and last address.
func rangePool(name, start, end, mask, gateway string) model.DHCPPool {
	p := model.DHCPPool{Name: name, Start: start, End: end, Gateway: gateway}
	if a, err := netip.ParseAddr(start); err == nil && mask != "" {
		if bits := model.MaskBits(mask); bits > 0 {
			if pf, err := a.Prefix(bits); err == nil {
				p.Subnet = pf.String()
			}
		}
	}
	return p
}

func isAddr(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
}

func asStatus(err error, se **httpx.StatusError) bool { return errors.As(err, se) }

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
