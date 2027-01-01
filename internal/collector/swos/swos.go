// Package swos reads MikroTik switches running SwitchOS through the web UI's
// data files (HTTP digest auth, GET only). SwitchOS has no API and no LLDP;
// see README.md and docs/decisions/0004.
package swos

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "swos"

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.SwOS {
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

// endpoint is one data file. File is the raw/fixture name (no "!").
type endpoint struct {
	Path     string
	File     string
	Required bool
}

var endpoints = []endpoint{
	{"sys.b", "sys.b", true},
	{"link.b", "link.b", true},
	{"!dhost.b", "dhost.b", false},
	{"lacp.b", "lacp.b", false},
	{"sfp.b", "sfp.b", false},
	{"fwd.b", "fwd.b", false},   // M16: per-port VLAN mode, receive filter, default VLAN
	{"vlan.b", "vlan.b", false}, // M16: the VLAN table (members)
}

// Collector reads one SwitchOS switch.
type Collector struct {
	name string
	base string
	hc   *http.Client
}

// New builds a collector from its config entry.
func New(c config.SwOS, log *slog.Logger) (*Collector, error) {
	hc, err := httpx.New(httpx.Options{
		Collector:  c.Name,
		Insecure:   c.Insecure,
		CAFile:     c.CAFile,
		CertSHA256: c.CertSHA256,
		Log:        log,
		Timeout:    10 * time.Second,
		Digest:     &httpx.Credentials{Username: c.Username, Password: c.Password},
	})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/"), hc: hc}, nil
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

// Fetch GETs every data file. Never POSTs: on SwitchOS a POST changes config.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	for _, e := range endpoints {
		body, err := httpx.Get(ctx, c.hc, c.base+"/"+e.Path)
		if err != nil {
			if e.Required || ctx.Err() != nil {
				return nil, err
			}
			missing = append(missing, fmt.Sprintf("%s: %v", e.Path, err))
			continue
		}
		raw[e.File] = body
	}
	// The backup (M20): its secrets are masked here, before it's kept anywhere.
	if body, err := httpx.Get(ctx, c.hc, c.base+"/"+FileBackup); err == nil {
		if masked, _, err := MaskBackup(body); err == nil {
			raw[FileBackup] = masked
		} else {
			missing = append(missing, fmt.Sprintf("%s: %v", FileBackup, err))
		}
	} else if ctx.Err() == nil {
		missing = append(missing, fmt.Sprintf("%s: %v", FileBackup, err))
	}
	if len(missing) > 0 {
		raw["_missing.txt"] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return Parse(c.name, raw)
}

// Parse turns SwitchOS data files into a snapshot. Every error names the
// file and the SwitchOS version (from sys.b).
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	src := Kind

	sysRaw, ok := raw["sys.b"]
	if !ok {
		return nil, errors.New("swos: sys.b missing")
	}
	sys, err := ParseB(sysRaw)
	if err != nil {
		return nil, fmt.Errorf("swos: sys.b: %w", err)
	}
	ver := text(&sys, "ver")
	fail := func(file string, err error) error {
		return fmt.Errorf("swos %s: %s: %w", orUnknown(ver), file, err)
	}

	mac := mac(&sys, "mac")
	dev := model.Device{
		Key:       "self",
		Kind:      model.KindSwitch,
		Name:      text(&sys, "id"),
		Vendor:    "MikroTik",
		Model:     text(&sys, "brd"),
		Serial:    text(&sys, "sid"),
		OS:        "SwOS",
		OSVersion: ver,
		Status:    model.StatusUp,
		Source:    src,
	}
	if mac != "" {
		dev.MACs = []string{mac}
	}
	if v, ok := sys.Get("cip"); ok && v.Kind == KindInt {
		dev.MgmtIP = v.IPv4LE()
	}
	snap.Devices = append(snap.Devices, dev)
	if dev.MgmtIP != "" {
		snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: dev.Key, IP: dev.MgmtIP, Source: src})
	}

	linkRaw, ok := raw["link.b"]
	if !ok {
		return nil, fail("link.b", errors.New("missing"))
	}
	link, err := ParseB(linkRaw)
	if err != nil {
		return nil, fail("link.b", err)
	}
	ports, err := parsePorts(&link)
	if err != nil {
		return nil, fail("link.b", err)
	}

	if b, ok := raw["lacp.b"]; ok {
		lacp, err := ParseB(b)
		if err != nil {
			return nil, fail("lacp.b", err)
		}
		if err := applyLACP(&lacp, ports); err != nil {
			return nil, fail("lacp.b", err)
		}
	} else {
		snap.Warnf("lacp.b not read: LAG membership and LACP partners unknown")
	}
	if b, ok := raw["sfp.b"]; ok {
		sfp, err := ParseB(b)
		if err != nil {
			return nil, fail("sfp.b", err)
		}
		applySFP(&sfp, &link, ports)
	}

	if b, ok := raw["fwd.b"]; ok {
		fwd, err := ParseB(b)
		if err != nil {
			return nil, fail("fwd.b", err)
		}
		var table *Value
		if vb, ok := raw["vlan.b"]; ok {
			v, err := ParseB(vb)
			if err != nil {
				return nil, fail("vlan.b", err)
			}
			table = &v
		}
		if err := applyVLANs(&fwd, table, ports); err != nil {
			return nil, fail("fwd.b", err)
		}
	}

	lags := map[int]bool{}
	for _, p := range ports {
		p.DeviceKey = dev.Key
		p.Source = src
		snap.Interfaces = append(snap.Interfaces, p.Interface)
		if p.lag > 0 {
			lags[p.lag] = true
		}
	}
	for g := range lags {
		lag := model.Interface{DeviceKey: dev.Key, Name: lagName(g), Kind: model.IfBond, OperUp: lagUp(ports, g), Source: src}
		for _, p := range ports { // a LAG carries its members' VLANs (SwOS sets them per port)
			if p.lag == g {
				lag.NativeVLAN, lag.TaggedVLANs, lag.VLANAll = p.NativeVLAN, p.TaggedVLANs, p.VLANAll
				break
			}
		}
		snap.Interfaces = append(snap.Interfaces, lag)
	}

	if b, ok := raw["dhost.b"]; ok {
		hosts, err := ParseB(b)
		if err != nil {
			return nil, fail("dhost.b", err)
		}
		fdb, err := parseHosts(&hosts, len(ports))
		if err != nil {
			return nil, fail("dhost.b", err)
		}
		for _, e := range fdb {
			e.DeviceKey, e.Source = dev.Key, src
			snap.FDB = append(snap.FDB, e)
		}
	} else {
		snap.Warnf("!dhost.b not read: no MAC table, so no inferred links from this switch")
	}
	if err := parseConfig(snap, raw, dev.Key); err != nil {
		return nil, fail(FileBackup, err)
	}
	if m, ok := raw["_missing.txt"]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

