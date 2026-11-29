package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A Docker host is an observed record with the address Rackward reached it
// at (M14, decision 0029). It merges with the Proxmox VM that has that
// address, and its containers become guests of that VM, not of a second
// "docker-01" device. The VM keeps its own name and kind.
func TestDockerHostMergesWithItsVM(t *testing.T) {
	pve := collector.NewSnapshot("pve", "proxmox")
	pve.Devices = append(pve.Devices, model.Device{Key: "node", Kind: model.KindServer, Name: "pve-01", Serial: "S1"})
	pve.Guests = append(pve.Guests, model.Device{Key: "qemu:120", Kind: model.KindOther, Name: "docker-vm",
		GuestKind: model.GuestVM, ParentKey: "node", GuestID: "120", Status: model.StatusUp})
	pve.Interfaces = append(pve.Interfaces, model.Interface{DeviceKey: "qemu:120", Name: "net0", MAC: "02:00:00:00:01:20"})
	pve.Addresses = append(pve.Addresses, model.Address{DeviceKey: "qemu:120", IP: "10.0.0.30"})

	dk := collector.NewSnapshot("docker-01", "docker")
	dk.Devices = append(dk.Devices, model.Device{Key: "host", Kind: model.KindServer, Name: "docker-01", Hostname: "docker-01",
		Observed: true, MgmtIP: "10.0.0.30", OS: "Debian GNU/Linux 13 (trixie)", Status: model.StatusUp})
	dk.Addresses = append(dk.Addresses, model.Address{DeviceKey: "host", IP: "10.0.0.30"})
	dk.Guests = append(dk.Guests,
		model.Device{Key: "ct:homepage", Kind: model.KindOther, Name: "homepage", ParentKey: "host",
			GuestKind: model.GuestContainer, GuestID: "homepage", Status: model.StatusUp, Image: "ghcr.io/gethomepage/homepage:latest"},
		model.Device{Key: "ct:pihole", Kind: model.KindOther, Name: "pihole", ParentKey: "host",
			GuestKind: model.GuestContainer, GuestID: "pihole", Status: model.StatusUp})
	dk.Interfaces = append(dk.Interfaces, model.Interface{DeviceKey: "ct:pihole", Name: "lan", MAC: "02:00:00:00:30:53"})
	dk.Addresses = append(dk.Addresses, model.Address{DeviceKey: "ct:pihole", IP: "10.0.0.53"})
	dk.Services = append(dk.Services, model.Service{DeviceKey: "ct:homepage", Port: 3000})

	res := Correlate([]*collector.Snapshot{pve, dk})
	var vm, home, pihole *model.Device
	for i := range res.Devices {
		switch d := &res.Devices[i]; d.Name {
		case "docker-vm":
			vm = d
		case "homepage":
			home = d
		case "pihole":
			pihole = d
		case "docker-01":
			t.Errorf("a second device for the Docker host: %+v (notes %v)", d, res.Notes)
		}
	}
	if len(res.Devices) != 4 || vm == nil || home == nil || pihole == nil {
		t.Fatalf("devices = %+v (notes %v)", res.Devices, res.Notes)
	}
	if vm.GuestKind != model.GuestVM || vm.Observed || vm.Kind != model.KindOther {
		t.Errorf("vm = %+v", vm)
	}
	if home.ParentID != vm.ID || pihole.ParentID != vm.ID {
		t.Errorf("containers' parent = %q / %q, want the VM %q", home.ParentID, pihole.ParentID, vm.ID)
	}
	if home.Image != "ghcr.io/gethomepage/homepage:latest" {
		t.Errorf("image = %q", home.Image)
	}
	// The macvlan container's own address and MAC stay its own; it isn't merged into the VM.
	if pihole.MgmtIP != "" && pihole.MgmtIP != "10.0.0.53" {
		t.Errorf("pihole = %+v", pihole)
	}
	if len(res.Services) != 1 || res.Services[0].DeviceID != home.ID {
		t.Errorf("services = %+v", res.Services)
	}
}

// Without any other source the Docker host is a device of its own, its
// containers under it.
func TestDockerHostAlone(t *testing.T) {
	dk := collector.NewSnapshot("docker-01", "docker")
	dk.Devices = append(dk.Devices, model.Device{Key: "host", Kind: model.KindServer, Name: "docker-01", Observed: true,
		MgmtIP: "10.0.0.30", Status: model.StatusUp})
	dk.Guests = append(dk.Guests, model.Device{Key: "ct:a", Kind: model.KindOther, Name: "a", ParentKey: "host",
		GuestKind: model.GuestContainer, GuestID: "a", Status: model.StatusUp})
	res := Correlate([]*collector.Snapshot{dk})
	if len(res.Devices) != 2 {
		t.Fatalf("devices = %+v", res.Devices)
	}
	var host, ct *model.Device
	for i := range res.Devices {
		if res.Devices[i].GuestKind == model.GuestContainer {
			ct = &res.Devices[i]
		} else {
			host = &res.Devices[i]
		}
	}
	if host == nil || ct == nil || ct.ParentID != host.ID || host.Kind != model.KindServer || host.Name != "docker-01" {
		t.Errorf("host = %+v, container = %+v", host, ct)
	}
}
