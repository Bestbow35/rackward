package dns

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kea raw files: each command's arguments (or its error).
const (
	KeaFileConfig = "config-get.json"     // config-get (dhcp4): subnets, pools, reservations
	KeaFileLeases = "lease4-get-all.json" // lease4-get-all (dhcp4; needs the lease_cmds hook)
)

// keaCommands are the only commands sent: reads.
var keaCommands = map[string]string{KeaFileConfig: "config-get", KeaFileLeases: "lease4-get-all"}

// keaAllowed reports whether a command is one Rackward sends (TestKeaCommandsAreReads).
func keaAllowed(cmd string) bool {
	for _, c := range keaCommands {
		if c == cmd {
			return true
		}
	}
	return false
}

// KeaWireType is the wire type for a Kea raw file.
func KeaWireType(file string) any {
	switch file {
	case KeaFileConfig:
		return &KeaConfig{}
	case KeaFileLeases:
		return &KeaLeases{}
	}
	return nil
}

// Kea reads one Kea DHCPv4 server, by itself (Kea 3) or through 2.x's Control Agent.
type Kea struct {
	common
	base string
	hc   *http.Client
	now  func() time.Time
}

// NewKea builds the collector from its config entry.
func NewKea(c config.Kea, log *slog.Logger) (*Kea, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	o := httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: 10 * time.Second,
		AllowWrite: []string{"POST /"}}
	if c.Username != "" {
		user, pass := c.Username, c.Password
		o.Auth = func(r *http.Request) { r.SetBasicAuth(user, pass) }
	}
	hc, err := httpx.New(o)
	if err != nil {
		return nil, err
	}
	return &Kea{common: common{name: c.Name, kind: KindKea, url: u.String()}, base: u.String(), hc: hc, now: time.Now}, nil
}

// Collect implements collector.Collector.
func (k *Kea) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := k.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return k.Parse(raw)
}

// Parse implements collector.Fetcher.
func (k *Kea) Parse(raw collector.Raw) (*collector.Snapshot, error) { return ParseKea(k.name, raw) }

// errOffline: the agent answers, but the DHCPv4 server behind it doesn't.
var errOffline = errors.New("the DHCPv4 server doesn't answer its control agent")

