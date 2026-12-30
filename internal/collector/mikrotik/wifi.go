package mikrotik

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Wi-Fi clients from the registration table (decision 0198): RouterOS 7.13+'s wifi package, on an access point of its own and on a CAPsMAN.

// wifiFiles are read like configMenus: quietly, because most RouterOS devices have no wifi package. Each is re-encoded through its wire
// type when read, so that nothing but the fields below is kept.
var wifiFiles = []string{
	"interface/wifi",
	"interface/wifi/registration-table",
	"interface/wifi/radio",
	"interface/wifi/capsman/remote-cap",
	"interface/wifi/configuration",
}

// WiFiIface is one /interface/wifi row. On a CAPsMAN the interfaces of its CAPs are listed too, with the CAP in cap.
type WiFiIface struct {
	Name     string `json:"name"`
	MAC      string `json:"mac-address,omitempty"` // BSSID
	RadioMAC string `json:"radio-mac,omitempty"`
	Master   string `json:"master-interface,omitempty"` // a virtual interface's radio interface
	CAP      string `json:"cap,omitempty" scrub:"label"`
	Config   string `json:"configuration,omitempty" scrub:"label"` // the configuration profile it uses
	Mode     string `json:"configuration.mode,omitempty"`          // set on the interface itself: ap, station, station-bridge, station-pseudobridge
	Band     string `json:"channel.band,omitempty"`                // "5ghz-ax"
	Disabled string `json:"disabled,omitempty"`
}

// WiFiConf is one /interface/wifi/configuration row: a profile, whose mode an interface uses when it sets none itself.
type WiFiConf struct {
	Name string `json:"name" scrub:"label"`
	Mode string `json:"mode,omitempty"`
}

// WiFiRadio is one /interface/wifi/radio row: on a CAPsMAN, also the radios of its CAPs.
type WiFiRadio struct {
	RadioMAC  string  `json:"radio-mac,omitempty"`
	CAP       string  `json:"cap,omitempty" scrub:"label"`
	Interface string  `json:"interface,omitempty"`
	Bands     rosList `json:"bands,omitempty"` // what it can do: "5ghz-a:20mhz;5ghz-n:20mhz,20/40mhz;…"
}

// rosList is a RouterOS list as text. RouterOS sends lists as a string; a JSON array is read too, so that it can't fail the source.
type rosList string

func (l *rosList) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = string(b)
	}
	*l = rosList(s)
	return nil
}

// RemoteCAP is one /interface/wifi/capsman/remote-cap row: a CAP this CAPsMAN manages.
type RemoteCAP struct {
	Address    string `json:"address,omitempty"` // an IP address, or a MAC address and interface
	Identity   string `json:"identity,omitempty" scrub:"name"`
	CommonName string `json:"common-name,omitempty" scrub:"label"`
	BaseMAC    string `json:"base-mac,omitempty"`
	Board      string `json:"board-name,omitempty"`
	Serial     string `json:"serial,omitempty" scrub:"serial"`
	Version    string `json:"version,omitempty"`
	State      string `json:"state,omitempty"` // "Ok" when connected
}

// WiFiReg is one /interface/wifi/registration-table row: a client on one of the interfaces, or on a station the access point it is on.
type WiFiReg struct {
	Interface string `json:"interface"`
	MAC       string `json:"mac-address"`
	Signal    string `json:"signal,omitempty"` // dBm
	Band      string `json:"band,omitempty"`   // "5ghz-ax"; one per link for an MLO client
	TxRate    string `json:"tx-rate,omitempty"`
	RxRate    string `json:"rx-rate,omitempty"`
	DHCPAddr  string `json:"dhcp-address,omitempty"`
	DHCPHost  string `json:"dhcp-hostname,omitempty" scrub:"host"`
}

