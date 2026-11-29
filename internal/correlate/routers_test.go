package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A router OS in a VM reports itself (MayBeGuest): it merges with the guest
// that shares its MAC, the device becomes a router, and its router info,
// gateway health and ARP hosts land where they belong (M13, decision 0028).
func TestRouterVMMergesWithItsGuest(t *testing.T) {
	pve := collector.NewSnapshot("pve", "proxmox")
	pve.Devices = append(pve.Devices, model.Device{Key: "node", Kind: model.KindServer, Name: "pve-01", Serial: "S1",
		MACs: []string{"02:00:00:00:00:03"}})
	pve.Guests = append(pve.Guests,
		model.Device{Key: "qemu:112", Kind: model.KindOther, Name: "openwrt", GuestKind: model.GuestVM, ParentKey: "node", GuestID: "112"},
		model.Device{Key: "qemu:113", Kind: model.KindOther, Name: "radarr", GuestKind: model.GuestVM, ParentKey: "node", GuestID: "113"})
	pve.Interfaces = append(pve.Interfaces,
		model.Interface{DeviceKey: "qemu:112", Name: "net0", MAC: "02:00:00:00:01:01"},
		model.Interface{DeviceKey: "qemu:112", Name: "net1", MAC: "02:00:00:00:01:02"},
		model.Interface{DeviceKey: "qemu:113", Name: "net0", MAC: "02:00:00:00:50:12"})

	ow := collector.NewSnapshot("gw", "openwrt")
	ow.Devices = append(ow.Devices,
		model.Device{Key: "router", Kind: model.KindRouter, Name: "gw-lab-01", OS: "OpenWrt", MayBeGuest: true,
			MACs: []string{"02:00:00:00:01:01", "02:00:00:00:01:02"}, MgmtIP: "10.0.0.140"},
		model.Device{Key: "client:02:00:00:00:50:12", Kind: model.KindClient, Observed: true, MgmtIP: "10.0.50.12", Name: "radarr"},
		model.Device{Key: "client:02:00:00:00:00:03", Kind: model.KindClient, Observed: true, MgmtIP: "10.0.0.3"})
	ow.Interfaces = append(ow.Interfaces,
		model.Interface{DeviceKey: "router", Name: "eth0", MAC: "02:00:00:00:01:01", Kind: model.IfEthernet},
		model.Interface{DeviceKey: "router", Name: "eth1", MAC: "02:00:00:00:01:02", Kind: model.IfEthernet},
		model.Interface{DeviceKey: "client:02:00:00:00:50:12", MAC: "02:00:00:00:50:12"},
		model.Interface{DeviceKey: "client:02:00:00:00:00:03", MAC: "02:00:00:00:00:03"})
	ow.Addresses = append(ow.Addresses, model.Address{DeviceKey: "client:02:00:00:00:50:12", IP: "10.0.50.12"})
	ow.Health = append(ow.Health, model.Health{DeviceKey: "router", Kind: model.HealthGateway, Name: "wan", Status: model.HealthOK, Source: "openwrt"})
	ow.HealthRead = []string{"router"}
	ow.Routers = []model.RouterInfo{{DeviceKey: "router", Kind: "openwrt", Source: "gw",
		Forwards: []model.Forward{{Protocol: "tcp", ExtPort: "7878", IntIP: "10.0.50.12", Enabled: true}}}}

	res := Correlate([]*collector.Snapshot{pve, ow})
	if len(res.Devices) != 3 {
		t.Fatalf("want host + 2 guests, got %d: %+v (notes %v)", len(res.Devices), res.Devices, res.Notes)
	}
	var rtr, radarr, host *model.Device
	for i := range res.Devices {
		switch d := &res.Devices[i]; {
		case d.GuestID == "112":
			rtr = d
		case d.GuestID == "113":
			radarr = d
		case d.Serial == "S1":
			host = d
		}
	}
	if rtr == nil || rtr.Kind != model.KindRouter || rtr.GuestKind != model.GuestVM || rtr.OS != "OpenWrt" || rtr.Observed {
		t.Fatalf("router VM = %+v", rtr)
	}
	if radarr == nil || radarr.MgmtIP != "10.0.50.12" {
		t.Errorf("an ARP entry gives the guest its address: %+v", radarr)
	}
	if host == nil || host.Kind != model.KindServer {
		t.Errorf("host = %+v", host)
	}
	if len(res.Routers) != 1 || res.Routers[0].DeviceID != rtr.ID || res.Routers[0].DeviceKey != "" {
		t.Errorf("router info = %+v", res.Routers)
	}
	if len(res.Health) != 1 || res.Health[0].DeviceID != rtr.ID {
		t.Errorf("gateway health = %+v", res.Health)
	}
}

// A physical router reporting itself stays one physical device: MayBeGuest
// only lifts the guest / physical veto, it doesn't make anything a guest.
func TestPhysicalRouterStaysPhysical(t *testing.T) {
	uni := collector.NewSnapshot("unifi", "unifi")
	uni.Devices = append(uni.Devices, model.Device{Key: "client:02:00:00:00:02:01", Kind: model.KindClient, Observed: true,
		Name: "fw", MgmtIP: "10.0.0.2"})
	uni.Interfaces = append(uni.Interfaces, model.Interface{DeviceKey: "client:02:00:00:00:02:01", MAC: "02:00:00:00:02:01"})
	opn := collector.NewSnapshot("fw", "opnsense")
	opn.Devices = append(opn.Devices, model.Device{Key: "router", Kind: model.KindRouter, Name: "fw-lab-01", MayBeGuest: true,
		MACs: []string{"02:00:00:00:02:01"}})
	opn.Interfaces = append(opn.Interfaces, model.Interface{DeviceKey: "router", Name: "igb0", MAC: "02:00:00:00:02:01"})
	res := Correlate([]*collector.Snapshot{uni, opn})
	if len(res.Devices) != 1 || res.Devices[0].Kind != model.KindRouter || res.Devices[0].IsGuest() || res.Devices[0].Name != "fw-lab-01" {
		t.Errorf("devices = %+v", res.Devices)
	}
}
