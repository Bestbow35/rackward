package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Name hints from DNS / DHCP servers (M15, decision 0030) name the devices
// other sources find, by MAC first, else by the one device with the address.
// They rank below a device's own name and an alias someone gave it, above an
// announced hostname; they never make a device or merge two.
func TestNameHints(t *testing.T) {
	uni := collector.NewSnapshot("unifi", "unifi")
	client := func(mac, ip, name string, rank int) {
		uni.Devices = append(uni.Devices, model.Device{Key: "client:" + mac, Kind: model.KindClient, Observed: true,
			Name: name, NameRank: rank, MgmtIP: ip})
		uni.Interfaces = append(uni.Interfaces, model.Interface{DeviceKey: "client:" + mac, MAC: mac})
	}
	client("02:00:00:00:00:01", "10.0.0.101", "android-3f2a", model.NameLease)    // announced: a hint replaces it
	client("02:00:00:00:00:02", "10.0.0.102", "Office printer", model.NameChosen) // an alias: stays
	client("02:00:00:00:00:03", "10.0.0.103", "", 0)                              // nameless: named by address
	client("02:00:00:00:00:04", "10.0.0.104", "", 0)                              // two devices share .104 below
	client("02:00:00:00:00:05", "10.0.0.104", "", 0)
	pve := collector.NewSnapshot("pve", "proxmox")
	pve.Devices = append(pve.Devices, model.Device{Key: "node", Kind: model.KindServer, Name: "pve-01", Serial: "S1",
		MgmtIP: "10.0.0.10"})

	dns := collector.NewSnapshot("pihole", "pihole")
	dns.Names = []model.NameHint{
		{MAC: "02:00:00:00:00:01", IP: "10.0.0.101", Name: "pixel-8", Rank: model.NameLease},    // ties: no change
		{MAC: "02:00:00:00:00:01", IP: "10.0.0.101", Name: "sam-phone", Rank: model.NameChosen}, // beats it
		{MAC: "02:00:00:00:00:02", Name: "printer.lan", Rank: model.NameChosen},                 // ties the alias
		{IP: "10.0.0.103", Name: "nas.lan", Rank: model.NameChosen},
		{IP: "10.0.0.104", Name: "ambiguous.lan", Rank: model.NameChosen},
		{IP: "10.0.0.10", Name: "proxmox.lan", Rank: model.NameChosen}, // a self-reported name stays
		{IP: "10.0.0.200", Name: "stale.lan", Rank: model.NameChosen},  // nothing has it: no device
		{MAC: "02:00:00:00:00:99", Name: "gone-laptop", Rank: model.NameLease},
	}
	res := Correlate([]*collector.Snapshot{uni, pve, dns})
	if len(res.Devices) != 6 {
		t.Fatalf("hints made or merged devices: %d %+v", len(res.Devices), res.Devices)
	}
	byIP := map[string][]string{}
	for _, d := range res.Devices {
		byIP[d.MgmtIP] = append(byIP[d.MgmtIP], d.Name)
	}
	for ip, want := range map[string]string{"10.0.0.101": "sam-phone", "10.0.0.102": "Office printer",
		"10.0.0.103": "nas.lan", "10.0.0.10": "pve-01"} {
		if len(byIP[ip]) != 1 || byIP[ip][0] != want {
			t.Errorf("%s = %v, want %q", ip, byIP[ip], want)
		}
	}
	for _, n := range byIP["10.0.0.104"] {
		if n != "" {
			t.Errorf("an address two devices share named one: %v", byIP["10.0.0.104"])
		}
	}
	for _, d := range res.Devices {
		for _, s := range d.Sources {
			if s == "pihole" {
				t.Errorf("a hint made %s seen by the DNS server", d.Name)
			}
		}
	}
}

// Among observed records only, the best-ranked name wins, whatever order the
// sources come in: a UniFi alias over a router's announced hostname.
func TestObservedNameRank(t *testing.T) {
	rtr := collector.NewSnapshot("gw", "openwrt")
	rtr.Devices = append(rtr.Devices, model.Device{Key: "client:a", Kind: model.KindClient, Observed: true,
		Name: "esp-12ab", NameRank: model.NameLease})
	rtr.Interfaces = append(rtr.Interfaces, model.Interface{DeviceKey: "client:a", MAC: "02:00:00:00:00:0a"})
	uni := collector.NewSnapshot("unifi", "unifi")
	uni.Devices = append(uni.Devices, model.Device{Key: "client:a", Kind: model.KindClient, Observed: true,
		Name: "Garage door", NameRank: model.NameChosen})
	uni.Interfaces = append(uni.Interfaces, model.Interface{DeviceKey: "client:a", MAC: "02:00:00:00:00:0a"})
	res := Correlate([]*collector.Snapshot{rtr, uni})
	if len(res.Devices) != 1 || res.Devices[0].Name != "Garage door" {
		t.Errorf("devices = %+v", res.Devices)
	}
}
