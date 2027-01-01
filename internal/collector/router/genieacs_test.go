package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// The documents below are what GenieACS's API answers for a device, made up:
// addresses in 10.0.0.0/8, MACs 02:00:00:xx:xx:xx, names like sw-core-01.

var genieNow = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

// gp is one parameter of a made-up device.
type gp struct {
	path  string
	value any
	typ   string
	rw    bool
	age   time.Duration // how long before genieNow GenieACS read it
}

// gdoc builds the nested document GenieACS answers with.
func gdoc(id, root string, lastInform time.Time, params ...gp) map[string]any {
	tree := map[string]any{}
	for _, p := range params {
		m := tree
		parts := strings.Split(p.path, ".")
		for _, part := range parts[:len(parts)-1] {
			next, ok := m[part].(map[string]any)
			if !ok {
				next = map[string]any{"_object": true, "_writable": false}
				m[part] = next
			}
			m = next
		}
		typ := p.typ
		if typ == "" {
			typ = "xsd:string"
		}
		m[parts[len(parts)-1]] = map[string]any{"_value": p.value, "_type": typ, "_writable": p.rw,
			"_timestamp": genieNow.Add(-p.age).Format(time.RFC3339)}
	}
	return map[string]any{"_id": id, "_lastInform": lastInform.Format(time.RFC3339),
		"_deviceId": map[string]any{"_Manufacturer": "Acme", "_ProductClass": "RT-1", "_SerialNumber": "SN0001"},
		root:        tree}
}

// geniePull makes the raw files from a document, the way Fetch does.
func geniePull(t *testing.T, doc map[string]any) collector.Raw {
	t.Helper()
	dev, err := genieFlatten(doc)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(dev)
	if err != nil {
		t.Fatal(err)
	}
	raw := collector.Raw{GenieDevice: b}
	stamp(raw, "", genieNow, nil)
	return raw
}

func tr098Doc(lastInform time.Time, wanAge time.Duration) map[string]any {
	const lan = "InternetGatewayDevice.LANDevice.1."
	const wlan = lan + "WLANConfiguration.1."
	const wan = "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANIPConnection.1."
	p := func(path string, v any) gp {
		return gp{path: strings.TrimPrefix(path, "InternetGatewayDevice."), value: v}
	}
	rw := func(path string, v any) gp { g := p(path, v); g.rw = true; return g }
	conn := p(wan+"ConnectionStatus", "Connected")
	conn.age = wanAge
	return gdoc("02-RT1-SN0001", "InternetGatewayDevice", lastInform,
		p("InternetGatewayDevice.DeviceInfo.Manufacturer", "Acme"),
		p("InternetGatewayDevice.DeviceInfo.ModelName", "RT-1"),
		p("InternetGatewayDevice.DeviceInfo.SoftwareVersion", "1.2.3"),
		p("InternetGatewayDevice.ManagementServer.PeriodicInformInterval", 300),
		p("InternetGatewayDevice.ManagementServer.ConnectionRequestURL", "http://10.0.0.1:7547/"),
		p(lan+"LANHostConfigManagement.DHCPServerEnable", "true"),
		p(lan+"LANHostConfigManagement.MinAddress", "10.0.0.100"),
		p(lan+"LANHostConfigManagement.MaxAddress", "10.0.0.199"),
		p(lan+"LANHostConfigManagement.IPInterface.1.Enable", "true"),
		p(lan+"LANHostConfigManagement.IPInterface.1.IPInterfaceIPAddress", "10.0.0.1"),
		p(lan+"LANHostConfigManagement.IPInterface.1.IPInterfaceSubnetMask", "255.255.255.0"),
		p(lan+"LANHostConfigManagement.DHCPStaticAddress.1.Enable", "true"),
		p(lan+"LANHostConfigManagement.DHCPStaticAddress.1.Yiaddr", "10.0.0.50"),
		p(lan+"LANHostConfigManagement.DHCPStaticAddress.1.Chaddr", "02:00:00:00:00:50"),
		p(lan+"LANEthernetInterfaceConfig.1.Status", "Up"),
		p(lan+"LANEthernetInterfaceConfig.1.MACAddress", "02:00:00:00:00:01"),
		p(lan+"Hosts.Host.1.MACAddress", "02:00:00:00:00:60"),
		p(lan+"Hosts.Host.1.IPAddress", "10.0.0.60"),
		p(lan+"Hosts.Host.1.HostName", "pc-01"),
		p(lan+"Hosts.Host.1.AddressSource", "DHCP"),
		p(lan+"Hosts.Host.1.Active", "true"),
		p(wlan+"Status", "Up"),
		p(wlan+"BSSID", "02:00:00:00:00:02"),
		p(wlan+"Standard", "n"),
		rw(wlan+"Enable", "true"),
		rw(wlan+"SSID", "guest-net"),
		rw(wlan+"Channel", 6),
		rw(wlan+"PreSharedKey.1.KeyPassphrase", "hunter2-not-real"),
		p(wlan+"AssociatedDevice.1.AssociatedDeviceMACAddress", "02:00:00:00:00:70"),
		p(wlan+"AssociatedDevice.1.SignalStrength", "-61"),
		p("InternetGatewayDevice.WANDevice.1.WANEthernetInterfaceConfig.Status", "Up"),
		p(wan+"Enable", "true"),
		conn,
		p(wan+"ExternalIPAddress", "10.20.0.2"),
		p(wan+"SubnetMask", "255.255.255.252"),
		p(wan+"DefaultGateway", "10.20.0.1"),
		p(wan+"PortMapping.1.PortMappingEnabled", "true"),
		p(wan+"PortMapping.1.PortMappingDescription", "web"),
		p(wan+"PortMapping.1.ExternalPort", 8080),
		p(wan+"PortMapping.1.InternalPort", 80),
		p(wan+"PortMapping.1.InternalClient", "10.0.0.60"),
		p(wan+"PortMapping.1.PortMappingProtocol", "TCP"),
	)
}

