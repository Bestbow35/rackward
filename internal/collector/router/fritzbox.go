package router

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// KindFritzBox is a FRITZ!Box read over TR-064 (decision 0080).
const KindFritzBox = "fritzbox"

// FRITZ!Box raw files. Fetch re-encodes the SOAP and XML answers as JSON
// through the wire types (wire_fritzbox.go).
const (
	FritzDevice = "device.json" // tr64desc.xml: the model, its MAC, the firmware
	FritzUpdate = "update.json" // UserInterface:1 GetInfo and X_AVM-DE_GetInfo
	FritzHosts  = "hosts.json"  // Hosts:1 GetGenericHostEntry, every index
	FritzWAN    = "wan.json"    // the IGD's WANIPConnection:1 GetStatusInfo and GetExternalIPAddress
)

// TR-064 service types (FRITZ! TR-064 First Steps, §10) and the IGD's.
const (
	tr64Service = "urn:dslforum-org:service:"
	igdService  = "urn:schemas-upnp-org:service:"
	igdControl  = "/igdupnp/control/WANIPConn1" // the IGD's WAN connection: status only, no login
)

// fritzCalls are the only SOAP actions sent: reads that need no FRITZ!OS user
// rights at all ("-" in First Steps §6.1), or none for the IGD. Every other
// action is refused before it leaves the process (TestFritzCallsAreReads).
var fritzCalls = map[string]bool{
	tr64Service + "Hosts:1#GetHostNumberOfEntries":        true,
	tr64Service + "Hosts:1#GetGenericHostEntry":           true,
	tr64Service + "UserInterface:1#GetInfo":               true, // never X_AVM-DE_CheckUpdate: reading starts no check
	tr64Service + "UserInterface:1#X_AVM-DE_GetInfo":      true,
	igdService + "WANIPConnection:1#GetStatusInfo":        true,
	igdService + "WANIPConnection:1#GetExternalIPAddress": true,
}

// maxHosts bounds the host list: one SOAP call each.
const maxHosts = 1000

// FritzBox reads one FRITZ!Box.
type FritzBox struct {
	common
	base string // TR-064: http://host:49000 or https://host:49443
	hc   *http.Client
	now  func() time.Time
}

// NewFritzBox builds the collector from its config entry.
func NewFritzBox(c config.FritzBox, log *slog.Logger) (*FritzBox, error) {
	u, err := parseBase(c.URL)
	if err != nil {
		return nil, err
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, Log: log,
		Timeout: 10 * time.Second, Digest: &httpx.Credentials{Username: c.Username, Password: c.Password},
		AllowWrite: []string{"POST /upnp/control/*", "POST " + igdControl}})
	if err != nil {
		return nil, err
	}
	return &FritzBox{common: common{name: c.Name, kind: KindFritzBox, host: u.Hostname()}, base: tr64Base(u), hc: hc,
		now: time.Now}, nil
}

// tr64Base is where TR-064 answers: the address's own port when it names
// one other than the web UI's, else 49000 (http) or 49443 (https).
func tr64Base(u *url.URL) string {
	port := u.Port()
	if port == "" || port == "80" || port == "443" {
		port = map[bool]string{true: "49443", false: "49000"}[u.Scheme == "https"]
	}
	return u.Scheme + "://" + net.JoinHostPort(u.Hostname(), port)
}

// Collect implements collector.Collector.
func (c *FritzBox) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *FritzBox) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParseFritzBox(c.name, raw)
}

// soapError is a SOAP fault: UPnP's errorCode (401 unknown action, 402 bad
// arguments, 606 not allowed for this user, 713 no such index).
type soapError struct {
	Code int
	Desc string
}

func (e *soapError) Error() string {
	if e.Code == 606 {
		return "the FRITZ!Box user isn't allowed this (UPnP error 606)"
	}
	return fmt.Sprintf("UPnP error %d %s", e.Code, e.Desc)
}

