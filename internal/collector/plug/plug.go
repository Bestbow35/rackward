// Package plug reads one smart plug over its local HTTP API (M21, decision
// 0036): Shelly (Gen1 /status, Gen2+ RPC) or Tasmota (Status 0). It reports
// the plug as a device and what it measures: watts, relay on/off, energy.
//
// Read-only: Shelly is read with GET /shelly, /status, /rpc/Shelly.GetDeviceInfo
// and /rpc/Shelly.GetStatus; Tasmota with the one command "Status 0" (its
// /cm endpoint runs commands, so the exact query is fixed in code and nothing
// else is ever sent).
package plug

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "smartplug"

// Raw files.
const (
	FileShelly     = "shelly.json"                   // Shelly: identity (both generations)
	FileStatus1    = "status.json"                   // Shelly Gen1
	FileDeviceInfo = "rpc/Shelly.GetDeviceInfo.json" // Shelly Gen2+
	FileStatus2    = "rpc/Shelly.GetStatus.json"     // Shelly Gen2+
	FileTasmota    = "tasmota/status0.json"          // Tasmota: Status 0
	FileTarget     = "target.txt"
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.SmartPlug {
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

const callTimeout = 8 * time.Second

// Collector reads one plug.
type Collector struct {
	name, base, typ string
	user, pass      string
	host            string
	basic, digest   *http.Client
}

// New builds a collector from its config entry.
func New(c config.SmartPlug, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("smartplug: bad address %q", c.URL)
	}
	user := c.Username
	if user == "" && c.Password != "" {
		user = "admin"
	}
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, Log: log, Timeout: callTimeout}
	basic := o
	if c.Password != "" {
		basic.Auth = func(r *http.Request) { r.SetBasicAuth(user, c.Password) }
	}
	bc, err := httpx.New(basic)
	if err != nil {
		return nil, err
	}
	dig := o
	if c.Password != "" {
		dig.Digest = &httpx.Credentials{Username: user, Password: c.Password}
	}
	dc, err := httpx.New(dig)
	if err != nil {
		return nil, err
	}
	typ := c.Type
	if typ == "" {
		typ = "auto"
	}
	return &Collector{name: c.Name, base: u.String(), typ: typ, user: c.Username, pass: c.Password,
		host: u.Hostname(), basic: bc, digest: dc}, nil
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

func (c *Collector) get(ctx context.Context, hc *http.Client, p string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return httpx.Get(ctx, hc, c.base+p)
}

// Fetch reads the plug: Shelly first (auto), else Tasmota.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{FileTarget: []byte(c.host + "\n")}
	if c.typ == "auto" || c.typ == "shelly" {
		b, err := c.get(ctx, c.basic, "/shelly")
		if err == nil && json.Valid(b) {
			raw[FileShelly] = b
			var id struct {
				Gen int `json:"gen"`
			}
			_ = json.Unmarshal(b, &id)
			if id.Gen >= 2 {
				for _, f := range []string{FileDeviceInfo, FileStatus2} {
					b, err := c.get(ctx, c.digest, "/"+strings.TrimSuffix(f, ".json"))
					if err != nil {
						return nil, fmt.Errorf("shelly: %w", err)
					}
					raw[f] = b
				}
				return raw, nil
			}
			b, err := c.get(ctx, c.basic, "/status")
			if err != nil {
				return nil, fmt.Errorf("shelly: %w", err)
			}
			raw[FileStatus1] = b
			return raw, nil
		}
		if c.typ == "shelly" || ctx.Err() != nil {
			return nil, fmt.Errorf("shelly: %w", errOr(err, "not a Shelly answer"))
		}
	}
	q := url.Values{"cmnd": {"Status 0"}}
	if c.pass != "" {
		q.Set("user", firstNonEmpty(c.user, "admin"))
		q.Set("password", c.pass)
	}
	b, err := c.get(ctx, c.basic, "/cm?"+strings.ReplaceAll(q.Encode(), "+", "%20"))
	if err != nil {
		return nil, fmt.Errorf("tasmota: %w", err)
	}
	if !json.Valid(b) {
		return nil, errors.New("tasmota: not a Tasmota answer (and not a Shelly)")
	}
	raw[FileTasmota] = b
	return raw, nil
}

