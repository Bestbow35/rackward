// Package snmp reads any device that answers SNMP v1, v2c or v3: IF-MIB
// (ports), LLDP-MIB (neighbours), BRIDGE-MIB / Q-BRIDGE-MIB (MAC table,
// VLANs), ENTITY-MIB (model, serial) and IEEE8023-LAG-MIB (LAG members,
// LACP partner). Read-only: only GET, GETNEXT and GETBULK requests are ever
// sent. See README.md and docs/decisions/0017.
package snmp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "snmp"

// Raw file names: the read (see walk.go) and the address it was read from
// (an IP there is the device's management address).
const (
	WalkFile   = "walk.txt"
	TargetFile = "target.txt"
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.SNMP {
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

// Per-request limits. The whole read is bounded by the cycle's ctx.
const (
	requestTimeout = 3 * time.Second
	retries        = 1
	maxRepetitions = 25
)

// Collector reads one SNMP agent.
type Collector struct {
	name string
	host string
	port uint16
	cfg  config.SNMP

	quiet quietVLANs           // cisco.go
	wan   atomic.Int64         // ifIndex of the last default route (keepWAN)
	macs  atomic.Pointer[Walk] // the last MAC table that held still (steadyMACs)
}

// New builds a collector from its config entry.
func New(c config.SNMP, _ *slog.Logger) (*Collector, error) {
	host, port, err := splitTarget(c.Target)
	if err != nil {
		return nil, err
	}
	if _, err := params(c); err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, host: host, port: port, cfg: c}, nil
}

// splitTarget accepts "host", "host:port" and "[v6]:port" (default port 161).
func splitTarget(t string) (string, uint16, error) {
	t = strings.TrimSpace(t)
	if t == "" {
		return "", 0, errors.New("snmp: target is empty")
	}
	if h, p, err := net.SplitHostPort(t); err == nil {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return "", 0, fmt.Errorf("snmp: bad port in target %q", t)
		}
		return h, uint16(n), nil
	}
	return strings.Trim(t, "[]"), 161, nil
}

// params turns the config entry into gosnmp settings (no connection yet).
func params(c config.SNMP) (*gosnmp.GoSNMP, error) {
	g := &gosnmp.GoSNMP{
		Timeout:        requestTimeout,
		Retries:        retries,
		MaxRepetitions: maxRepetitions,
		MaxOids:        gosnmp.MaxOids,
	}
	switch strings.ToLower(c.Version) {
	case "v1":
		g.Version, g.Community = gosnmp.Version1, c.Community
	case "", "v2c":
		g.Version, g.Community = gosnmp.Version2c, c.Community
	case "v3":
		g.Version = gosnmp.Version3
		g.SecurityModel = gosnmp.UserSecurityModel
		usm := &gosnmp.UsmSecurityParameters{UserName: c.Username,
			AuthenticationProtocol: gosnmp.NoAuth, PrivacyProtocol: gosnmp.NoPriv}
		g.MsgFlags = gosnmp.NoAuthNoPriv
		if c.AuthProtocol != "" {
			p, ok := authProtocols[strings.ToUpper(c.AuthProtocol)]
			if !ok {
				return nil, fmt.Errorf("snmp: unknown auth_protocol %q", c.AuthProtocol)
			}
			usm.AuthenticationProtocol, usm.AuthenticationPassphrase = p, c.AuthPassword
			g.MsgFlags = gosnmp.AuthNoPriv
		}
		if c.PrivProtocol != "" {
			p, ok := privProtocols[strings.ToUpper(c.PrivProtocol)]
			if !ok {
				return nil, fmt.Errorf("snmp: unknown priv_protocol %q", c.PrivProtocol)
			}
			usm.PrivacyProtocol, usm.PrivacyPassphrase = p, c.PrivPassword
			g.MsgFlags = gosnmp.AuthPriv
		}
		g.SecurityParameters = usm
	default:
		return nil, fmt.Errorf("snmp: unknown version %q", c.Version)
	}
	return g, nil
}

var authProtocols = map[string]gosnmp.SnmpV3AuthProtocol{
	"MD5": gosnmp.MD5, "SHA": gosnmp.SHA, "SHA224": gosnmp.SHA224, "SHA256": gosnmp.SHA256,
	"SHA384": gosnmp.SHA384, "SHA512": gosnmp.SHA512,
}

var privProtocols = map[string]gosnmp.SnmpV3PrivProtocol{
	"DES": gosnmp.DES, "AES": gosnmp.AES, "AES192": gosnmp.AES192, "AES256": gosnmp.AES256,
	"AES192C": gosnmp.AES192C, "AES256C": gosnmp.AES256C,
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
	return Parse(c.name, raw)
}