// command sends one allow-listed command to the dhcp4 service and returns
// its arguments.
func (k *Kea) command(ctx context.Context, cmd string) (json.RawMessage, error) {
	if !keaAllowed(cmd) {
		return nil, fmt.Errorf("refusing to send %q", cmd)
	}
	payload, _ := json.Marshal(map[string]any{"command": cmd, "service": []string{"dhcp4"}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.base+"/", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	body, _, err := httpx.Do(k.hc, req)
	if err != nil {
		return nil, authHint(err)
	}
	// The agent answers a list (one entry per service); a daemon's own
	// HTTP socket (Kea 3) answers one object.
	b := bytes.TrimSpace(body)
	var ans KeaAnswer[json.RawMessage]
	if len(b) > 0 && b[0] == '[' {
		var list []KeaAnswer[json.RawMessage]
		if err := json.Unmarshal(b, &list); err != nil || len(list) == 0 {
			return nil, fmt.Errorf("answer not understood")
		}
		ans = list[0]
	} else if err := json.Unmarshal(b, &ans); err != nil {
		return nil, fmt.Errorf("answer not understood: %w", err)
	}
	switch ans.Result {
	case 0:
		if ans.Arguments == nil {
			return json.RawMessage("{}"), nil
		}
		return *ans.Arguments, nil
	case 3: // empty: no leases
		return json.RawMessage("{}"), nil
	case 2:
		return nil, fmt.Errorf("not supported (%s)", ans.Text)
	}
	if strings.Contains(strings.ToLower(ans.Text), "offline") || strings.Contains(strings.ToLower(ans.Text), "unable to forward") {
		return nil, errOffline
	}
	return nil, fmt.Errorf("%s", ans.Text)
}

// Fetch implements collector.Fetcher. When the agent answers but dhcp4
// doesn't, the read succeeds with the server marked as not answering (a
// health item), so it raises an alert of its own.
func (k *Kea) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	for _, file := range []string{KeaFileConfig, KeaFileLeases} {
		args, err := k.command(ctx, keaCommands[file])
		if err == nil {
			args, err = reencode(args, KeaWireType(file))
		}
		switch {
		case err == nil:
			raw[file] = args
		case errors.Is(err, errOffline):
			missing = append(missing, "dhcp4: "+err.Error())
			stamp(raw, k.base, k.now(), missing)
			return raw, nil
		case file == KeaFileConfig || ctx.Err() != nil:
			return nil, fmt.Errorf("kea: %s: %w", keaCommands[file], err)
		default:
			hint := ""
			if strings.Contains(err.Error(), "not supported") {
				hint = " (load the lease_cmds hook: libdhcp_lease_cmds.so)"
			}
			missing = append(missing, "leases: "+err.Error()+hint)
		}
	}
	stamp(raw, k.base, k.now(), missing)
	return raw, nil
}

// ParseKea is the registered parser.
func ParseKea(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var in info
	_, _, missing := readStamp(raw)
	offline := false
	for _, m := range missing {
		offline = offline || strings.HasPrefix(m, "dhcp4: ")
	}
	h := model.Health{Kind: model.HealthDNS, Name: "dhcp4", Status: model.HealthOK}
	if offline {
		h.Status, h.Reasons = model.HealthDegraded, []string{"the DHCPv4 server doesn't answer"}
	}
	in.Health = append(in.Health, h)

	var c KeaConfig
	read, err := unmarshal(raw, KeaFileConfig, &c, false)
	if err != nil {
		return nil, err
	}
	in.DHCP = read || offline
	subnets := append([]KeaSubnet(nil), c.Dhcp4.Subnet4...)
	for _, sn := range c.Dhcp4.SharedNetworks {
		subnets = append(subnets, sn.Subnet4...)
	}
	for _, s := range subnets {
		gw := ""
		for _, o := range s.OptionData {
			if o.Name == "routers" {
				gw = strings.TrimSpace(strings.Split(o.Data, ",")[0])
			}
		}
		for _, p := range s.Pools {
			start, end := keaPool(p.Pool)
			if start != "" {
				in.Pools = append(in.Pools, model.DHCPPool{Name: fmt.Sprint(s.ID), Subnet: s.Subnet, Start: start, End: end,
					Gateway: gw})
			}
		}
		for _, r := range s.Reservations {
			if r.IPAddress != "" {
				in.Leases = append(in.Leases, model.Lease{IP: r.IPAddress, MAC: r.HWAddress, Hostname: r.Hostname, Static: true})
			}
		}
	}
	for _, r := range c.Dhcp4.Reservations {
		if r.IPAddress != "" {
			in.Leases = append(in.Leases, model.Lease{IP: r.IPAddress, MAC: r.HWAddress, Hostname: r.Hostname, Static: true})
		}
	}

	var ls KeaLeases
	if _, err := unmarshal(raw, KeaFileLeases, &ls, false); err != nil {
		return nil, err
	}
	for _, l := range ls.Leases {
		if l.State != 0 {
			continue // declined or expired
		}
		x := model.Lease{IP: l.IPAddress, MAC: l.HWAddress, Hostname: strings.TrimSuffix(l.Hostname, ".")}
		if l.ValidLft > 0 && l.CLTT > 0 {
			t := time.Unix(l.CLTT+l.ValidLft, 0).UTC()
			x.Expires = &t
		}
		in.Leases = append(in.Leases, x)
	}
	return build(name, KindKea, raw, &in), nil
}

// keaPool reads "10.0.0.100 - 10.0.0.200" or "10.0.0.128/25".
func keaPool(p string) (string, string) {
	if a, b, ok := strings.Cut(p, "-"); ok {
		return strings.TrimSpace(a), strings.TrimSpace(b)
	}
	pf, err := netip.ParsePrefix(strings.TrimSpace(p))
	if err != nil || !pf.Addr().Is4() {
		return "", ""
	}
	first := pf.Masked().Addr()
	b := first.As4()
	n := binary.BigEndian.Uint32(b[:]) | (uint32(1)<<(32-pf.Bits()) - 1)
	binary.BigEndian.PutUint32(b[:], n)
	return first.String(), netip.AddrFrom4(b).String()
}