type port struct {
	model.Interface
	lag int
}

func portName(i int) string { return fmt.Sprintf("Port%d", i+1) }
func lagName(g int) string  { return fmt.Sprintf("LAG%d", g) }

func lagUp(ports []*port, g int) bool {
	for _, p := range ports {
		if p.lag == g && p.OperUp {
			return true
		}
	}
	return false
}

// speedMbps maps link.b "spd" codes. Only codes confirmed on a real switch are
// listed; anything else is "unknown", never guessed (README).
var speedMbps = map[uint64]int{
	0x03: 10000, // SwOS 2.18, CRS317: 10G links
}

func parsePorts(link *Value) ([]*port, error) {
	spd, ok := link.Get("spd")
	if !ok || spd.Kind != KindArray {
		return nil, errors.New(`no "spd" array (port count unknown)`)
	}
	n := len(spd.Items)
	bit := func(key string, i int) bool {
		v, ok := link.Get(key)
		return ok && v.Kind == KindInt && v.Int&(1<<uint(i)) != 0
	}
	sfpCount, sfpOff := intField(link, "sfp"), intField(link, "sfpo")
	names, _ := link.Get("nm")
	ports := make([]*port, n)
	for i := range n {
		p := &port{Interface: model.Interface{Name: portName(i), PortIndex: i + 1, Kind: model.IfRJ45}}
		switch {
		case bit("qsfp", i):
			p.Kind = model.IfQSFP
		case i >= sfpOff && i < sfpOff+sfpCount:
			p.Kind = model.IfSFP
		}
		p.OperUp = bit("lnk", i)
		if !bit("en", i) {
			p.OperUp = false
		}
		if p.OperUp {
			p.SpeedMbps = speedMbps[spd.Items[i].Int]
		}
		if names != nil && names.Kind == KindArray && i < len(names.Items) {
			p.Label = names.Items[i].Text()
		}
		ports[i] = p
	}
	return ports, nil
}

