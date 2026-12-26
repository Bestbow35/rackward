// Package nut reads a Network UPS Tools server (upsd, port 3493) for M21
// (decision 0036): every UPS (or PDU) it serves, its status, battery,
// runtime, load and watts, and the machines that watch it to shut down.
//
// Read-only: only LIST UPS, LIST VAR, LIST CLIENT, GET VAR and LOGOUT are
// ever sent (allowed); no login, no SET, INSTCMD or FSD. upsd answers these
// without an account.
package nut

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/powerx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "nut"

// DefaultPort is upsd's port.
const DefaultPort = "3493"

// Raw files.
const (
	FileUPS     = "ups.txt"    // LIST UPS
	FileTarget  = "target.txt" // the address read
	FileMissing = "_missing.txt"
)

// VarsFile is a UPS's LIST VAR answer; ClientsFile its LIST CLIENT answer.
func VarsFile(ups string) string    { return path.Join("vars", ups+".txt") }
func ClientsFile(ups string) string { return path.Join("clients", ups+".txt") }

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.NUT {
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

const (
	dialTimeout = 5 * time.Second
	readTimeout = 10 * time.Second
	maxLines    = 5000
)

// Collector reads one upsd.
type Collector struct {
	name, addr string
	log        *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.NUT, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	t := strings.TrimSpace(c.Target)
	if t == "" {
		return nil, errors.New("nut: target is empty")
	}
	if _, _, err := net.SplitHostPort(t); err != nil {
		t = net.JoinHostPort(strings.Trim(t, "[]"), DefaultPort)
	}
	return &Collector{name: c.Name, addr: t, log: log}, nil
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

// allowed are the only commands ever written to upsd.
func allowed(cmd string) bool {
	for _, p := range []string{"LIST UPS", "LIST VAR ", "LIST CLIENT ", "GET VAR "} {
		if cmd == p || strings.HasPrefix(cmd, p) && p[len(p)-1] == ' ' {
			return true
		}
	}
	return cmd == "LOGOUT"
}

type conn struct {
	c  net.Conn
	r  *bufio.Reader
	ct context.Context
}

func (c *Collector) dial(ctx context.Context) (*conn, error) {
	d := net.Dialer{Timeout: dialTimeout}
	nc, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return nil, fmt.Errorf("nut %s: %w", c.addr, err)
	}
	return &conn{c: nc, r: bufio.NewReader(nc), ct: ctx}, nil
}

func (k *conn) close() {
	_ = k.send("LOGOUT")
	_ = k.c.Close()
}

func (k *conn) send(cmd string) error {
	if !allowed(cmd) || strings.ContainsAny(cmd, "\r\n") {
		return fmt.Errorf("nut: refusing to send %q (read-only)", cmd)
	}
	dl := time.Now().Add(readTimeout)
	if d, ok := k.ct.Deadline(); ok && d.Before(dl) {
		dl = d
	}
	_ = k.c.SetDeadline(dl)
	_, err := k.c.Write([]byte(cmd + "\n"))
	return err
}

// list sends a LIST command and returns its answer lines (BEGIN … END
// included), or the ERR line as an error.
func (k *conn) list(cmd string) ([]byte, error) {
	if err := k.send(cmd); err != nil {
		return nil, err
	}
	var b strings.Builder
	for n := 0; n < maxLines; n++ {
		line, err := k.r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if n == 0 && strings.HasPrefix(line, "ERR ") {
			return nil, fmt.Errorf("%s: %s", cmd, line)
		}
		b.WriteString(line + "\n")
		if strings.HasPrefix(line, "END LIST") {
			return []byte(b.String()), nil
		}
	}
	return nil, fmt.Errorf("%s: answer too long", cmd)
}

// Fetch lists the UPSes, then each one's variables and clients. The UPS
// list and every UPS's variables must answer; a client list upsd refuses
// (older versions) is only missing.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	k, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer k.close()
	raw := collector.Raw{FileTarget: []byte(c.addr + "\n")}
	b, err := k.list("LIST UPS")
	if err != nil {
		return nil, fmt.Errorf("nut %s: %w", c.addr, err)
	}
	raw[FileUPS] = b
	var missing []string
	for _, u := range parseList(b, "UPS") {
		name := u[0]
		if !validName(name) {
			continue
		}
		v, err := k.list("LIST VAR " + name)
		if err != nil {
			return nil, fmt.Errorf("nut %s: %w", c.addr, err)
		}
		raw[VarsFile(name)] = v
		if cl, err := k.list("LIST CLIENT " + name); err == nil {
			raw[ClientsFile(name)] = cl
		} else {
			missing = append(missing, fmt.Sprintf("clients of %s: %v", name, err))
		}
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

// WatchPower implements collector.PowerWatcher: every UPS's ups.status.
func (c *Collector) WatchPower(ctx context.Context) (string, error) {
	k, err := c.dial(ctx)
	if err != nil {
		return "", err
	}
	defer k.close()
	b, err := k.list("LIST UPS")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, u := range parseList(b, "UPS") {
		if !validName(u[0]) {
			continue
		}
		if err := k.send("GET VAR " + u[0] + " ups.status"); err != nil {
			return "", err
		}
		line, err := k.r.ReadString('\n')
		if err != nil {
			return "", err
		}
		out.WriteString(strings.TrimSpace(line) + ";")
	}
	return out.String(), nil
}

// validName: NUT UPS names are short words; anything else isn't sent back.
func validName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.", r)
		if !ok {
			return false
		}
	}
	return true
}