// Fetch walks every subtree in walkRoots (plus the vendor's, by sysObjectID).
// The system group must answer; a timeout later fails the read (the agent
// stopped answering), any other error on one subtree is a warning.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	g, err := params(c.cfg)
	if err != nil {
		return nil, err
	}
	g.Target, g.Port, g.Context = c.host, c.port, ctx
	if err := g.Connect(); err != nil {
		return nil, fmt.Errorf("snmp %s: %w", c.host, err)
	}
	defer func() { _ = g.Conn.Close() }()

	w := Walk{}
	var problems []string
	walkInto := func(dst Walk, root string) error {
		fn := func(p gosnmp.SnmpPDU) error {
			if v, ok := fromPDU(p); ok {
				dst[p.Name] = v
			}
			return nil
		}
		r := walkRoot(root)
		if g.Version == gosnmp.Version1 {
			return g.Walk(r, fn)
		}
		return g.BulkWalk(r, fn)
	}
	walk := func(root string) error { return walkInto(w, root) }
	for i, root := range walkRoots {
		err := walk(root)
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case i == 0:
			return nil, fmt.Errorf("snmp %s: no answer to the system group: %w", c.host, err)
		case isTimeout(err):
			return nil, fmt.Errorf("snmp %s: stopped answering at %s: %w", c.host, root, err)
		default:
			problems = append(problems, fmt.Sprintf("%s: %v", root, err))
		}
		if i == 0 {
			if _, ok := w[sysDescr]; !ok {
				return nil, fmt.Errorf("snmp %s: the agent answered without sysDescr", c.host)
			}
		}
	}
	more := func(roots []string) error { // what a vendor adds: a problem there never fails the read
		for _, root := range roots {
			if err := walk(root); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				problems = append(problems, fmt.Sprintf("%s: %v", root, err))
			}
		}
		return nil
	}
	if err := more(arpRoots); err != nil {
		return nil, err
	}
	c.keepWAN(w)
	oid := w[sysObjectID].Str
	health := collector.HealthDue(ctx, c.name)
	for ent, roots := range vendorRoots {
		if oid != ent && !strings.HasPrefix(oid, ent+".") {
			continue
		}
		if health {
			roots = append(append([]string(nil), roots...), vendorHealthRoots[ent]...)
		}
		if err := more(roots); err != nil {
			return nil, err
		}
	}
	if oid == fortiSwitch || strings.HasPrefix(oid, fortiSwitch+".") {
		problem, err := c.steadyMACs(ctx, w, walkInto)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			problems = append(problems, problem)
		}
	}
	if isCisco(oid) { // the Wi-Fi tables only once the walk so far says there are any
		if err := more(append([]string{bsnAPName}, ciscoRoots...)); err != nil {
			return nil, err
		}
		if err := more(ciscoWiFiRoots(w)); err != nil {
			return nil, err
		}
	}
	problems = append(problems, fetchPower(ctx, g, w, walk)...)
	raw := collector.Raw{}
	problems = append(problems, fetchVLANs(ctx, g, w, raw, &c.quiet, walkInto)...)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	raw[WalkFile], raw[TargetFile] = w.Encode(), []byte(c.host+"\n")
	if len(problems) > 0 {
		raw["_missing.txt"] = []byte(strings.Join(problems, "\n") + "\n")
	}
	return raw, nil
}

// keepWAN fills in the default route's interface as last seen when there is
// none: with the internet down, the provider's side is still the provider's.
func (c *Collector) keepWAN(w Walk) {
	if n, ok := w[ipRouteDefaultIf].Number(); ok {
		c.wan.Store(n)
	} else if n := c.wan.Load(); n > 0 {
		w[ipRouteDefaultIf] = Value{Type: 'i', Int: n}
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout() || strings.Contains(strings.ToLower(err.Error()), "timeout")
}

// fromPDU converts a varbind; "no such object/instance" and end-of-view
// markers are dropped.
func fromPDU(p gosnmp.SnmpPDU) (Value, bool) {
	switch p.Type {
	case gosnmp.OctetString, gosnmp.BitString, gosnmp.Opaque:
		b, _ := p.Value.([]byte)
		return Value{Type: 'x', Bytes: append([]byte(nil), b...)}, true
	case gosnmp.Integer:
		n, ok := p.Value.(int)
		return Value{Type: 'i', Int: int64(n)}, ok
	case gosnmp.Counter32, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Uinteger32, gosnmp.Counter64:
		return Value{Type: 'u', Uint: gosnmp.ToBigInt(p.Value).Uint64()}, true
	case gosnmp.ObjectIdentifier:
		s, ok := p.Value.(string)
		return Value{Type: 'o', Str: s}, ok
	case gosnmp.IPAddress:
		s, ok := p.Value.(string)
		return Value{Type: 'a', Str: s}, ok
	}
	return Value{}, false
}