// wifiWire is the wire type of each of wifiFiles.
func wifiWire(file string) any {
	switch file {
	case "interface/wifi.json":
		return &[]WiFiIface{}
	case "interface/wifi/registration-table.json":
		return &[]WiFiReg{}
	case "interface/wifi/radio.json":
		return &[]WiFiRadio{}
	case "interface/wifi/capsman/remote-cap.json":
		return &[]RemoteCAP{}
	case "interface/wifi/configuration.json":
		return &[]WiFiConf{}
	}
	return nil
}

// keepWiFiFields re-encodes a wifi file through its wire type: what RouterOS shows beyond those fields (with the sensitive policy, a
// passphrase) isn't kept.
func keepWiFiFields(file string, b []byte) ([]byte, error) {
	v := wifiWire(file)
	if v == nil {
		return b, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// wifiAP is an access point being filled: its record in this snapshot and its clients.
type wifiAP struct {
	key     string
	radios  []model.WiFiRadio
	radio   map[string]int // radio interface → index in radios
	clients []model.WiFiClient
}

// wifiRead is what readWiFi found: the clients for AddClients, and the access points to finish once their clients have records.
type wifiRead struct {
	seen  []collector.Seen
	aps   []*wifiAP
	byKey map[string]*wifiAP
}

// readWiFi reads the registration table. A client on one of this device's own radios is on self. A client on a CAP's interface is on that
// CAP, found by MAC address first and by identity only when exactly one CAP has it; when neither tells, its access point stays unknown
// and it is a client only. Station interfaces are left out: their row is the access point they are on, not a client.
func readWiFi(snap *collector.Snapshot, raw collector.Raw, self string) (*wifiRead, error) {
	out := &wifiRead{byKey: map[string]*wifiAP{}}
	regs, ok, err := decode[[]WiFiReg](raw, "interface/wifi/registration-table.json", false)
	if err != nil || !ok {
		return out, err
	}
	ifs, _, err := decode[[]WiFiIface](raw, "interface/wifi.json", false)
	if err != nil {
		return nil, err
	}
	radios, _, err := decode[[]WiFiRadio](raw, "interface/wifi/radio.json", false)
	if err != nil {
		return nil, err
	}
	caps, _, err := decode[[]RemoteCAP](raw, "interface/wifi/capsman/remote-cap.json", false)
	if err != nil {
		return nil, err
	}
	confs, _, err := decode[[]WiFiConf](raw, "interface/wifi/configuration.json", false)
	if err != nil {
		return nil, err
	}
	modeOf := map[string]string{}
	for _, c := range confs {
		modeOf[c.Name] = c.Mode
	}
	station := func(i WiFiIface) bool { return isStation(firstNonEmpty(i.Mode, modeOf[i.Config])) }

	byName := map[string]WiFiIface{}
	for _, i := range ifs {
		byName[i.Name] = i
	}
	capOfRadio, local, bandOf := map[string]string{}, map[string]bool{}, map[string]string{}
	for _, r := range radios {
		bandOf[model.MustMAC(r.RadioMAC)] = onlyBand(string(r.Bands))
		switch m := model.MustMAC(r.RadioMAC); {
		case m == "":
		case r.CAP != "":
			capOfRadio[m] = r.CAP
		default:
			local[m] = true // listed without a CAP: a radio of this device
		}
	}
	capKey := capDevices(snap, caps)

	unknown := 0
	for _, r := range regs {
		mac := model.MustMAC(r.MAC)
		if !model.UsableMAC(mac) {
			continue
		}
		ifc, known := byName[r.Interface]
		master := masterOf(ifc, byName)
		if station(ifc) || station(master) {
			continue
		}
		out.seen = append(out.seen, collector.Seen{MAC: mac, IP: r.DHCPAddr, Hostname: r.DHCPHost, Connected: true})

		key := ""
		switch name := firstNonEmpty(ifc.CAP, master.CAP, capOfRadio[model.MustMAC(master.RadioMAC)]); {
		case !known:
		case name == "":
			// One of its own radios. On a CAPsMAN only when the radio table says so: an interface that names no CAP isn't enough there.
			if len(caps) == 0 && len(capOfRadio) == 0 || local[model.MustMAC(master.RadioMAC)] {
				key = self
			}
		default:
			if i := matchCAP(name, caps); i >= 0 {
				key = capKey[i]
			}
		}
		if key == "" {
			unknown++
			continue
		}
		ap := out.byKey[key]
		if ap == nil {
			ap = &wifiAP{key: key, radio: map[string]int{}}
			out.byKey[key] = ap
			out.aps = append(out.aps, ap)
		}
		c := model.WiFiClient{MAC: mac, Band: rosBand(r.Band), TxMbps: rosMbps(r.TxRate), RxMbps: rosMbps(r.RxRate)}
		if s, err := strconv.Atoi(strings.TrimSpace(r.Signal)); err == nil && s < 0 && s > -120 {
			c.SignalDBm = s
		}
		if master.Name != "" {
			i, ok := ap.radio[master.Name]
			if band := firstNonEmpty(rosBand(master.Band), bandOf[model.MustMAC(master.RadioMAC)]); !ok && band != "" {
				i, ok = len(ap.radios), true
				ap.radio[master.Name] = i
				ap.radios = append(ap.radios, model.WiFiRadio{Name: master.Name, Band: band})
			}
			if ok {
				ap.radios[i].Clients++
				if c.Band == "" {
					c.Band = ap.radios[i].Band
				}
			}
		}
		ap.clients = append(ap.clients, c)
	}
	if unknown > 0 {
		snap.Warnf("wifi: the access point of %d client(s) isn't clear: on the map without one", unknown)
	}
	return out, nil
}

// finish adds the access points to the snapshot, now that AddClients made the clients' records.
func (w *wifiRead) finish(snap *collector.Snapshot) {
	keys := map[string]bool{}
	for _, d := range snap.Devices {
		keys[d.Key] = true
	}
	for _, ap := range w.aps {
		for i := range ap.clients {
			if k := "client:" + ap.clients[i].MAC; keys[k] {
				ap.clients[i].DeviceKey = k
			}
		}
		slices.SortFunc(ap.clients, func(a, b model.WiFiClient) int { return strings.Compare(a.MAC, b.MAC) })
		radios := ap.radios
		if radios == nil {
			radios = []model.WiFiRadio{}
		}
		snap.WiFi = append(snap.WiFi, model.WiFiAP{DeviceKey: ap.key, Source: snap.Collector, Radios: radios, Clients: ap.clients})
	}
}

// capDevices adds the CAPs this CAPsMAN manages as access points, by key "cap:<base MAC>". They are observed: what a CAP says as a
// source of its own wins. A CAP without a usable base MAC gets none: no
// record could be matched to the CAP's own source. Returns each CAP's key, "" for none.
func capDevices(snap *collector.Snapshot, caps []RemoteCAP) []string {
	keys := make([]string, len(caps))
	for i, c := range caps {
		mac := model.MustMAC(c.BaseMAC)
		if !model.UsableMAC(mac) {
			continue
		}
		d := model.Device{Key: "cap:" + mac, Kind: model.KindAP, Name: c.Identity, Vendor: "MikroTik", Model: c.Board, Serial: c.Serial,
			OS: "RouterOS", OSVersion: firstWord(c.Version), MACs: []string{mac}, Status: model.StatusDown, Observed: true, Source: Kind}
		if strings.EqualFold(c.State, "ok") {
			d.Status = model.StatusUp
		}
		if slices.ContainsFunc(snap.Devices, func(x model.Device) bool { return x.Key == d.Key }) {
			continue // listed twice
		}
		if ip := capIP(c.Address); ip != "" {
			d.MgmtIP = ip
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: d.Key, IP: ip, Source: Kind})
		}
		keys[i] = d.Key
		snap.Devices = append(snap.Devices, d)
	}
	return keys
}