var errFritzLogin = errors.New("the FRITZ!Box refused the login: check the username and password")

// call sends one allowed SOAP action and returns its New… values.
func (c *FritzBox) call(ctx context.Context, control, service, action string, args ...[2]string) (map[string]string, error) {
	if !fritzCalls[service+"#"+action] {
		return nil, fmt.Errorf("fritzbox: %s#%s is not one of the reads Rackward sends", service, action)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" ` +
		`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + action + ` xmlns:u="` + service + `">`)
	for _, a := range args {
		b.WriteString("<" + a[0] + ">")
		_ = xml.EscapeText(&b, []byte(a[1]))
		b.WriteString("</" + a[0] + ">")
	}
	b.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+control, strings.NewReader(b.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPACTION", `"`+service+"#"+action+`"`)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, errFritzLogin
	case resp.StatusCode == http.StatusServiceUnavailable:
		return nil, errors.New("the FRITZ!Box answered 503: too many failed logins from this host, wait a minute")
	case resp.StatusCode != http.StatusOK:
		if e := soapFault(body); e != nil {
			return nil, e
		}
		return nil, fmt.Errorf("%s: HTTP %d", action, resp.StatusCode)
	}
	return soapValues(body)
}

// soapValues are a SOAP answer's New… elements.
func soapValues(b []byte) (map[string]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	out := map[string]string{}
	var name string
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("the answer isn't SOAP: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name = t.Name.Local
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if name == t.Name.Local && strings.HasPrefix(name, "New") {
				out[name] = strings.TrimSpace(text.String())
			}
			name = ""
		}
	}
}

// soapFault reads a fault's UPnPError, nil if there's none.
func soapFault(b []byte) *soapError {
	var f struct {
		Code int    `xml:"Body>Fault>detail>UPnPError>errorCode"`
		Desc string `xml:"Body>Fault>detail>UPnPError>errorDescription"`
	}
	if xml.Unmarshal(b, &f) != nil || f.Code == 0 {
		return nil
	}
	return &soapError{Code: f.Code, Desc: f.Desc}
}

// tr64Desc is tr64desc.xml: the root device, its services and its sub-devices.
type tr64Desc struct {
	Version struct {
		Display string `xml:"Display"`
	} `xml:"systemVersion"`
	Device tr64Device `xml:"device"`
}

type tr64Device struct {
	ModelName    string `xml:"modelName"`
	FriendlyName string `xml:"friendlyName"`
	UDN          string `xml:"UDN"`
	Services     []struct {
		Type    string `xml:"serviceType"`
		Control string `xml:"controlURL"`
	} `xml:"serviceList>service"`
	Devices []tr64Device `xml:"deviceList>device"`
}

// controls maps every service type to its control URL.
func (d *tr64Device) controls(out map[string]string) {
	for _, s := range d.Services {
		if _, ok := out[s.Type]; !ok {
			out[s.Type] = s.Control
		}
	}
	for i := range d.Devices {
		d.Devices[i].controls(out)
	}
}

// udnMAC is the device's MAC: the last 12 hex digits of its UDN (First
// Steps §5.1).
func udnMAC(udn string) string {
	if len(udn) < 12 {
		return ""
	}
	h := udn[len(udn)-12:]
	if _, err := strconv.ParseUint(h, 16, 64); err != nil {
		return ""
	}
	return model.MustMAC(h[0:2] + ":" + h[2:4] + ":" + h[4:6] + ":" + h[6:8] + ":" + h[8:10] + ":" + h[10:12])
}

