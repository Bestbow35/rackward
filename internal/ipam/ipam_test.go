package ipam

import (
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

var now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

func dev(id, name string, kind model.DeviceKind, macs ...string) diff.Device {
	return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, MACs: macs, Status: model.StatusUp, Source: "t"},
		Present: true, LastSeen: now}
}

func state() *diff.State {
	gone := dev("old", "old-laptop", model.KindClient, "02:00:00:00:00:09")
	gone.Present, gone.LastSeen = false, now.Add(-72*time.Hour)
	guest := dev("vm", "web-01", model.KindServer)
	guest.GuestKind, guest.ParentID = model.GuestVM, "sw"
	soon := now.Add(time.Hour)
	past := now.Add(-time.Hour)
	return &diff.State{
		Devices: []diff.Device{
			dev("gw", "gw-01", model.KindRouter), dev("sw", "sw-core-01", model.KindSwitch),
			dev("nas", "nas-01", model.KindServer, "02:00:00:00:00:02"), dev("pi", "pi-01", model.KindClient, "02:00:00:00:00:03"),
			dev("dock", "docker-01", model.KindServer), gone, guest,
		},
		Interfaces: []model.Interface{
			{DeviceID: "sw", Name: "Port 1", Kind: model.IfRJ45, PortIndex: 1, OperUp: true, NativeVLAN: 1, TaggedVLANs: []int{20}},
			{DeviceID: "sw", Name: "Port 2", Kind: model.IfRJ45, PortIndex: 2, OperUp: true, NativeVLAN: 20},
			{DeviceID: "sw", Name: "Port 3", Kind: model.IfRJ45, PortIndex: 3, VLANAll: true, NativeVLAN: 1},
			{DeviceID: "sw", Name: "Port 4", Kind: model.IfRJ45, PortIndex: 4}, // no VLANs known
			{DeviceID: "nas", Name: "bond0.30", Kind: model.IfVLAN, NativeVLAN: 30},
			{DeviceID: "vm", Name: "net0", Kind: model.IfVirtual, NativeVLAN: 20},
		},
		Addresses: []model.Address{
			{DeviceID: "gw", Interface: "br-lan", IP: "10.0.1.1", PrefixLen: 24, Source: "openwrt"},
			{DeviceID: "nas", Interface: "bond0", IP: "10.0.1.5", PrefixLen: 24, Source: "truenas"},
			{DeviceID: "nas", Interface: "bond0.30", IP: "10.0.30.5", PrefixLen: 24, Source: "truenas"},
			{DeviceID: "pi", IP: "10.0.1.150", Source: "unifi"},
			{DeviceID: "pi", IP: "10.0.1.5", Source: "unifi"}, // the conflict
			{DeviceID: "dock", Interface: "eth0", IP: "10.0.1.7", PrefixLen: 24, Source: "docker"},
			{DeviceID: "dock", Interface: "docker0", IP: "172.17.0.1", PrefixLen: 16, Source: "docker"},
			{DeviceID: "old", IP: "10.0.1.120", Source: "unifi"},
			{DeviceID: "vm", Interface: "net0", IP: "10.0.20.9", PrefixLen: 24, Source: "proxmox"},
			{DeviceID: "pi", IP: "192.0.2.77", Source: "unifi"},
		},
		Links: []diff.Link{{Link: model.Link{A: model.Endpoint{DeviceID: "sw", Interface: "Port 1"},
			B: model.Endpoint{DeviceID: "nas", Interface: "bond0"}}, Status: diff.LinkUp}},
		Routers: []model.RouterInfo{{Kind: "openwrt", Source: "openwrt", DeviceID: "gw",
			Networks: []model.Network{
				{Name: "lan", Role: model.RoleLAN, Address: "10.0.1.1", CIDR: "10.0.1.0/24", DHCPStart: "10.0.1.100", DHCPEnd: "10.0.1.199"},
				{Name: "iot", Role: model.RoleLAN, VLAN: 20, Address: "10.0.20.1", CIDR: "10.0.20.0/24"},
				{Name: "wan", Role: model.RoleWAN, Address: "203.0.113.5", CIDR: "203.0.113.0/24", Gateway: "203.0.113.1"},
			},
			Leases: []model.Lease{
				{IP: "10.0.1.150", MAC: "02:00:00:00:00:03", Hostname: "pi", Expires: &soon},
				{IP: "10.0.1.160", MAC: "02:00:00:00:00:02", Hostname: "nas", Static: true}, // a reservation, device not on it now
				{IP: "10.0.1.170", MAC: "02:00:00:00:00:44", Hostname: "gone-phone", Expires: &past},
			}}},
		DNS: []model.DNSServer{{Kind: "pihole", Source: "pihole", DHCP: true,
			Pools: []model.DHCPPool{{Subnet: "10.0.30.0/24", Start: "10.0.30.100", End: "10.0.30.200", Name: "storage"}}}},
		Conflicts: []diff.Conflict{{IP: "10.0.1.5", DeviceIDs: []string{"nas", "pi"}, Since: now, LastSeen: now}},
	}
}