func errOr(err error, s string) error {
	if err != nil {
		return err
	}
	return errors.New(s)
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// Parse turns the raw answers into the plug's device and reading. Pure.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	dev := model.Device{Key: "plug", Kind: model.KindOther, Status: model.StatusUp, Source: Kind}
	if ip, err := netip.ParseAddr(strings.TrimSpace(string(raw[FileTarget]))); err == nil {
		dev.MgmtIP = ip.Unmap().String()
	}
	p := model.PowerInfo{DeviceKey: dev.Key, Kind: model.PowerPlug, Name: "plug"}
	var err error
	switch {
	case raw[FileStatus2] != nil:
		err = shelly2(raw, &dev, &p)
	case raw[FileStatus1] != nil:
		err = shelly1(raw, &dev, &p)
	case raw[FileTasmota] != nil:
		err = tasmota(raw[FileTasmota], &dev, &p)
	default:
		return nil, errors.New("smartplug: no plug answer in the raw files")
	}
	if err != nil {
		return nil, err
	}
	if p.Watts == nil {
		snap.Warnf("the plug has no power meter")
	}
	snap.Devices = append(snap.Devices, dev)
	snap.Power = append(snap.Power, p)
	snap.Sort()
	return snap, nil
}

func addMAC(d *model.Device, s string) {
	s = strings.TrimSpace(s)
	if len(s) == 12 && !strings.ContainsAny(s, ":-") {
		var b strings.Builder
		for i := 0; i < 12; i += 2 {
			if i > 0 {
				b.WriteByte(':')
			}
			b.WriteString(s[i : i+2])
		}
		s = b.String()
	}
	if m, ok := model.NormalizeMAC(s); ok && model.UsableMAC(m) {
		d.MACs = append(d.MACs, m)
	}
}

func shelly1(raw collector.Raw, d *model.Device, p *model.PowerInfo) error {
	var id ShellyIdent
	var st Shelly1Status
	if err := json.Unmarshal(raw[FileShelly], &id); err != nil {
		return fmt.Errorf("shelly: %s: %w", FileShelly, err)
	}
	if err := json.Unmarshal(raw[FileStatus1], &st); err != nil {
		return fmt.Errorf("shelly: %s: %w", FileStatus1, err)
	}
	d.Vendor, d.Model, d.OS, d.OSVersion = "Shelly", id.Type, "Shelly", id.FW
	d.Name = firstNonEmpty(id.Name, st.Name)
	addMAC(d, firstNonEmpty(id.MAC, st.MAC))
	p.Vendor, p.Model, p.Via = "Shelly", id.Type, "Shelly Gen1"
	var watts, wmin, wh float64
	metered := false
	for _, m := range st.Meters {
		if m.IsValid == nil || *m.IsValid {
			watts += m.Power
			wmin += m.Total // Gen1 meters count watt-minutes
			metered = true
		}
	}
	for _, m := range st.EMeters {
		watts += m.Power
		wh += m.Total // emeters count Wh
		metered = true
	}
	if metered {
		p.Watts = model.F(watts)
		p.EnergyKWh = model.F((wmin/60 + wh) / 1000)
	}
	for i, r := range st.Relays {
		on := r.IsOn
		if i == 0 {
			p.On = &on
		}
		if len(st.Relays) > 1 {
			o := model.Outlet{ID: fmt.Sprint(i), On: &on}
			if i < len(st.Meters) {
				o.Watts = model.F(st.Meters[i].Power)
			}
			p.Outlets = append(p.Outlets, o)
		}
	}
	if st.Temperature != nil {
		p.TempC = st.Temperature
	}
	return nil
}