// Fetch implements collector.Fetcher: the description (no login), the host
// list and the update state (a user with no rights is enough), the WAN state
// from the IGD (no login; only when the box shares it).
func (c *FritzBox) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	put := func(file string, v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		raw[file] = append(b, '\n')
	}

	body, err := httpx.Get(ctx, c.hc, c.base+"/tr64desc.xml")
	if err != nil {
		return nil, fmt.Errorf("fritzbox: TR-064 isn't answering at %s (Home Network › Network › Network Settings › Allow access for applications): %w", c.base, err)
	}
	var desc tr64Desc
	if err := xml.Unmarshal(body, &desc); err != nil {
		return nil, fmt.Errorf("fritzbox: tr64desc.xml: %w", err)
	}
	ctl := map[string]string{}
	desc.Device.controls(ctl)
	put(FritzDevice, fritzDevice{Model: desc.Device.ModelName, Name: desc.Device.FriendlyName,
		MAC: udnMAC(desc.Device.UDN), Version: desc.Version.Display})

	// Hosts: required, and the login check.
	hosts := tr64Service + "Hosts:1"
	if ctl[hosts] == "" {
		return nil, errors.New("fritzbox: this FRITZ!Box offers no Hosts service over TR-064")
	}
	n, err := c.call(ctx, ctl[hosts], hosts, "GetHostNumberOfEntries")
	if err != nil {
		return nil, fmt.Errorf("fritzbox: %w", err)
	}
	count, _ := strconv.Atoi(n["NewHostNumberOfEntries"])
	list := []fritzHost{}
	for i := 0; i < count && i < maxHosts; i++ {
		v, err := c.call(ctx, ctl[hosts], hosts, "GetGenericHostEntry", [2]string{"NewIndex", strconv.Itoa(i)})
		var se *soapError
		if errors.As(err, &se) && se.Code == 713 { // the list shrank while it was read
			break
		}
		if err != nil {
			return nil, fmt.Errorf("fritzbox: host %d: %w", i, err)
		}
		left, _ := strconv.Atoi(v["NewLeaseTimeRemaining"])
		list = append(list, fritzHost{MAC: v["NewMACAddress"], IP: v["NewIPAddress"], Source: v["NewAddressSource"],
			LeaseLeft: left, Interface: v["NewInterfaceType"], Active: v["NewActive"] == "1", Hostname: v["NewHostName"]})
	}
	if count > maxHosts {
		missing = append(missing, fmt.Sprintf("hosts: only the first %d of %d were read", maxHosts, count))
	}
	put(FritzHosts, list)

	// Firmware updates: what the box last found (reading starts no check).
	ui := tr64Service + "UserInterface:1"
	if ctl[ui] == "" {
		missing = append(missing, "updates: no UserInterface service")
	} else if v, err := c.call(ctx, ctl[ui], ui, "GetInfo"); err != nil {
		missing = append(missing, "updates: "+err.Error())
	} else {
		u := fritzUpdate{Available: v["NewUpgradeAvailable"] == "1", Latest: v["NewX_AVM-DE_Version"],
			State: v["NewX_AVM-DE_UpdateState"]}
		if w, err := c.call(ctx, ctl[ui], ui, "X_AVM-DE_GetInfo"); err == nil {
			u.Current = w["NewX_AVM-DE_CurrentFwVersion"]
		}
		put(FritzUpdate, u)
	}

	// The WAN, from the IGD: no login, only with "Transmit status information
	// over UPnP" on.
	igd := igdService + "WANIPConnection:1"
	if v, err := c.call(ctx, igdControl, igd, "GetStatusInfo"); err != nil {
		missing = append(missing, "wan: turn on Home Network › Network › Network Settings › Transmit status information over UPnP ("+err.Error()+")")
	} else {
		up, _ := strconv.Atoi(v["NewUptime"])
		w := fritzWAN{Status: v["NewConnectionStatus"], Uptime: up}
		if x, err := c.call(ctx, igdControl, igd, "GetExternalIPAddress"); err == nil {
			w.ExternalIP = x["NewExternalIPAddress"]
		}
		put(FritzWAN, w)
	}

	stamp(raw, c.host, c.now(), missing)
	return raw, nil
}