func intField(v *Value, key string) int {
	f, ok := v.Get(key)
	if !ok || f.Kind != KindInt {
		return 0
	}
	return small(f.Int)
}

// small converts a counter / index / VLAN id; anything absurd becomes -1.
func small(u uint64) int {
	if u > 1<<20 {
		return -1
	}
	return int(u) //nolint:gosec // bounded above
}

func applyLACP(lacp *Value, ports []*port) error {
	grp, ok := lacp.Get("grp")
	if !ok || grp.Kind != KindArray {
		return errors.New(`no "grp" array`)
	}
	macs, _ := lacp.Get("mac")
	for i, p := range ports {
		if i < len(grp.Items) && grp.Items[i].Int > 0 {
			p.lag = small(grp.Items[i].Int)
			p.BondParent = lagName(p.lag)
		}
		if macs != nil && macs.Kind == KindArray && i < len(macs.Items) {
			if m := macs.Items[i].MAC(); model.UsableMAC(m) {
				p.LACPPartner = m
			}
		}
	}
	return nil
}

func applySFP(sfp, link *Value, ports []*port) {
	off := intField(link, "sfpo")
	vnd, _ := sfp.Get("vnd")
	pnr, _ := sfp.Get("pnr")
	typ, _ := sfp.Get("typ")
	tmp, _ := sfp.Get("tmp")
	if vnd == nil || vnd.Kind != KindArray {
		return
	}
	at := func(v *Value, i int) *Value {
		if v == nil || v.Kind != KindArray || i >= len(v.Items) {
			return nil
		}
		return &v.Items[i]
	}
	for i := range vnd.Items {
		pi := off + i
		if pi >= len(ports) {
			break
		}
		vendor := at(vnd, i).Text()
		if vendor == "" {
			continue // empty cage
		}
		d := &model.DOM{Vendor: vendor, Part: at(pnr, i).Text(), Type: at(typ, i).Text()}
		// -128 °C is SwOS's "no reading" (e.g. passive DAC cables).
		if t := at(tmp, i); t != nil && t.Kind == KindInt && t.Signed32() != -128 {
			c := float64(t.Signed32())
			d.TempC = &c
		}
		ports[pi].DOM = d
	}
}

// parseHosts reads !dhost.b. "prt" is the 0-based port index; values ≥ 0x80
// are LAG groups (0x80 + lacp.b "grp"), confirmed on SwOS 2.18 by matching
// the MACs learned there with the LAG's LACP partner.
func parseHosts(v *Value, nports int) ([]model.FDBEntry, error) {
	if v.Kind != KindArray {
		return nil, errors.New("expected a list")
	}
	var out []model.FDBEntry
	for i := range v.Items {
		h := &v.Items[i]
		adr, _ := h.Get("adr")
		m := adr.MAC()
		if m == "" {
			return nil, fmt.Errorf("[%d]: adr is not a MAC", i)
		}
		prt, ok := h.Get("prt")
		if !ok || prt.Kind != KindInt {
			return nil, fmt.Errorf("[%d]: no prt", i)
		}
		var pn string
		switch p := small(prt.Int); {
		case p < 0:
			return nil, fmt.Errorf("[%d]: bad prt %#x", i, prt.Int)
		case p >= 0x80:
			pn = lagName(p - 0x80)
		case p < nports:
			pn = portName(p)
		default:
			return nil, fmt.Errorf("[%d]: prt %#x beyond %d ports", i, p, nports)
		}
		e := model.FDBEntry{Port: pn, MAC: m}
		if vid, ok := h.Get("vid"); ok && vid.Kind == KindInt {
			e.VLAN = small(vid.Int)
		}
		out = append(out, e)
	}
	return out, nil
}

func text(v *Value, key string) string {
	f, _ := v.Get(key)
	return f.Text()
}

func mac(v *Value, key string) string {
	f, _ := v.Get(key)
	return f.MAC()
}

func orUnknown(s string) string {
	if s == "" {
		return "(unknown version)"
	}
	return s
}
