package proxmox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/proxmox/9.2"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// What Proxmox answered during an upgrade: the node not online, guests without
// names. The read must fail, so the inventory is left as it was. One offline
// node beside an online one is an ordinary cluster.
func TestParseNotReporting(t *testing.T) {
	edit := func(raw collector.Raw, file string, f func([]any) []any) {
		var m map[string]any
		if err := json.Unmarshal(raw[file], &m); err != nil {
			t.Fatal(err)
		}
		m["data"] = f(m["data"].([]any))
		raw[file], _ = json.Marshal(m)
	}
	raw := load(t)
	edit(raw, FileNodes, func(d []any) []any {
		for _, n := range d {
			n.(map[string]any)["status"] = "unknown"
		}
		return d
	})
	if _, err := Parse("pve", raw); err == nil || !strings.Contains(err.Error(), "no node is online") {
		t.Errorf("no node online: %v", err)
	}
	raw = load(t)
	edit(raw, FileResources, func(d []any) []any {
		g := d[0].(map[string]any)
		delete(g, "name")
		g["status"] = "unknown"
		return d
	})
	if _, err := Parse("pve", raw); err == nil || !strings.Contains(err.Error(), "no name or state") {
		t.Errorf("unnamed guest: %v", err)
	}
	raw = load(t)
	edit(raw, FileNodes, func(d []any) []any {
		return append(d, map[string]any{"node": "spare-node", "status": "offline"})
	})
	if _, err := Parse("pve", raw); err != nil {
		t.Errorf("one offline node of two: %v", err)
	}
}

func TestParse(t *testing.T) {
	snap, err := Parse("pve", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) != 1 {
		t.Fatalf("nodes = %d", len(snap.Devices))
	}
	n := snap.Devices[0]
	if n.Kind != model.KindServer || n.MgmtIP != "10.0.1.16" || n.OSVersion != "9.2.21" || n.Status != model.StatusUp {
		t.Errorf("node = %+v", n)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.DeviceKey+" "+i.Name] = i
	}
	k := n.Key + " "
	// MACs come from systemd's enx<mac> altnames; the altname itself is not kept as an alias.
	if e := ifs[k+"eno5"]; e.MAC != "02:00:00:00:00:06" || e.BondParent != "bond0" || !e.OperUp || e.Kind != model.IfEthernet {
		t.Errorf("eno5 = %+v", e)
	}
	for _, a := range ifs[k+"eno5"].Aliases {
		if strings.HasPrefix(a, "enx") {
			t.Errorf("enx altname kept as alias: %v", ifs[k+"eno5"].Aliases)
		}
	}
	if b := ifs[k+"bond0"]; b.Kind != model.IfBond || b.Bridge != "vmbr0" {
		t.Errorf("bond0 = %+v", b)
	}
	if ifs[k+"ens3f0"].MAC != "" {
		t.Error("ens3f0 has no enx altname: MAC must stay unknown, not guessed")
	}
	if len(snap.Guests) != 24 {
		t.Errorf("guests = %d", len(snap.Guests))
	}
	vms, lxcs, down := 0, 0, 0
	for _, g := range snap.Guests {
		if g.ParentKey != n.Key || g.GuestID == "" || g.Name == "" {
			t.Errorf("guest = %+v", g)
		}
		switch g.GuestKind {
		case model.GuestVM:
			vms++
		case model.GuestLXC:
			lxcs++
		}
		if g.Status == model.StatusDown {
			down++
		}
	}
	if vms != 9 || lxcs != 15 || down != 1 {
		t.Errorf("vms %d lxcs %d stopped %d", vms, lxcs, down)
	}
	// A VM with two NICs on two bridges; an LXC NIC with name= alias.
	if v := ifs["qemu:112 net1"]; v.MAC == "" || v.Bridge != "vmbr0" || v.Kind != model.IfVirtual {
		t.Errorf("qemu:112 net1 = %+v", v)
	}
	if c := ifs["lxc:100 net0"]; c.MAC == "" || c.Bridge == "" || len(c.Aliases) != 1 || c.Aliases[0] != "eth0" {
		t.Errorf("lxc:100 net0 = %+v", c)
	}
}

