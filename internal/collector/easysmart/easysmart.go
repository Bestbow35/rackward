// Package easysmart reads TP-Link Easy Smart switches (TL-SG108E, TL-SG108PE)
// through their web page: they have no API, SNMP, LLDP or page with the MAC
// table. See README.md and docs/decisions/0171.
package easysmart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "tplink_easysmart"

const fileMissing = "_missing.txt"

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.EasySmart {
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

// page is one page of the switch, the variables read from it, and the file
// they are kept in.
type page struct {
	path     string
	vars     []string
	file     string
	required bool
}

// pages are all that is ever asked for, besides signing in and out. The
// switch changes settings with GET requests too ("qvlanSet.cgi?…"), so the
// shared client's refusal of other methods protects nothing here: never build
// a path from anything but this list.
var pages = []page{
	{"/SystemInfoRpm.htm", []string{"info_ds"}, "system.json", true},
	{"/PortSettingRpm.htm", []string{"max_port_num", "all_info"}, "ports.json", true},
	{"/Vlan8021QRpm.htm", []string{"qvlan_ds"}, "vlans.json", false},
	{"/Vlan8021QPvidRpm.htm", []string{"pvid_ds"}, "pvids.json", false},
}

const (
	loginPath  = "/logon.cgi"
	logoutPath = "/Logout.htm"
)

// Collector reads one switch.
type Collector struct {
	name, base, username, password string
	hc                             *http.Client
}

// New builds a collector from its config entry.
func New(c config.EasySmart, log *slog.Logger) (*Collector, error) {
	hc, err := httpx.New(httpx.Options{
		Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, Log: log, Timeout: 10 * time.Second,
		AllowWrite: []string{"POST " + loginPath},
		Cookies:    true, // V3 knows a session by the client's address; later hardware sets a cookie
	})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/"), username: c.Username, password: c.Password, hc: hc}, nil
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

// Fetch signs in, reads the pages and signs out again. It keeps each page's
// variables as JSON, not the page.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	err := c.login(ctx)
	// While signed in, everyone at Rackward's address is: always sign out,
	// also when the scan was cancelled or the answer to the sign-in got lost.
	// Not after a refusal: that could sign out a person at this address.
	if err == nil || errors.As(err, new(noAnswer)) {
		defer func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = httpx.Get(ctx, c.hc, c.base+logoutPath)
		}()
	}
	if err != nil {
		return nil, err
	}
	raw := collector.Raw{}
	var missing []string
	for _, p := range pages {
		b, err := c.read(ctx, p)
		switch {
		case err == nil:
			raw[p.file] = b
		case p.required || ctx.Err() != nil || errors.Is(err, errSignedOut):
			return nil, err
		default:
			missing = append(missing, err.Error())
		}
	}
	if len(missing) > 0 {
		raw[fileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

var errSignedOut = errors.New("the switch signed Rackward out while it was reading (did someone sign in or out from the same address?); the next scan tries again")

// logonInfo is on every sign-in page; its first number says what went wrong.
var logonInfo = regexp.MustCompile(`var\s+logonInfo\s*=\s*new\s+Array\(\s*(\d+)`)

// signInPage takes a sign-in page for an answer whatever its status: the
// SG108E sends it with 401, the SG108PE with 200. An error keeps the start of
// the body, where logonInfo is.
func signInPage(body []byte, err error) ([]byte, error) {
	var se *httpx.StatusError
	if errors.As(err, &se) && logonInfo.MatchString(se.Body) {
		return []byte(se.Body), nil
	}
	return body, err
}

func (c *Collector) read(ctx context.Context, p page) ([]byte, error) {
	body, err := signInPage(httpx.Get(ctx, c.hc, c.base+p.path))
	if err != nil {
		return nil, err
	}
	if logonInfo.Match(body) {
		return nil, errSignedOut
	}
	out := map[string]any{}
	for _, v := range p.vars {
		if out[v], err = jsVar(string(body), v); err != nil {
			return nil, fmt.Errorf("%s: %w (is this a TP-Link Easy Smart switch?)", p.path, err)
		}
	}
	return json.MarshalIndent(out, "", "  ")
}

// maxPassword is how much of a password V3's sign-in page takes. A browser
// silently sends no more than that.
const maxPassword = 16

func (c *Collector) login(ctx context.Context) error {
	err := c.signIn(ctx, c.password)
	if errors.Is(err, errPassword) && len(c.password) > maxPassword {
		err = c.signIn(ctx, c.password[:maxPassword])
	}
	return err
}

// noAnswer: the sign-in was sent, but the answer didn't come.
type noAnswer struct{ error }

func (e noAnswer) Unwrap() error { return e.error }

var errPassword = errors.New("the switch refused the user name or password")

// signIn sends what the switch's own page sends, in its order (cpassword is
// the SG108PE's, empty unless it asks for a new password).
func (c *Collector) signIn(ctx context.Context, password string) error {
	form := "username=" + url.QueryEscape(c.username) + "&password=" + url.QueryEscape(password) + "&cpassword=&logon=Login"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+loginPath, strings.NewReader(form))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, _, err := httpx.Do(c.hc, req)
	if body, err = signInPage(body, err); err != nil {
		if op := (*net.OpError)(nil); errors.As(err, &op) && op.Op == "dial" {
			return err // never sent
		}
		return noAnswer{err}
	}
	m := logonInfo.FindSubmatch(body)
	if m == nil {
		return nil // not V3's answer; the first page tells whether it worked
	}
	switch code := string(m[1]); code { // the texts of V3's own sign-in page
	case "0":
		return nil
	case "1":
		return errPassword
	case "2":
		return errors.New("this user is not allowed to sign in to the switch")
	case "3", "4":
		return errors.New("too many people are signed in to the switch; the next scan tries again")
	case "6":
		return errors.New("the switch asks for a new password first: sign in to its web page once and set one")
	default:
		return fmt.Errorf("the switch refused to sign in (code %s)", code)
	}
}

// What is read of each file.
type (
	systemFile struct {
		Info struct {
			Name     []string `json:"descriStr" scrub:"name"`
			MAC      []string `json:"macStr"`
			IP       []string `json:"ipStr"`
			Gateway  []string `json:"gatewayStr"`
			Firmware []string `json:"firmwareStr"`
			Hardware []string `json:"hardwareStr"`
		} `json:"info_ds"`
	}
	portsFile struct {
		Count int `json:"max_port_num"`
		Info  struct {
			State []int `json:"state"`
			LAG   []int `json:"trunk_info"` // 0 = none
			Speed []int `json:"spd_act"`
		} `json:"all_info"`
	}
	vlansFile struct {
		VLANs struct {
			State  int      `json:"state"` // 1 = 802.1Q is on
			IDs    []int    `json:"vids"`
			Tagged []uint32 `json:"tagMbrs"` // bit 0 = port 1
		} `json:"qvlan_ds"`
	}
	pvidsFile struct {
		PVIDs struct {
			PVIDs []int `json:"pvids"`
		} `json:"pvid_ds"`
	}
)

// WireType is the type a file is read into, for the fixture scrubber.
func WireType(file string) any {
	switch file {
	case "system.json":
		return new(systemFile)
	case "ports.json":
		return new(portsFile)
	case "vlans.json":
		return new(vlansFile)
	case "pvids.json":
		return new(pvidsFile)
	}
	return nil
}

// speedMbps are the codes of V3's own list: Link Down, Auto, 10MH, 10MF,
// 100MH, 100MF, 1000MF. Anything else is a link of unknown speed.
var speedMbps = map[int]int{2: 10, 3: 10, 4: 100, 5: 100, 6: 1000}

// hardware is "TL-SG108E 3.0".
var hardware = regexp.MustCompile(`^(.+?)\s+[vV]?\d[\d.]*$`)

// Parse turns the files into a snapshot.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	var sys systemFile
	var pf portsFile
	if err := decode(raw, "system.json", &sys); err != nil {
		return nil, err
	}
	if err := decode(raw, "ports.json", &pf); err != nil {
		return nil, err
	}
	first := func(l []string) string {
		if len(l) == 0 {
			return ""
		}
		return strings.TrimSpace(l[0])
	}
	dev := model.Device{Key: "self", Kind: model.KindSwitch, Name: first(sys.Info.Name), Vendor: "TP-Link", Model: first(sys.Info.Hardware),
		OS: "TP-Link firmware", OSVersion: first(sys.Info.Firmware), MgmtIP: first(sys.Info.IP), Status: model.StatusUp, Source: Kind}
	if m := hardware.FindStringSubmatch(dev.Model); m != nil {
		dev.Model = m[1]
	}
	if mac, ok := model.NormalizeMAC(first(sys.Info.MAC)); ok {
		dev.MACs = []string{mac}
	}
	snap.Devices = append(snap.Devices, dev)
	snap.NoMACTable, snap.Gateway = true, first(sys.Info.Gateway)
	if dev.MgmtIP != "" {
		snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: dev.Key, IP: dev.MgmtIP, Source: Kind})
	}

	n, in := pf.Count, pf.Info
	if n < 1 || n > min(len(in.State), len(in.LAG), len(in.Speed)) {
		return nil, fmt.Errorf("ports.json: %d ports, but values for %d", n, min(len(in.State), len(in.LAG), len(in.Speed)))
	}
	ports := make([]model.Interface, n)
	for i := range ports {
		p := model.Interface{DeviceKey: dev.Key, Name: "Port" + strconv.Itoa(i+1), PortIndex: i + 1, Kind: model.IfRJ45, Source: Kind}
		if p.OperUp = in.State[i] == 1 && in.Speed[i] > 0; p.OperUp {
			p.SpeedMbps = speedMbps[in.Speed[i]]
		}
		if in.LAG[i] > 0 {
			p.BondParent = "LAG" + strconv.Itoa(in.LAG[i])
		}
		ports[i] = p
	}
	if err := applyVLANs(raw, ports); err != nil {
		return nil, err
	}
	snap.Interfaces = append(snap.Interfaces, ports...)
	lags := map[string]int{} // name → index in snap.Interfaces
	for _, p := range ports {
		if p.BondParent == "" {
			continue
		}
		at, ok := lags[p.BondParent]
		if !ok { // the switch keeps a LAG's ports in the same VLANs
			at = len(snap.Interfaces)
			lags[p.BondParent] = at
			snap.Interfaces = append(snap.Interfaces, model.Interface{DeviceKey: dev.Key, Name: p.BondParent, Kind: model.IfBond,
				NativeVLAN: p.NativeVLAN, TaggedVLANs: p.TaggedVLANs, Source: Kind})
		}
		snap.Interfaces[at].OperUp = snap.Interfaces[at].OperUp || p.OperUp
	}

	snap.Warnf("this switch doesn't show its MAC table: what is behind it is known, but not on which port. Add those cables by hand")
	for l := range strings.Lines(string(raw[fileMissing])) {
		snap.Warnf("not read: %s", strings.TrimSpace(l))
	}
	snap.Sort()
	return snap, nil
}

