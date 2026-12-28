package correlate

import (
	"strings"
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

// managed is a Docker host as a manager reports it, with one container; ip "" is an agent that calls its manager, which then knows
// only the host's name.
func managed(source, host, ip, container string) *collector.Snapshot {
	s := collector.NewSnapshot(source, source)
	s.Devices = append(s.Devices, model.Device{Key: "env/1:host", Kind: model.KindServer, Name: host, Hostname: host, Observed: true,
		MgmtIP: ip, Status: model.StatusUp, Source: source})
	s.Guests = append(s.Guests, model.Device{Key: "env/1:ct:" + container, Kind: model.KindOther, Name: container, ParentKey: "env/1:host",
		GuestKind: model.GuestContainer, GuestID: container, Status: model.StatusUp, Source: source})
	s.Services = append(s.Services, model.Service{DeviceKey: "env/1:ct:" + container, Port: 8080, Protocol: "tcp"})
	return s
}

func vms(ipByName map[string]string) *collector.Snapshot {
	s := collector.NewSnapshot("pve", "proxmox")
	s.Devices = append(s.Devices, model.Device{Key: "node", Kind: model.KindServer, Name: "pve-01"})
	for name, ip := range ipByName {
		s.Guests = append(s.Guests, model.Device{Key: "qemu:" + name + ip, Kind: model.KindOther, Name: name, ParentKey: "node",
			GuestKind: model.GuestVM, GuestID: name + ip, Status: model.StatusUp})
		s.Addresses = append(s.Addresses, model.Address{DeviceKey: "qemu:" + name + ip, IP: ip})
	}
	return s
}

func named(res *Result, name string) []model.Device {
	var out []model.Device
	for _, d := range res.Devices {
		if d.Name == name {
			out = append(out, d)
		}
	}
	return out
}

// Several managers of one host: the host and each container are there once (decision 0166).
func TestDockerHostReadByManyManagers(t *testing.T) {
	res := Correlate([]*collector.Snapshot{vms(map[string]string{"docker-01": "10.0.0.30"}),
		managed("dockhand", "docker-01", "10.0.0.30", "wiki"), managed("arcane", "docker-01", "", "wiki"), managed("komodo", "docker-01.example.com", "", "wiki")})
	vm, wiki := named(res, "docker-01"), named(res, "wiki")
	if len(res.Devices) != 3 || len(vm) != 1 || len(wiki) != 1 {
		t.Fatalf("devices = %+v (notes %v)", res.Devices, res.Notes)
	}
	if len(vm[0].Sources) != 4 || len(wiki[0].Sources) != 3 || wiki[0].ParentID != vm[0].ID {
		t.Errorf("vm = %+v, wiki = %+v", vm[0], wiki[0])
	}
	if len(res.Services) != 1 {
		t.Errorf("services = %+v", res.Services)
	}
	if got := res.Joined["komodo/env/1:ct:wiki"]; got != wiki[0].ID {
		t.Errorf("joined = %v", res.Joined)
	}
}

// Without the VM's own source, two managers of one host still mean the same one.
func TestDockerHostOnlyKnownByName(t *testing.T) {
	res := Correlate([]*collector.Snapshot{managed("arcane", "docker-01", "", "wiki"), managed("komodo", "docker-01", "", "wiki")})
	if len(res.Devices) != 2 {
		t.Errorf("devices = %+v (notes %v)", res.Devices, res.Notes)
	}
}

// A name alone joins nothing when it could mean two machines, is what an installer calls every machine, or the host has an address
// of its own.
func TestDockerHostNameIsNotEnough(t *testing.T) {
	two := vms(map[string]string{"docker-01": "10.0.0.30"})
	two.Guests = append(two.Guests, model.Device{Key: "qemu:copy", Kind: model.KindOther, Name: "docker-01", ParentKey: "node",
		GuestKind: model.GuestVM, GuestID: "copy", Status: model.StatusDown})
	for name, in := range map[string][]*collector.Snapshot{
		"two VMs with it": {two, managed("komodo", "docker-01", "", "wiki")},
		"debian":          {vms(map[string]string{"debian": "10.0.0.30"}), managed("komodo", "debian", "", "wiki")},
		"its own address": {vms(map[string]string{"docker-01": "10.0.0.30"}), managed("komodo", "docker-01", "10.0.0.31", "wiki")},
	} {
		res := Correlate(in)
		wiki := named(res, "wiki")
		if len(wiki) != 1 || !strings.HasPrefix(wiki[0].ParentID, "komodo/") {
			t.Errorf("%s: wiki = %+v (notes %v)", name, wiki, res.Notes)
		}
	}
}

// The same container name on two hosts is two containers.
func TestSameContainerNameOnTwoHosts(t *testing.T) {
	res := Correlate([]*collector.Snapshot{managed("arcane", "docker-01", "10.0.0.30", "wiki"), managed("komodo", "docker-02", "10.0.0.31", "wiki")})
	if got := named(res, "wiki"); len(got) != 2 {
		t.Errorf("wiki = %+v", got)
	}
}