func TestParseGuestNets(t *testing.T) {
	snap := collector.NewSnapshot("p", Kind)
	parseGuestNets(snap, "qemu:1", "qemu", map[string]string{
		"net0": "virtio=02:00:00:AA:BB:01,bridge=vmbr0,firewall=1,tag=40",
		"net1": "e1000=02:00:00:AA:BB:02,bridge=vmbr1,link_down=1",
	})
	parseGuestNets(snap, "lxc:2", "lxc", map[string]string{
		"net0": "name=eth0,bridge=vmbr0,hwaddr=02:00:00:AA:BB:03,ip=dhcp,type=veth",
	})
	got := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		got[i.DeviceKey+" "+i.Name] = i
	}
	if i := got["qemu:1 net0"]; i.MAC != "02:00:00:aa:bb:01" || i.NativeVLAN != 40 || !i.OperUp {
		t.Errorf("net0 = %+v", i)
	}
	if i := got["qemu:1 net1"]; i.MAC != "02:00:00:aa:bb:02" || i.OperUp {
		t.Errorf("net1 = %+v", i)
	}
	if i := got["lxc:2 net0"]; i.MAC != "02:00:00:aa:bb:03" || i.Aliases[0] != "eth0" {
		t.Errorf("lxc net0 = %+v", i)
	}
}