var (
	macInText = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?:[:-][0-9a-f]{2}){5}\b`)
	macInCN   = regexp.MustCompile(`(?i)\bCAP-([0-9a-f]{12})\b`) // a CAP certificate's common name
)

// matchCAP is the CAP a cap name stands for, -1 when it isn't clear. First by MAC address: a MAC in the name (or in a CAP certificate's
// common name) that is exactly one CAP's base MAC, or the MAC it connected from. Then by name: the name, without what follows an "@", that
// is exactly one CAP's identity or common name. Never a guess.
func matchCAP(name string, caps []RemoteCAP) int {
	var macs []string
	for _, m := range macInText.FindAllString(name, -1) {
		macs = append(macs, model.MustMAC(m))
	}
	for _, m := range macInCN.FindAllStringSubmatch(name, -1) {
		macs = append(macs, model.MustMAC(m[1]))
	}
	if i := only(caps, func(c RemoteCAP) bool {
		own := []string{model.MustMAC(c.BaseMAC), model.MustMAC(macInText.FindString(c.Address))}
		return slices.ContainsFunc(macs, func(m string) bool { return model.UsableMAC(m) && slices.Contains(own, m) })
	}); i >= 0 {
		return i
	}
	n, _, _ := strings.Cut(name, "@")
	if n = strings.TrimSpace(n); n == "" {
		return -1
	}
	if i := only(caps, func(c RemoteCAP) bool { return c.Identity == n }); i >= 0 {
		return i
	}
	return only(caps, func(c RemoteCAP) bool { return c.CommonName == n })
}

// only is the index of the one CAP that matches, -1 for none or more than one.
func only(caps []RemoteCAP, match func(RemoteCAP) bool) int {
	at := -1
	for i, c := range caps {
		if match(c) {
			if at >= 0 {
				return -1
			}
			at = i
		}
	}
	return at
}

// masterOf is the radio interface an interface runs on: itself, or its master-interface's (a few steps at most).
func masterOf(i WiFiIface, byName map[string]WiFiIface) WiFiIface {
	for range 4 {
		m, ok := byName[i.Master]
		if i.Master == "" || !ok {
			break
		}
		i = m
	}
	return i
}

func isStation(mode string) bool { return strings.HasPrefix(mode, "station") }

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}

// capIP is the IP address a CAP connected from, "" when it connected over layer 2.
func capIP(s string) string {
	s = strings.TrimSpace(s)
	for _, sep := range []string{"/", "%"} {
		s, _, _ = strings.Cut(s, sep)
	}
	if a, err := netip.ParseAddr(s); err == nil && !a.IsLinkLocalUnicast() && !a.IsUnspecified() {
		return a.Unmap().String()
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap().String()
	}
	return ""
}

// rosBand is the band of a RouterOS band name ("2ghz-n", "5ghz-ax", "6ghz-be"); the first one of a list (an MLO client's links).
func rosBand(s string) string {
	s, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(s)), ",")
	switch {
	case strings.HasPrefix(s, "2ghz"):
		return model.Band24
	case strings.HasPrefix(s, "5ghz"):
		return model.Band5
	case strings.HasPrefix(s, "6ghz"):
		return model.Band6
	}
	return ""
}

var bandInText = regexp.MustCompile(`(?i)\b[256]ghz`)

// onlyBand is the band of a radio whose bands are all the same one, "" for a radio that can do more than one.
func onlyBand(s string) string {
	band := ""
	for _, m := range bandInText.FindAllString(s, -1) {
		b := rosBand(m)
		if band != "" && b != band {
			return ""
		}
		band = b
	}
	return band
}

// rosMbps reads a rate as Mbit/s: bits per second, or with a unit ("866.6Mbps", "1.2Gbps"). 0 when it isn't one.
func rosMbps(s string) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	if s, _, _ = strings.Cut(s, "-"); s == "" { // "-" for none; "585Mbps-80MHz/2S" also carries the width
		return 0
	}
	mult := 1e-6
	for _, u := range []struct {
		suffix string
		m      float64
	}{{"gbps", 1e3}, {"mbps", 1}, {"kbps", 1e-3}, {"bps", 1e-6}} {
		if strings.HasSuffix(s, u.suffix) {
			s, mult = strings.TrimSuffix(s, u.suffix), u.m
			break
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0
	}
	return f * mult
}