func genieNames(s *collector.Snapshot) []string {
	var out []string
	for _, c := range s.Configs {
		out = append(out, c.Name)
	}
	return out
}

func TestGenieFlatten(t *testing.T) {
	doc := gdoc("dev-1", "Device", genieNow,
		gp{path: "WiFi.SSID.1.SSID", value: "guest-net", rw: true},
		gp{path: "WiFi.AccessPoint.1.Security.KeyPassphrase", value: "hunter2-not-real", rw: true},
		gp{path: "WiFi.AccessPoint.1.Security.PreSharedKey", value: ""},
		gp{path: "WiFi.SSID.1.Enable", value: true, typ: "xsd:boolean"},
		gp{path: "WiFi.AccessPoint.1.KeyBoolean", value: true, typ: "xsd:boolean"},
		gp{path: "DeviceInfo.UpTime", value: 12})
	d, err := genieFlatten(doc)
	if err != nil {
		t.Fatal(err)
	}
	if d.Root != "Device" || d.Manufacturer != "Acme" || d.ProductClass != "RT-1" || d.Serial != "SN0001" || d.LastInform == nil {
		t.Fatalf("device = %+v", d)
	}
	got := map[string]genieParam{}
	for _, p := range d.Params {
		got[p.Path] = p
	}
	if p := got["WiFi.AccessPoint.1.Security.KeyPassphrase"]; !p.Masked || p.Value == "hunter2-not-real" || p.Value == "" {
		t.Errorf("a passphrase = %+v", p)
	}
	if p := got["WiFi.AccessPoint.1.Security.PreSharedKey"]; p.Masked || p.Value != "" {
		t.Errorf("an empty key must stay empty and unmasked: %+v", p)
	}
	if p := got["WiFi.SSID.1.SSID"]; p.Name != "guest-net" || p.Value != "" || !p.Writable {
		t.Errorf("an SSID is a name people chose: %+v", p)
	}
	if p := got["WiFi.SSID.1.Enable"]; p.Value != "true" {
		t.Errorf("a boolean = %+v", p)
	}
	if p := got["WiFi.AccessPoint.1.KeyBoolean"]; p.Masked || p.Value != "true" {
		t.Errorf("a boolean is no secret even when its name looks like one: %+v", p)
	}
	if p := got["DeviceInfo.UpTime"]; p.Value != "12" || p.At == nil || !p.At.Equal(genieNow) {
		t.Errorf("a number = %+v", p)
	}
	if !got["WiFi.SSID"].Object || !got["WiFi.SSID.1"].Object {
		t.Errorf("objects are kept: %+v", got["WiFi.SSID"])
	}
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), "hunter2") {
		t.Error("a secret is in the raw file")
	}
}

func TestGenieFlattenNoModel(t *testing.T) {
	if _, err := genieFlatten(map[string]any{"_id": "dev-1"}); err == nil || !strings.Contains(err.Error(), "next inform") {
		t.Errorf("err = %v", err)
	}
}