// End to end against a fake PVE API: token header on every call, GET only.
func TestCollect(t *testing.T) {
	raw := load(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "PVEAPIToken=rackward@pve!rackward=secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/api2/json/")
		b, ok := raw[p+".json"]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c, err := New(config.Proxmox{Common: config.Common{Name: "pve", URL: srv.URL, Insecure: true},
		TokenID: "rackward@pve!rackward", TokenSecret: "secret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Guests) != 24 || len(snap.Warnings) != 0 {
		t.Errorf("guests %d warnings %v", len(snap.Guests), snap.Warnings)
	}
}

// M5: guest IPs (lxc/interfaces) and port hints from guest notes, from the recording.
func TestParseGuestIPsAndHints(t *testing.T) {
	snap, err := Parse("pve", load(t))
	if err != nil {
		t.Fatal(err)
	}
	addrs := map[string][]model.Address{}
	for _, a := range snap.Addresses {
		addrs[a.DeviceKey] = append(addrs[a.DeviceKey], a)
	}
	// Each running container reports its IPv4 on eth0, stored on net0 (same MAC).
	// Loopback and fe80:: are dropped.
	lxc := 0
	for _, g := range snap.Guests {
		if g.GuestKind != model.GuestLXC || g.Status != model.StatusUp {
			continue
		}
		lxc++
		var v4 []model.Address
		for _, a := range addrs[g.Key] {
			if strings.HasPrefix(a.IP, "fe80") || a.IP == "127.0.0.1" || a.IP == "::1" {
				t.Errorf("%s: kept %s", g.Key, a.IP)
			}
			if !strings.Contains(a.IP, ":") {
				v4 = append(v4, a)
			}
		}
		if len(v4) != 1 || v4[0].Interface != "net0" || !strings.HasPrefix(v4[0].IP, "10.") || v4[0].PrefixLen != 24 {
			t.Errorf("%s IPv4 = %+v", g.Key, v4)
		}
	}
	if lxc != 15 {
		t.Errorf("running containers = %d", lxc)
	}
	if as := addrs["lxc:100"]; len(as) != 1 || as[0].IP != "10.0.2.18" {
		t.Errorf("lxc:100 = %+v", as)
	}
	// VMs: the agent isn't running in any lab VM (HTTP 500), so no IPs from Proxmox.
	for k, as := range addrs {
		if strings.HasPrefix(k, "qemu:") {
			t.Errorf("%s has addresses %+v", k, as)
		}
	}
	// Hints: only URLs with a port (or an IP host); website links are ignored.
	var hints []string
	for _, v := range snap.Services {
		if v.Source != Kind {
			t.Errorf("hint source %q", v.Source)
		}
		hints = append(hints, v.DeviceKey+" "+v.Protocol+":"+strconv.Itoa(v.Port))
	}
	want := "lxc:100 http:3000,lxc:101 http:3000,lxc:105 http:9696,lxc:106 http:8191,lxc:107 http:8090," +
		"lxc:109 http:7878,lxc:110 http:8989,lxc:118 http:2283,lxc:121 https:5006"
	if got := strings.Join(hints, ","); got != want {
		t.Errorf("hints:\n got %s\nwant %s", got, want)
	}
}

func TestPortHints(t *testing.T) {
	desc := `<a href='https://github.com/community-scripts/ProxmoxVE'>GitHub</a>
	<img src='https://img.shields.io/badge/x'/> Web UI: http://10.0.0.5:8080/admin and HTTPS://app.lab.example:8443
	also http://10.0.0.6/ and https://[fd00::1]/ and http://host.example:99999 (bad) http://10.0.0.5:8080 (dup)`
	got := strings.Join(portHints(desc), ",")
	if want := "http:80,http:8080,https:443,https:8443"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	// Re-encoding (fixtures) keeps only the hints, no host.
	var cfg GuestConfig
	if err := json.Unmarshal([]byte(`{"data":{"description":`+strconv.Quote(desc)+`,"agent":1}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cfg)
	if s := string(b); strings.Contains(s, "10.0.0.5") || strings.Contains(s, "example") || !strings.Contains(s, `"agent":"1"`) {
		t.Fatalf("re-encoded: %s", s)
	}
	var back GuestConfig
	_ = json.Unmarshal(b, &back)
	if strings.Join(back.Data.Hints, ",") != got {
		t.Fatalf("round trip: %v", back.Data.Hints)
	}
}

func TestAgentEnabled(t *testing.T) {
	for in, want := range map[string]bool{
		`{"data":{"agent":"1"}}`: true, `{"data":{"agent":1}}`: true, `{"data":{"agent":"enabled=1,fstrim_cloned_disks=1"}}`: true,
		`{"data":{"agent":"1,fstrim_cloned_disks=1"}}`: true, `{"data":{"agent":"0"}}`: false,
		`{"data":{"agent":"enabled=0"}}`: false, `{"data":{}}`: false,
	} {
		if got := agentEnabled([]byte(in)); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
}

// The QEMU guest agent's reply (shape from the PVE API docs; no lab VM runs the
// agent, so this is synthetic): addresses go on the guest NIC with the same MAC
// (net0), others keep the guest's own interface name.
func TestParseAgentInterfaces(t *testing.T) {
	raw := load(t)
	raw[AgentInterfacesFile("dev-02", 114)] = []byte(`{"data":{"result":[
		{"name":"lo","hardware-address":"00:00:00:00:00:00","ip-addresses":[{"ip-address":"127.0.0.1","ip-address-type":"ipv4","prefix":8}]},
		{"name":"ens18","hardware-address":"02:00:00:00:00:03","ip-addresses":[
			{"ip-address":"10.0.1.126","ip-address-type":"ipv4","prefix":24},
			{"ip-address":"fd00::203","ip-address-type":"ipv6","prefix":64},
			{"ip-address":"fe80::1","ip-address-type":"ipv6","prefix":64}]},
		{"name":"docker0","hardware-address":"02:42:00:00:00:01","ip-addresses":[{"ip-address":"172.17.0.1","ip-address-type":"ipv4","prefix":16}]}]}}`)
	snap, err := Parse("pve", raw)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range snap.Addresses {
		if a.DeviceKey == "qemu:114" {
			got = append(got, a.Interface+" "+a.IP+"/"+strconv.Itoa(a.PrefixLen))
		}
	}
	if want := "docker0 172.17.0.1/16,net0 10.0.1.126/24,net0 fd00::203/64"; strings.Join(got, ",") != want {
		t.Fatalf("qemu:114 addresses = %v, want %s", got, want)
	}
}

// The agent of one VM that doesn't know a command (OPNsense), or answers
// something else, never costs the whole source (issue 49).
func TestAgentRefuses(t *testing.T) {
	want, err := Parse("pve", load(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, result := range map[string]string{
		"refused": `{"error":{"class":"CommandNotFound","desc":"The command has not been found"}}`,
		"odd":     `"later"`,
		"field":   `[{"name":7}]`,
	} {
		raw := load(t)
		raw[AgentInterfacesFile("dev-02", 114)] = []byte(`{"data":{"result":` + result + `}}`)
		raw[AgentFSFile("dev-02", 114)] = []byte(`{"data":{"result":` + result + `}}`)
		snap, err := Parse("pve", raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(snap.Devices) != len(want.Devices) {
			t.Errorf("%s: %d devices, want %d", name, len(snap.Devices), len(want.Devices))
		}
	}
	// A recording keeps the refusal.
	var fs AgentFS
	if err := json.Unmarshal([]byte(`{"data":{"result":{"error":{"class":"CommandNotFound"}}}}`), &fs); err != nil {
		t.Fatal(err)
	}
	if b, err := json.Marshal(fs); err != nil || string(b) != `{"data":{"result":{"error":{"class":"CommandNotFound"}}}}` {
		t.Errorf("recorded as %s, %v", b, err)
	}
}