// ParseFritzBox is the registered parser.
func ParseFritzBox(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var dev fritzDevice
	if err := json.Unmarshal(raw[FritzDevice], &dev); err != nil {
		return nil, fmt.Errorf("fritzbox: %s: %w", FritzDevice, err)
	}
	var hosts []fritzHost
	if err := json.Unmarshal(raw[FritzHosts], &hosts); err != nil {
		return nil, fmt.Errorf("fritzbox: %s: %w", FritzHosts, err)
	}
	host, at, _ := readStamp(raw)
	in := &info{Vendor: "FRITZ!", Model: dev.Model, OS: "FRITZ!OS", OSVersion: fritzOS(dev.Version)}

	lan := port{Name: "lan", Label: "LAN", MAC: dev.MAC, Kind: model.IfEthernet, Up: true}
	if a, err := netip.ParseAddr(host); err == nil {
		lan.Addrs = []string{a.Unmap().String()}
	}
	in.Ports = []port{lan}
	in.Networks = []model.Network{{Name: "LAN", Role: model.RoleLAN, Address: addrOf(host), Up: true}}

	for _, h := range hosts {
		if h.Active && h.IP != "" && h.MAC != "" {
			in.Neighbors = append(in.Neighbors, neighbor{MAC: h.MAC, IP: h.IP, Iface: fritzIface(h.Interface), Hostname: h.Hostname})
		}
		if strings.EqualFold(h.Source, "DHCP") && h.IP != "" {
			l := model.Lease{Network: "LAN", IP: h.IP, MAC: model.MustMAC(h.MAC), Hostname: clean(h.Hostname)}
			if h.LeaseLeft > 0 && !at.IsZero() {
				t := at.Add(time.Duration(h.LeaseLeft) * time.Second)
				l.Expires = &t
			}
			in.Leases = append(in.Leases, l)
		}
	}

	if b, ok := raw[FritzWAN]; ok {
		var w fritzWAN
		if err := json.Unmarshal(b, &w); err != nil {
			return nil, fmt.Errorf("fritzbox: %s: %w", FritzWAN, err)
		}
		up := strings.EqualFold(w.Status, "Connected")
		in.Networks = append(in.Networks, model.Network{Name: "WAN", Role: model.RoleWAN, Address: addrOf(w.ExternalIP), Up: up})
		g := gateway{Name: "WAN", Interface: "WAN", Address: addrOf(w.ExternalIP), Status: model.HealthOK}
		if !up {
			g.Status, g.Reason = model.HealthDegraded, "internet connection "+strings.ToLower(cmp.Or(w.Status, "down"))
		}
		in.Gateways, in.GatewaysRead = []gateway{g}, true
	}

	if b, ok := raw[FritzUpdate]; ok {
		var u fritzUpdate
		if err := json.Unmarshal(b, &u); err != nil {
			return nil, fmt.Errorf("fritzbox: %s: %w", FritzUpdate, err)
		}
		cur := fritzOS(u.Current)
		if cur != "" {
			in.OSVersion = cur
		}
		up := model.UpdateInfo{Product: "FRITZ!OS", Current: in.OSVersion}
		if u.Available {
			up.Latest = cmp.Or(fritzOS(u.Latest), "a newer version")
		}
		in.Updates = []model.UpdateInfo{up}
	}

	return build(name, KindFritzBox, raw, in), nil
}

// fritzOS is a firmware version as FRITZ!OS names it: "154.07.57" → "7.57"
// (the first part is the hardware's).
func fritzOS(v string) string {
	v = strings.TrimSpace(v)
	if p := strings.Split(v, "."); len(p) == 3 && len(p[0]) >= 2 {
		return strings.TrimLeft(p[1], "0") + "." + p[2]
	}
	return v
}

// fritzIface names how a host is connected.
func fritzIface(t string) string {
	switch strings.ToLower(t) {
	case "802.11":
		return "wifi"
	case "ethernet":
		return "lan"
	case "homeplug":
		return "powerline"
	}
	return ""
}