// parseList returns each "<what> …" line's words after <what> (quoted values
// unquoted), e.g. "VAR ups battery.charge "100"" → [ups battery.charge 100].
func parseList(b []byte, what string) [][]string {
	var out [][]string
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, what+" ") {
			continue
		}
		if w := words(strings.TrimPrefix(line, what+" ")); len(w) > 0 { // a line without a name is no entry
			out = append(out, w)
		}
	}
	return out
}

// words splits a NUT line: spaces separate, "…" quotes (with \" and \\).
func words(s string) []string {
	var out []string
	var cur strings.Builder
	in, esc, quoted := false, false, false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && in:
			esc = true
		case r == '"':
			in, quoted = !in, true
		case r == ' ' && !in:
			if cur.Len() > 0 || quoted {
				out = append(out, cur.String())
			}
			cur.Reset()
			quoted = false
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 || quoted {
		out = append(out, cur.String())
	}
	return out
}

// Parse turns the raw answers into one device per UPS with its reading and
// health items. Pure.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	b, ok := raw[FileUPS]
	if !ok {
		return nil, errors.New("nut: " + FileUPS + " missing")
	}
	snap := collector.NewSnapshot(name, Kind)
	host := strings.TrimSpace(string(raw[FileTarget]))
	for _, u := range parseList(b, "UPS") {
		ups := u[0]
		desc := ""
		if len(u) > 1 {
			desc = u[1]
		}
		vb, ok := raw[VarsFile(ups)]
		if !ok {
			snap.Warnf("no variables for %s", ups)
			continue
		}
		vars := map[string]string{}
		for _, v := range parseList(vb, "VAR") {
			if len(v) >= 3 {
				vars[v[1]] = v[2]
			}
		}
		var clients []string
		for _, c := range parseList(raw[ClientsFile(ups)], "CLIENT") {
			if len(c) >= 2 {
				if ip, err := netipParse(c[1]); err == nil {
					clients = append(clients, ip)
				}
			}
		}
		dev, p := upsDevice(ups, desc, host, vars)
		p.Clients = clients
		snap.Devices = append(snap.Devices, dev)
		snap.Power = append(snap.Power, p)
		if p.Kind == model.PowerUPS {
			bat := map[string]any{}
			if d := firstVar(vars, "battery.date", "battery.mfr.date"); d != "" {
				bat["replaced"] = d
			}
			for _, h := range powerx.UPSHealth(p, bat) {
				h.Source = Kind
				snap.Health = append(snap.Health, h)
			}
			snap.HealthRead = append(snap.HealthRead, dev.Key)
		}
	}
	if m, ok := raw[FileMissing]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