// applyVLANs sets the ports' VLANs when 802.1Q is on and both pages were
// read: the PVID is the untagged one.
func applyVLANs(raw collector.Raw, ports []model.Interface) error {
	if raw["vlans.json"] == nil || raw["pvids.json"] == nil {
		return nil
	}
	var vf vlansFile
	var pv pvidsFile
	if err := decode(raw, "vlans.json", &vf); err != nil {
		return err
	}
	if err := decode(raw, "pvids.json", &pv); err != nil {
		return err
	}
	if vf.VLANs.State != 1 {
		return nil
	}
	for i := range ports {
		p := &ports[i]
		if i < len(pv.PVIDs.PVIDs) {
			p.NativeVLAN = pv.PVIDs.PVIDs[i]
		}
		for j, id := range vf.VLANs.IDs {
			if j < len(vf.VLANs.Tagged) && vf.VLANs.Tagged[j]&(1<<i) != 0 && id != p.NativeVLAN {
				p.TaggedVLANs = append(p.TaggedVLANs, id)
			}
		}
		slices.Sort(p.TaggedVLANs)
	}
	return nil
}

func decode(raw collector.Raw, file string, into any) error {
	b, ok := raw[file]
	if !ok {
		return fmt.Errorf("%s: missing", file)
	}
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}