func TestBuild(t *testing.T) {
	r := Build(state(), nil, nil, now)
	subs := map[string]Subnet{}
	for _, s := range r.Subnets {
		subs[s.CIDR] = s
	}
	if r.Have.Routers != 1 || r.Have.DHCP != 1 || r.Have.PortVLANs != 1 {
		t.Errorf("have %+v", r.Have)
	}
	if _, ok := subs["172.17.0.0/16"]; ok {
		t.Error("docker0's network is container plumbing, not a subnet")
	}
	lan := subs["10.0.1.0/24"]
	if lan.Name != "lan" || lan.Role != model.RoleLAN || lan.Gateway != "10.0.1.1" || lan.Size != 254 ||
		!slices.Equal(lan.Sources, []string{"router openwrt", "interfaces"}) {
		t.Fatalf("lan %+v", lan)
	}
	uses := map[string]IP{}
	for _, ip := range lan.IPs {
		uses[ip.IP] = ip
	}
	for ip, u := range map[string]string{"10.0.1.1": UseGateway, "10.0.1.5": UseStatic, "10.0.1.7": UseStatic,
		"10.0.1.150": UseDynamic, "10.0.1.160": UseReserved, "10.0.1.120": UsePool, "10.0.1.170": UsePool} {
		if uses[ip].Use != u {
			t.Errorf("%s: use %q, want %q (%+v)", ip, uses[ip].Use, u, uses[ip])
		}
	}
	if x := uses["10.0.1.5"]; !x.Conflict || len(x.Devices) != 2 {
		t.Errorf("conflict row %+v", x)
	}
	if x := uses["10.0.1.160"]; len(x.Devices) != 1 || !x.Devices[0].FromLease || x.Devices[0].ID != "nas" || !x.Active {
		t.Errorf("reservation row %+v", x)
	}
	if x := uses["10.0.1.120"]; x.Active || x.Devices[0].Present || x.LastSeen == nil {
		t.Errorf("a gone device's address: kept, not active, last seen: %+v", x)
	}
	if x := uses["10.0.1.170"]; x.Active || !x.Lease.Expired {
		t.Errorf("an expired lease %+v", x)
	}
	// In use now: gateway, .5, .7, .150, .160 (a reservation is in use).
	if lan.Used != 5 || lan.Counts.Gateway != 1 || lan.Counts.Static != 2 || lan.Counts.Dynamic != 1 || lan.Counts.Reserved != 1 {
		t.Errorf("used %d %+v", lan.Used, lan.Counts)
	}
	// Free: .2-.4, .6, .8-.99 outside the pool; the pool minus .120 (a gone device's) and .150/.160.
	if lan.NextFree != "10.0.1.2" || !lan.Scanned {
		t.Errorf("next free %q", lan.NextFree)
	}
	if lan.Free[0] != (Range{Start: "10.0.1.2", End: "10.0.1.4", Count: 3}) {
		t.Errorf("free %+v", lan.Free[:3])
	}
	var inPool int64
	for _, f := range lan.Free {
		if f.InPool {
			inPool += f.Count
		}
	}
	if inPool != 100-3 || lan.FreeAll != 254-6 {
		t.Errorf("free in pool %d, free %d", inPool, lan.FreeAll)
	}

	if s := subs["10.0.30.0/24"]; s.VLAN != 30 || s.Name != "storage" || len(s.Pools) != 1 ||
		!slices.Contains(s.Sources, "dhcp pihole") {
		t.Errorf("storage %+v", s)
	}
	if w := subs["203.0.113.0/24"]; w.Self != "203.0.113.5" || w.Scanned || w.Size != 0 || w.Role != model.RoleWAN {
		t.Errorf("wan %+v", w)
	}
	if len(r.Outside) != 1 || r.Outside[0].IP != "192.0.2.77" {
		t.Errorf("outside %+v", r.Outside)
	}
	if len(r.Conflicts) != 1 || len(r.Conflicts[0].Devices) != 2 || r.Conflicts[0].Devices[0].Name != "nas-01" {
		t.Errorf("conflicts %+v", r.Conflicts)
	}

	// VLAN matrix.
	if len(r.Switches) != 1 || len(r.Switches[0].Ports) != 3 {
		t.Fatalf("switches %+v", r.Switches)
	}
	p1 := r.Switches[0].Ports[0]
	if p1.Name != "Port 1" || p1.Native != 1 || !slices.Equal(p1.Tagged, []int{20}) || p1.PeerName != "nas-01" || p1.PeerPort != "bond0" {
		t.Errorf("port 1 %+v", p1)
	}
	if !r.Switches[0].Ports[2].All {
		t.Errorf("port 3 passes every VLAN")
	}
	vl := map[int]VLAN{}
	for _, v := range r.VLANs {
		vl[v.ID] = v
	}
	names := func(v VLAN) []string {
		var n []string
		for _, d := range v.Devices {
			n = append(n, d.Name)
		}
		return n
	}
	if g := subs["10.0.20.0/24"]; g.Used != 2 || g.Counts.Gateway != 1 || g.IPs[0].Devices[0].ID != "gw" {
		t.Errorf("a router's address in a network its device doesn't report is still its gateway: %+v", g)
	}
	if v := vl[20]; v.Name != "iot" || v.Ports != 2 || !slices.Equal(names(v), []string{"gw-01", "web-01"}) {
		t.Errorf("VLAN 20 %+v", v)
	}
	if v := vl[30]; v.Name != "storage" || !slices.Equal(names(v), []string{"nas-01"}) {
		t.Errorf("VLAN 30 %+v", v)
	}
}

func TestEmpty(t *testing.T) {
	r := Build(&diff.State{}, nil, nil, now)
	if r.Subnets == nil || r.Outside == nil || r.Conflicts == nil || r.VLANs == nil || r.Switches == nil {
		t.Errorf("lists must be [] in JSON: %+v", r)
	}
}