func netipParse(s string) (string, error) {
	ip := net.ParseIP(strings.Trim(s, "[]"))
	if ip == nil {
		return "", fmt.Errorf("not an address: %q", s)
	}
	return ip.String(), nil
}

func firstVar(vars map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(vars[k]); v != "" && !strings.EqualFold(v, "unknown") {
			return v
		}
	}
	return ""
}

func num(vars map[string]string, keys ...string) *float64 {
	for _, k := range keys {
		if f, err := strconv.ParseFloat(strings.TrimSpace(vars[k]), 64); err == nil {
			return model.F(f)
		}
	}
	return nil
}

// upsDevice builds a UPS's device and reading from its NUT variables.
func upsDevice(ups, desc, host string, vars map[string]string) (model.Device, model.PowerInfo) {
	kind := model.PowerUPS
	if strings.EqualFold(vars["device.type"], "pdu") {
		kind = model.PowerPDU
	}
	dev := model.Device{
		Key:       "ups/" + ups,
		Kind:      model.KindOther,
		Name:      ups,
		Vendor:    firstVar(vars, "device.mfr", "ups.mfr"),
		Model:     firstVar(vars, "device.model", "ups.model"),
		Serial:    firstVar(vars, "device.serial", "ups.serial"),
		OSVersion: firstVar(vars, "ups.firmware"),
		Status:    model.StatusUp,
		Source:    Kind,
	}
	if dev.Model == "" && desc != "" && !strings.EqualFold(desc, "description unavailable") {
		dev.Model = desc
	}
	p := model.PowerInfo{DeviceKey: dev.Key, Kind: kind, Name: ups, Vendor: dev.Vendor, Model: dev.Model,
		Via: "NUT on " + host}
	p.ChargePct = num(vars, "battery.charge")
	p.RuntimeS = num(vars, "battery.runtime")
	p.LowRuntimeS = num(vars, "battery.runtime.low")
	p.LoadPct = num(vars, "ups.load")
	p.Watts = num(vars, "ups.realpower", "input.realpower", "outlet.realpower")
	p.RatedW = num(vars, "ups.realpower.nominal")
	p.VoltsIn = num(vars, "input.voltage")
	p.VoltsOut = num(vars, "output.voltage")
	p.Amps = num(vars, "output.current", "input.current")
	p.TempC = num(vars, "battery.temperature", "ups.temperature")
	if e := num(vars, "input.realpower.energy", "outlet.energy"); e != nil {
		p.EnergyKWh = model.F(*e / 1000) // Wh
	}
	p.TestResult = strings.ToLower(firstVar(vars, "ups.test.result"))
	if strings.Contains(p.TestResult, "fail") {
		p.TestResult = "failed"
	} else if strings.Contains(p.TestResult, "pass") || strings.Contains(p.TestResult, "ok") {
		p.TestResult = "passed"
	}
	st := strings.Fields(vars["ups.status"])
	p.Flags = st
	p.State = model.UPSUnknown
	for _, f := range st {
		switch f {
		case "OL":
			if p.State == model.UPSUnknown {
				p.State = model.UPSOnline
			}
		case "OB":
			p.State = model.UPSOnBattery
		case "BYPASS":
			if p.State != model.UPSOnBattery {
				p.State = model.UPSBypass
			}
		case "OFF":
			p.State = model.UPSOff
		case "LB", "FSD":
			p.LowBattery = true
		case "RB":
			p.Replace = true
		case "OVER":
			p.Overload = true
		}
	}
	if kind == model.PowerPDU {
		p.State = ""
	}
	for i := 1; i <= 64; i++ {
		pre := "outlet." + strconv.Itoa(i) + "."
		if _, ok := vars[pre+"id"]; !ok && vars[pre+"desc"] == "" && vars[pre+"status"] == "" {
			continue
		}
		o := model.Outlet{ID: strconv.Itoa(i), Name: vars[pre+"desc"], Watts: num(vars, pre+"realpower")}
		switch strings.ToLower(vars[pre+"status"]) {
		case "on":
			on := true
			o.On = &on
		case "off":
			on := false
			o.On = &on
		}
		p.Outlets = append(p.Outlets, o)
	}
	return dev, p
}