func TestGenieTime(t *testing.T) {
	if got := genieTime("2026-12-30T12:00:00Z"); got == nil || !got.Equal(genieNow) {
		t.Errorf("ISO = %v", got)
	}
	if got := genieTime(json.Number("1798632000000")); got == nil || !got.Equal(genieNow) {
		t.Errorf("milliseconds = %v", got)
	}
	for _, v := range []any{"yesterday", json.Number("0"), nil, 12} {
		if got := genieTime(v); got != nil {
			t.Errorf("%v = %v", v, got)
		}
	}
}

func TestParseGenieACS098(t *testing.T) {
	snap, err := ParseGenieACS("tr069", geniePull(t, tr098Doc(genieNow.Add(-time.Minute), time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.Kind != model.KindRouter || r.Vendor != "Acme" || r.Model != "RT-1" || r.OSVersion != "1.2.3" ||
		r.MgmtIP != "10.0.0.1" || r.Status == model.StatusUnknown {
		t.Fatalf("router = %+v", r)
	}
	var lan, wan *model.Network
	for i := range snap.Routers[0].Networks {
		switch snap.Routers[0].Networks[i].Role {
		case model.RoleLAN:
			lan = &snap.Routers[0].Networks[i]
		case model.RoleWAN:
			wan = &snap.Routers[0].Networks[i]
		}
	}
	if lan == nil || lan.CIDR != "10.0.0.0/24" || lan.DHCPStart != "10.0.0.100" || lan.DHCPEnd != "10.0.0.199" {
		t.Errorf("LAN = %+v", lan)
	}
	if wan == nil || wan.Address != "10.20.0.2" || wan.Gateway != "10.20.0.1" || !wan.Up {
		t.Errorf("WAN = %+v", wan)
	}
	if len(snap.Routers[0].Forwards) != 1 || snap.Routers[0].Forwards[0].ExtPort != "8080" || snap.Routers[0].Forwards[0].IntPort != "80" ||
		snap.Routers[0].Forwards[0].IntIP != "10.0.0.60" || snap.Routers[0].Forwards[0].Protocol != "tcp" || !snap.Routers[0].Forwards[0].Enabled {
		t.Errorf("forwards = %+v", snap.Routers[0].Forwards)
	}
	leases := map[string]model.Lease{}
	for _, l := range snap.Routers[0].Leases {
		leases[l.IP] = l
	}
	if l, ok := leases["10.0.0.50"]; !ok || !l.Static || l.MAC != "02:00:00:00:00:50" {
		t.Errorf("static lease = %+v", leases)
	}
	if l, ok := leases["10.0.0.60"]; !ok || l.Static || l.Hostname != "pc-01" {
		t.Errorf("dynamic lease = %+v", leases)
	}
	if len(snap.WiFi) != 1 || len(snap.WiFi[0].Radios) != 1 || snap.WiFi[0].Radios[0].Band != model.Band24 || snap.WiFi[0].Radios[0].Channel != 6 {
		t.Fatalf("wifi = %+v", snap.WiFi)
	}
	if c := snap.WiFi[0].Clients; len(c) != 1 || c[0].MAC != "02:00:00:00:00:70" || c[0].SignalDBm != -61 {
		t.Errorf("wifi clients = %+v", c)
	}
	for _, w := range snap.Warnings {
		if strings.Contains(w, "GenieACS has no such parameters") && !strings.Contains(w, "port forwards") && !strings.Contains(w, "Wi-Fi") {
			t.Errorf("a part reported missing: %s", w)
		}
	}

	// The configuration: capabilities, writable parameters only, no secret.
	if names := genieNames(snap); len(names) != 1 || names[0] != ConfigGenieACS {
		t.Fatalf("configs = %v", names)
	}
	cfg := snap.Configs[0]
	for _, want := range []string{"TR-098 (InternetGatewayDevice)", "Wi-Fi 1 on/off = writable (InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.Enable)",
		"Wi-Fi 1 password = writable", "Wi-Fi 1 channel = writable", "[InternetGatewayDevice.LANDevice.1.WLANConfiguration.1]", "Channel = 6"} {
		if !strings.Contains(cfg.Content, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg.Content)
		}
	}
	if strings.Contains(cfg.Content, "hunter2") || cfg.Masked != 1 {
		t.Errorf("masked = %d, config:\n%s", cfg.Masked, cfg.Content)
	}
	if strings.Contains(cfg.Content, "ConnectionStatus") || strings.Contains(cfg.Content, "ExternalIPAddress") {
		t.Errorf("a read-only state is in the configuration:\n%s", cfg.Content)
	}
}

// A value read longer ago than three inform intervals (at least an hour) says
// nothing of now.
func TestParseGenieACSAge(t *testing.T) {
	snap, err := ParseGenieACS("tr069", geniePull(t, tr098Doc(genieNow.Add(-time.Minute), 3*time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Health) != 0 {
		t.Errorf("a WAN state from 3 hours ago counted: %+v", snap.Health)
	}
	fresh, err := ParseGenieACS("tr069", geniePull(t, tr098Doc(genieNow.Add(-time.Minute), 30*time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh.Health) != 1 {
		t.Errorf("a WAN state from 30 minutes ago didn't count: %+v", fresh.Health)
	}
}

// A router that has been silent for longer has the status unknown, and no
// Wi-Fi clients or gateways are shown as current.
func TestParseGenieACSSilent(t *testing.T) {
	for name, last := range map[string]time.Time{"long ago": genieNow.Add(-48 * time.Hour), "never": {}} {
		doc := tr098Doc(last, time.Minute)
		if last.IsZero() {
			delete(doc, "_lastInform")
		}
		snap, err := ParseGenieACS("tr069", geniePull(t, doc))
		if err != nil {
			t.Fatal(err)
		}
		if r := device(snap, deviceKey); r == nil || r.Status != model.StatusUnknown {
			t.Errorf("%s: router = %+v", name, r)
		}
		if len(snap.Health) != 0 || len(snap.WiFi) != 0 {
			t.Errorf("%s: gateways %v, wifi %v", name, snap.Health, snap.WiFi)
		}
		found := false
		for _, w := range snap.Warnings {
			found = found || strings.Contains(w, "last reported to GenieACS")
		}
		if !found {
			t.Errorf("%s: no warning, got %v", name, snap.Warnings)
		}
	}
}

func TestParseGenieACS181(t *testing.T) {
	p := func(path string, v any) gp { return gp{path: path, value: v} }
	rw := func(path string, v any) gp { g := p(path, v); g.rw = true; return g }
	doc := gdoc("02-RT2-SN0002", "Device", genieNow.Add(-time.Minute),
		p("DeviceInfo.Manufacturer", "Acme"),
		p("DeviceInfo.ModelName", "RT-2"),
		p("Ethernet.Interface.1.Status", "Up"),
		p("Ethernet.Interface.1.Upstream", "false"),
		p("IP.Interface.1.Name", "lan"),
		p("IP.Interface.1.Enable", "true"),
		p("IP.Interface.1.Status", "Up"),
		p("IP.Interface.1.IPv4Address.1.Enable", "true"),
		p("IP.Interface.1.IPv4Address.1.IPAddress", "10.0.0.1"),
		p("IP.Interface.1.IPv4Address.1.SubnetMask", "255.255.255.0"),
		p("IP.Interface.2.Name", "wan"),
		p("IP.Interface.2.Enable", "true"),
		p("IP.Interface.2.Status", "Up"),
		p("IP.Interface.2.IPv4Address.1.Enable", "true"),
		p("IP.Interface.2.IPv4Address.1.IPAddress", "10.20.0.2"),
		p("IP.Interface.2.IPv4Address.1.SubnetMask", "255.255.255.252"),
		p("Routing.Router.1.IPv4Forwarding.1.Enable", "true"),
		p("Routing.Router.1.IPv4Forwarding.1.Interface", "Device.IP.Interface.2."),
		p("Routing.Router.1.IPv4Forwarding.1.GatewayIPAddress", "10.20.0.1"),
		p("DHCPv4.Server.Pool.1.Enable", "true"),
		p("DHCPv4.Server.Pool.1.Interface", "Device.IP.Interface.1."),
		p("DHCPv4.Server.Pool.1.MinAddress", "10.0.0.100"),
		p("DHCPv4.Server.Pool.1.MaxAddress", "10.0.0.199"),
		p("DHCPv4.Server.Pool.1.StaticAddress.1.Enable", "true"),
		p("DHCPv4.Server.Pool.1.StaticAddress.1.Yiaddr", "10.0.0.50"),
		p("DHCPv4.Server.Pool.1.StaticAddress.1.Chaddr", "02:00:00:00:00:50"),
		p("Hosts.Host.1.PhysAddress", "02:00:00:00:00:60"),
		p("Hosts.Host.1.IPAddress", "10.0.0.60"),
		p("Hosts.Host.1.HostName", "pc-01"),
		p("Hosts.Host.1.AddressSource", "DHCP"),
		p("Hosts.Host.1.Active", "true"),
		p("NAT.PortMapping.1.Enable", "true"),
		p("NAT.PortMapping.1.Interface", "Device.IP.Interface.2."),
		p("NAT.PortMapping.1.ExternalPort", 2222),
		p("NAT.PortMapping.1.InternalPort", 22),
		p("NAT.PortMapping.1.InternalClient", "10.0.0.60"),
		p("NAT.PortMapping.1.Protocol", "TCP"),
		p("WiFi.Radio.1.Enable", "true"),
		p("WiFi.Radio.1.OperatingFrequencyBand", "5GHz"),
		rw("WiFi.Radio.1.Channel", 36),
		p("WiFi.SSID.1.Enable", "true"),
		p("WiFi.SSID.1.Status", "Up"),
		p("WiFi.SSID.1.LowerLayers", "Device.WiFi.Radio.1."),
		p("WiFi.SSID.1.BSSID", "02:00:00:00:00:03"),
		rw("WiFi.SSID.1.SSID", "guest-net"),
		p("WiFi.AccessPoint.1.SSIDReference", "Device.WiFi.SSID.1."),
		rw("WiFi.AccessPoint.1.Security.KeyPassphrase", "hunter2-not-real"),
		p("WiFi.AccessPoint.1.AssociatedDevice.1.MACAddress", "02:00:00:00:00:70"),
		p("WiFi.AccessPoint.1.AssociatedDevice.1.SignalStrength", "-48"),
		p("WiFi.AccessPoint.1.AssociatedDevice.1.Active", "true"),
	)
	snap, err := ParseGenieACS("tr069", geniePull(t, doc))
	if err != nil {
		t.Fatal(err)
	}
	if r := device(snap, deviceKey); r == nil || r.Model != "RT-2" || r.Status == model.StatusUnknown {
		t.Fatalf("router = %+v", r)
	}
	roles := map[string]model.Network{}
	for _, n := range snap.Routers[0].Networks {
		roles[n.Name] = n
	}
	if n := roles["lan"]; n.Role != model.RoleLAN || n.CIDR != "10.0.0.0/24" || n.DHCPStart != "10.0.0.100" {
		t.Errorf("lan = %+v", n)
	}
	if n := roles["wan"]; n.Role != model.RoleWAN || n.Address != "10.20.0.2" || n.Gateway != "10.20.0.1" || !n.Up {
		t.Errorf("wan = %+v", n)
	}
	if len(snap.Health) != 1 || snap.Health[0].Name != "wan" {
		t.Errorf("gateways = %+v", snap.Health)
	}
	if len(snap.Routers[0].Forwards) != 1 || snap.Routers[0].Forwards[0].Interface != "wan" || snap.Routers[0].Forwards[0].ExtPort != "2222" || snap.Routers[0].Forwards[0].IntPort != "22" {
		t.Errorf("forwards = %+v", snap.Routers[0].Forwards)
	}
	if len(snap.Routers[0].Leases) != 2 {
		t.Errorf("leases = %+v", snap.Routers[0].Leases)
	}
	if len(snap.WiFi) != 1 || len(snap.WiFi[0].Radios) != 1 || snap.WiFi[0].Radios[0].Band != model.Band5 ||
		len(snap.WiFi[0].Clients) != 1 || snap.WiFi[0].Clients[0].SignalDBm != -48 || snap.WiFi[0].Clients[0].Band != model.Band5 {
		t.Errorf("wifi = %+v", snap.WiFi)
	}
	cfg := snap.Configs[0].Content
	for _, want := range []string{"TR-181 (Device)", "Wi-Fi 1 password = writable (Device.WiFi.AccessPoint.1.Security.KeyPassphrase)",
		"Wi-Fi 1 channel = writable (Device.WiFi.Radio.1.Channel)", "Wi-Fi 1 on/off = read-only (Device.WiFi.SSID.1.Enable)"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	if strings.Contains(cfg, "hunter2") {
		t.Errorf("a secret is in the config:\n%s", cfg)
	}
}

// A router GenieACS knows only a little of reports what is missing, and the
// provision script as the way to fix it.
func TestParseGenieACSMissing(t *testing.T) {
	doc := gdoc("dev-1", "Device", genieNow, gp{path: "DeviceInfo.ModelName", value: "RT-3"})
	snap, err := ParseGenieACS("tr069", geniePull(t, doc))
	if err != nil {
		t.Fatal(err)
	}
	var missing int
	for _, w := range snap.Warnings {
		if strings.Contains(w, "provision script") {
			missing++
		}
	}
	if missing != 5 {
		t.Errorf("%d parts reported missing: %v", missing, snap.Warnings)
	}
	if c := snap.Configs[0].Content; !strings.Contains(c, "Wi-Fi = not reported") {
		t.Errorf("config:\n%s", c)
	}
}

func genieServer(t *testing.T, devices map[string]map[string]any, seen *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.Path)
		if r.Method != http.MethodGet || r.URL.Path != "/devices/" {
			t.Errorf("a request other than GET /devices/: %s %s", r.Method, r.URL)
			http.Error(w, "no", http.StatusMethodNotAllowed)
			return
		}
		out := []map[string]any{}
		if q := r.URL.Query().Get("query"); q != "" {
			var want map[string]string
			if err := json.Unmarshal([]byte(q), &want); err != nil {
				t.Errorf("query %q: %v", q, err)
			}
			if d, ok := devices[want["_id"]]; ok {
				out = append(out, d)
			}
		} else {
			for id := range devices {
				out = append(out, map[string]any{"_id": id})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newGenie(t *testing.T, url, id string) *GenieACS {
	t.Helper()
	c, err := NewGenieACS(config.GenieACS{Common: config.Common{Name: "tr069", URL: url}, DeviceID: id}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return genieNow }
	return c
}

func TestGenieACSCollect(t *testing.T) {
	var seen []string
	doc := tr098Doc(genieNow.Add(-time.Minute), time.Minute)
	srv := genieServer(t, map[string]map[string]any{"02-RT1-SN0001": doc}, &seen)

	// One device and no ID: it is that one. Only GETs of /devices/ are sent.
	snap, err := newGenie(t, srv.URL+"/", "").Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r := device(snap, deviceKey); r == nil || r.Model != "RT-1" {
		t.Errorf("router = %+v", r)
	}
	if len(seen) != 2 {
		t.Errorf("requests = %v", seen)
	}
	// With the ID: one request.
	seen = nil
	if _, err := newGenie(t, srv.URL, " 02-RT1-SN0001 ").Collect(context.Background()); err != nil || len(seen) != 1 {
		t.Errorf("err = %v, requests = %v", err, seen)
	}
}

func TestGenieACSFetchErrors(t *testing.T) {
	var seen []string
	doc := tr098Doc(genieNow, time.Minute)
	none := genieServer(t, nil, &seen)
	two := genieServer(t, map[string]map[string]any{"dev-a": doc, "dev-b": doc}, &seen)
	one := genieServer(t, map[string]map[string]any{"dev-a": doc}, &seen)
	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>GenieACS</html>")) }))
	defer html.Close()
	empty := genieServer(t, map[string]map[string]any{"dev-c": {"_id": "dev-c"}}, &seen)

	for name, c := range map[string]struct {
		url, id, want string
	}{
		"no device reported":    {none.URL, "", "no router has reported"},
		"several, no ID":        {two.URL, "", "dev-a, dev-b"},
		"an ID that is unknown": {one.URL, "dev-z", `no device with the ID "dev-z"`},
		"not the API":           {html.URL, "", "port 7557"},
		"no parameters yet":     {empty.URL, "dev-c", "next inform"},
	} {
		if _, err := newGenie(t, c.url, c.id).Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
	for _, bad := range []string{"", "ftp://acs", "acs:7557"} {
		if _, err := NewGenieACS(config.GenieACS{Common: config.Common{Name: "tr069", URL: bad}}, nil); err == nil {
			t.Errorf("url %q accepted", bad)
		}
	}
}

// The proxy's login goes out with each request, when there is one.
func TestGenieACSProxyLogin(t *testing.T) {
	var user, pass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ = r.BasicAuth()
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	c, err := NewGenieACS(config.GenieACS{Common: config.Common{Name: "tr069", URL: srv.URL}, Username: "reader", Password: "not-real"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Fetch(context.Background())
	if user != "reader" || pass != "not-real" {
		t.Errorf("login = %q %q", user, pass)
	}
}