func shelly2(raw collector.Raw, d *model.Device, p *model.PowerInfo) error {
	var info Shelly2Info
	if err := json.Unmarshal(raw[FileDeviceInfo], &info); err != nil {
		return fmt.Errorf("shelly: %s: %w", FileDeviceInfo, err)
	}
	var st map[string]json.RawMessage
	if err := json.Unmarshal(raw[FileStatus2], &st); err != nil {
		return fmt.Errorf("shelly: %s: %w", FileStatus2, err)
	}
	d.Vendor, d.Model, d.OS, d.OSVersion = "Shelly", firstNonEmpty(info.Model, info.App), "Shelly", info.Ver
	d.Name = firstNonEmpty(info.Name, info.ID)
	addMAC(d, info.MAC)
	p.Vendor, p.Model, p.Via = "Shelly", d.Model, fmt.Sprintf("Shelly Gen%d", max(info.Gen, 2))
	keys := make([]string, 0, len(st))
	for k := range st {
		if strings.HasPrefix(k, "switch:") || strings.HasPrefix(k, "pm1:") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var watts, energy float64
	metered := false
	for i, k := range keys {
		var sw Shelly2Switch
		if err := json.Unmarshal(st[k], &sw); err != nil {
			continue
		}
		if sw.APower != nil {
			watts += *sw.APower
			metered = true
		}
		if sw.AEnergy != nil {
			energy += sw.AEnergy.Total
		}
		if i == 0 {
			p.On, p.VoltsIn, p.Amps = sw.Output, sw.Voltage, sw.Current
			if sw.Temperature != nil {
				p.TempC = sw.Temperature.TC
			}
		}
		if len(keys) > 1 {
			p.Outlets = append(p.Outlets, model.Outlet{ID: strings.TrimPrefix(strings.TrimPrefix(k, "switch:"), "pm1:"),
				Name: sw.Name, On: sw.Output, Watts: sw.APower})
		}
	}
	if metered {
		p.Watts = model.F(watts)
		p.EnergyKWh = model.F(energy / 1000)
	}
	return nil
}

func tasmota(b []byte, d *model.Device, p *model.PowerInfo) error {
	var t TasmotaStatus
	if err := json.Unmarshal(b, &t); err != nil {
		return fmt.Errorf("tasmota: %w", err)
	}
	if t.Status.DeviceName == "" && t.StatusNET.Mac == "" {
		return errors.New("tasmota: the answer has no device status (is this a Tasmota?)")
	}
	d.OS, d.OSVersion = "Tasmota", strings.TrimSpace(strings.SplitN(t.StatusFWR.Version, "(", 2)[0])
	d.Model = t.StatusFWR.Hardware
	d.Name = t.Status.DeviceName
	if d.Name == "" && len(t.Status.FriendlyName) > 0 {
		d.Name = t.Status.FriendlyName[0]
	}
	addMAC(d, t.StatusNET.Mac)
	p.Via, p.Model = "Tasmota", d.Model
	if e := t.StatusSNS.Energy; e != nil {
		if w, ok := sumNumber(e.Power); ok {
			p.Watts = model.F(w)
		}
		if v, ok := sumNumber(e.Voltage); ok {
			p.VoltsIn = model.F(v)
		}
		if a, ok := sumNumber(e.Current); ok {
			p.Amps = model.F(a)
		}
		if e.Total != nil {
			p.EnergyKWh = e.Total
		}
	}
	if s := strings.ToUpper(firstNonEmpty(t.StatusSTS.Power, t.StatusSTS.Power1)); s == "ON" || s == "OFF" {
		on := s == "ON"
		p.On = &on
	}
	return nil
}

// sumNumber: Tasmota sends a number, or an array of numbers for several
// channels.
func sumNumber(m json.RawMessage) (float64, bool) {
	if len(m) == 0 {
		return 0, false
	}
	var f float64
	if json.Unmarshal(m, &f) == nil {
		return f, true
	}
	var fs []float64
	if json.Unmarshal(m, &fs) == nil && len(fs) > 0 {
		var s float64
		for _, x := range fs {
			s += x
		}
		return s, true
	}
	return 0, false
}
