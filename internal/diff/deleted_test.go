package diff

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

const (
	macWeb = "02:00:00:00:01:01"
	macDB  = "02:00:00:00:01:02"
	macNew = "02:00:00:00:01:03"
)

type fakeGuest struct {
	id, name, mac, ip string
}

var (
	web = fakeGuest{"101", "web-01", macWeb, "10.0.0.11"}
	db  = fakeGuest{"102", "db-01", macDB, "10.0.0.12"}
)

// pve is a Proxmox snapshot: one node running these containers.
func pve(guests ...fakeGuest) *collector.Snapshot {
	s := collector.NewSnapshot("pve", "proxmox")
	s.Devices = append(s.Devices, model.Device{Key: "node:pve-01", Kind: model.KindServer, Name: "pve-01",
		Status: model.StatusUp, Source: "proxmox"})
	for _, g := range guests {
		key := "lxc:" + g.id
		s.Guests = append(s.Guests, model.Device{Key: key, Kind: model.KindOther, Name: g.name, ParentKey: "node:pve-01",
			GuestKind: model.GuestLXC, GuestID: g.id, Status: model.StatusUp, Source: "proxmox"})
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: key, Name: "net0", Kind: model.IfVirtual,
			MAC: g.mac, Source: "proxmox"})
		s.Addresses = append(s.Addresses, model.Address{DeviceKey: key, Interface: "net0", IP: g.ip, Source: "proxmox"})
	}
	return s
}

// arp is a router that still sees these hosts.
func arp(guests ...fakeGuest) *collector.Snapshot {
	s := collector.NewSnapshot("gw", "openwrt")
	for _, g := range guests {
		key := "client:" + g.mac
		s.Devices = append(s.Devices, model.Device{Key: key, Kind: model.KindClient, Hostname: g.name, MgmtIP: g.ip,
			Status: model.StatusUp, Observed: true, Source: "openwrt"})
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: key, MAC: g.mac, Kind: model.IfEthernet,
			Source: "openwrt"})
	}
	return s
}

func snaps(list ...*collector.Snapshot) map[string]*collector.Snapshot {
	out := map[string]*collector.Snapshot{}
	for _, s := range list {
		out[s.Collector] = s
	}
	return out
}

func (w *world) find(name string) *Device {
	for i := range w.state.Devices {
		if d := &w.state.Devices[i]; d.Name == name || d.Hostname == name {
			return d
		}
	}
	return nil
}

func TestDeletedGuestIsRemoved(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db)))
	id := w.device("db-01").ID

	if evs := w.cycle(snaps(pve(web))); len(evs) != 0 || w.find("db-01") == nil {
		t.Fatalf("removed after one cycle:\n%s", kinds(evs))
	}
	evs := w.cycle(snaps(pve(web)))
	want(t, evs, model.EventDeviceRemoved)
	if evs[0].DeviceID != id || evs[0].Summary != "lxc db-01 (102 on pve-01) deleted from Proxmox" {
		t.Errorf("event = %+v", evs[0])
	}
	if w.find("db-01") != nil {
		t.Error("db-01 still in the inventory")
	}
	if slices.ContainsFunc(w.state.Interfaces, func(i model.Interface) bool { return i.DeviceID == id }) ||
		slices.ContainsFunc(w.state.Addresses, func(a model.Address) bool { return a.DeviceID == id }) {
		t.Error("its interfaces or addresses stayed")
	}
	if evs := w.cycle(snaps(pve(web))); len(evs) != 0 {
		t.Errorf("not quiet afterwards:\n%s", kinds(evs))
	}
}

// A router's ARP table naming the address neither keeps the guest nor brings
// it back as a client; a restored guest returns.
func TestDeletedGuestStillInARP(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db), arp(web, db)))
	id := w.device("db-01").ID
	w.cycle(snaps(pve(web), arp(web, db)))
	want(t, w.cycle(snaps(pve(web), arp(web, db))), model.EventDeviceRemoved)
	for range 3 {
		if evs := w.cycle(snaps(pve(web), arp(web, db))); len(evs) != 0 || len(w.state.Devices) != 2 {
			t.Fatalf("came back (%d devices):\n%s", len(w.state.Devices), kinds(evs))
		}
	}
	if len(w.state.Removed) != 1 || w.state.Removed[0].MAC != macDB {
		t.Fatalf("removed = %+v", w.state.Removed)
	}

	want(t, w.cycle(snaps(pve(web, db), arp(web, db))), model.EventDeviceNew)
	if got := w.device("db-01").ID; got != id || len(w.state.Removed) != 0 {
		t.Errorf("restored guest: ID %s (was %s), removed %+v", got, id, w.state.Removed)
	}
}

func TestRemovedMACIsForgotten(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db)))
	w.cycle(snaps(pve(web)))
	w.cycle(snaps(pve(web)))
	w.now = w.now.Add(forgetAfter - time.Hour)
	w.cycle(snaps(pve(web)))
	if len(w.state.Removed) != 1 {
		t.Fatalf("forgotten too soon: %+v", w.state.Removed)
	}
	w.now = w.now.Add(2 * time.Hour)
	w.cycle(snaps(pve(web)))
	if len(w.state.Removed) != 0 {
		t.Errorf("still remembered: %+v", w.state.Removed)
	}
}

// Already "gone" from before this rule: removed on the first trusted list.
func TestGoneGuestIsRemoved(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db)))
	d := w.device("db-01")
	d.Present, d.Missing = false, 40
	want(t, w.cycle(snaps(pve(web))), model.EventDeviceRemoved)
}

// A deleted guest that was itself a source (its collector now fails every
// cycle) is still removed.
func TestDeletedGuestThatWasASource(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db)))
	d := w.device("db-01")
	d.Sources = append(d.Sources, "pihole")
	w.cycle(snaps(pve(web)), "pihole")
	want(t, w.cycle(snaps(pve(web)), "pihole"), model.EventDeviceRemoved)
}

func TestGuestKeptWithoutATrustedList(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db)))
	// Proxmox fails: nothing is counted.
	for range 3 {
		if evs := w.cycle(snaps(pve(web, db)), "pve"); len(evs) != 0 {
			t.Fatalf("while failing:\n%s", kinds(evs))
		}
	}
	// A token without permissions lists no guests: gone, not deleted.
	w.cycle(snaps(pve()))
	want(t, w.cycle(snaps(pve())), model.EventDeviceGone, model.EventDeviceGone)
	w.cycle(snaps(pve()))
	if w.find("db-01") == nil || w.find("web-01") == nil {
		t.Fatal("guests deleted on an empty list")
	}
}

func TestReusedGuestID(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db)))
	old := w.device("db-01").ID

	evs := w.cycle(snaps(pve(web, fakeGuest{"102", "cache-01", macNew, "10.0.0.13"})))
	want(t, evs, model.EventDeviceRemoved, model.EventDeviceNew)
	if w.find("db-01") != nil {
		t.Error("the old guest stayed")
	}
	if got := w.device("cache-01").ID; got == old {
		t.Error("the new guest inherited the old one's ID")
	}
}

// A rename alone, or a new network card alone, is the same guest.
func TestSameGuestChanged(t *testing.T) {
	for name, changed := range map[string]fakeGuest{
		"renamed": {"102", "db-02", macDB, "10.0.0.12"},
		"new MAC": {"102", "db-01", macNew, "10.0.0.12"},
	} {
		w := newWorld(t)
		w.cycle(snaps(pve(web, db)))
		id := w.device("db-01").ID
		w.cycle(snaps(pve(web, changed)))
		if got := w.device(changed.name).ID; got != id || len(w.state.Devices) != 3 {
			t.Errorf("%s: ID %s (was %s), %d devices", name, got, id, len(w.state.Devices))
		}
	}
}

func TestDeletedGuestTakesItsContainers(t *testing.T) {
	dk := collector.NewSnapshot("docker", "docker")
	dk.Devices = append(dk.Devices, model.Device{Key: "host", Kind: model.KindServer, Name: "db-01",
		MgmtIP: db.ip, Observed: true, Status: model.StatusUp, Source: "docker"})
	dk.Addresses = append(dk.Addresses, model.Address{DeviceKey: "host", IP: db.ip, Source: "docker"})
	dk.Guests = append(dk.Guests, model.Device{Key: "ct:app", Kind: model.KindOther, Name: "app", ParentKey: "host",
		GuestKind: model.GuestContainer, GuestID: "app", Status: model.StatusUp, Source: "docker"})

	w := newWorld(t)
	w.cycle(snaps(pve(web, db), dk))
	if w.device("app").ParentID != w.device("db-01").ID {
		t.Fatal("the container isn't on the guest")
	}
	w.cycle(snaps(pve(web)), "docker")
	want(t, w.cycle(snaps(pve(web)), "docker"), model.EventDeviceRemoved, model.EventDeviceRemoved)
	if w.find("app") != nil {
		t.Error("the container stayed")
	}
}

// nas is a TrueNAS snapshot with these apps; complete = its app service was
// seen running, so an empty list means there are none (decision 0124).
func nas(complete bool, apps ...string) *collector.Snapshot {
	s := collector.NewSnapshot("nas", "truenas")
	s.GuestsComplete = complete
	s.Devices = append(s.Devices, model.Device{Key: "nas", Kind: model.KindNAS, Name: "nas-01", Serial: "SN-NAS-01",
		Status: model.StatusUp, Source: "truenas"})
	for _, a := range apps {
		s.Guests = append(s.Guests, model.Device{Key: "app:" + a, Kind: model.KindOther, Name: a, ParentKey: "nas",
			GuestKind: model.GuestApp, GuestID: a, Status: model.StatusUp, Source: "truenas"})
	}
	return s
}

func TestDeletedAppIsRemoved(t *testing.T) {
	for name, after := range map[string]*collector.Snapshot{
		"others left":  nas(false, "photos"),
		"the last one": nas(true),
	} {
		w := newWorld(t)
		if name == "the last one" {
			w.cycle(snaps(nas(false, "budget")))
		} else {
			w.cycle(snaps(nas(false, "budget", "photos")))
		}
		id := w.device("budget").ID
		if evs := w.cycle(snaps(after)); len(evs) != 0 || !w.device("budget").Unlisted || !w.device("budget").Present {
			t.Fatalf("%s: after one cycle: %+v\n%s", name, w.device("budget"), kinds(evs))
		}
		evs := w.cycle(snaps(after))
		want(t, evs, model.EventDeviceRemoved)
		if w.find("budget") != nil || !strings.HasSuffix(evs[0].Summary, "on nas-01) deleted from TrueNAS") {
			t.Errorf("%s: %q", name, evs[0].Summary)
		}
		// Installed again: the same app, with its notes.
		w.cycle(snaps(nas(false, "budget", "photos")))
		if got := w.device("budget").ID; got != id {
			t.Errorf("%s: ID %s, was %s", name, got, id)
		}
	}
}

// An app missing once (an upgrade) is the same app when it's back.
func TestAppMissingOnce(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(nas(false, "budget", "photos")))
	w.cycle(snaps(nas(false, "photos")))
	if evs := w.cycle(snaps(nas(false, "budget", "photos"))); len(evs) != 0 || w.device("budget").Unlisted {
		t.Errorf("%+v\n%s", w.device("budget"), kinds(evs))
	}
}

// The app service is down: no app is listed, and none was deleted.
func TestAppsKeptWhenTheAppServiceIsDown(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(nas(false, "budget", "photos")))
	w.cycle(snaps(nas(false)))
	if w.device("budget").Unlisted {
		t.Error("an empty list that isn't sure counts as deleted")
	}
	want(t, w.cycle(snaps(nas(false))), model.EventDeviceGone, model.EventDeviceGone)
	w.cycle(snaps(nas(false)))
	if w.find("budget") == nil || w.find("photos") == nil {
		t.Error("apps removed because the app service was down")
	}
}

// dockerHost is a Docker host running these containers. Docker says when it has none (decision 0151).
func dockerHost(kind string, containers ...string) *collector.Snapshot {
	s := collector.NewSnapshot(kind, kind)
	s.GuestsComplete = true
	s.Devices = append(s.Devices, model.Device{Key: "host", Kind: model.KindServer, Name: "docker-01", MgmtIP: "10.0.0.30",
		Observed: true, Status: model.StatusUp, Source: kind})
	s.Addresses = append(s.Addresses, model.Address{DeviceKey: "host", IP: "10.0.0.30", Source: kind})
	for _, c := range containers {
		s.Guests = append(s.Guests, model.Device{Key: "ct:" + c, Kind: model.KindOther, Name: c, ParentKey: "host",
			GuestKind: model.GuestContainer, GuestID: c, Status: model.StatusUp, Source: kind})
	}
	return s
}

func TestDeletedContainerIsRemoved(t *testing.T) {
	for name, left := range map[string][]string{"others left": {"photos"}, "the last one": nil} {
		w := newWorld(t)
		w.cycle(snaps(dockerHost("docker", append([]string{"budget"}, left...)...)))
		id := w.device("budget").ID
		if evs := w.cycle(snaps(dockerHost("docker", left...))); len(evs) != 0 || !w.device("budget").Unlisted || !w.device("budget").Present {
			t.Fatalf("%s: after one cycle: %+v\n%s", name, w.device("budget"), kinds(evs))
		}
		evs := w.cycle(snaps(dockerHost("docker", left...)))
		want(t, evs, model.EventDeviceRemoved)
		if w.find("budget") != nil || !strings.HasSuffix(evs[0].Summary, "deleted from Docker") {
			t.Errorf("%s: %q", name, evs[0].Summary)
		}
		// Made again: the same container, with its notes.
		w.cycle(snaps(dockerHost("docker", append([]string{"budget"}, left...)...)))
		if got := w.device("budget").ID; got != id {
			t.Errorf("%s: ID %s, was %s", name, got, id)
		}
	}
}

// Made again between two scans (docker compose up after a change): nothing happened to it.
func TestContainerMissingOnce(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(dockerHost("docker", "budget", "photos")))
	w.cycle(snaps(dockerHost("docker", "photos")))
	if evs := w.cycle(snaps(dockerHost("docker", "budget", "photos"))); len(evs) != 0 || w.device("budget").Unlisted {
		t.Errorf("%+v\n%s", w.device("budget"), kinds(evs))
	}
}

// A host that doesn't answer says nothing about its containers, and a container that was already "gone" before
// this rule goes on the next scan.
func TestContainersOfAHostThatIsDown(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(dockerHost("docker", "budget", "photos")))
	for range 3 {
		if evs := w.cycle(snaps(dockerHost("docker")), "docker"); len(evs) != 0 {
			t.Fatalf("host down:\n%s", kinds(evs))
		}
	}
	p := w.device("budget")
	p.Present, p.Missing = false, 40
	want(t, w.cycle(snaps(dockerHost("docker", "photos"))), model.EventDeviceRemoved)
	if w.find("budget") != nil || w.find("photos") == nil {
		t.Error("budget stayed, or photos went")
	}
}

// portainer lists Docker hosts by number, each with its containers; the ones in whole said how many they have, and that is what they
// listed (decision 0162).
func portainer(hosts map[int][]string, whole ...int) *collector.Snapshot {
	s := collector.NewSnapshot("ptr", "portainer")
	for _, n := range slices.Sorted(maps.Keys(hosts)) {
		env, ip := fmt.Sprintf("env/%d:", n), fmt.Sprintf("10.0.0.%d", 30+n)
		s.Devices = append(s.Devices, model.Device{Key: env + "host", Kind: model.KindServer, Name: fmt.Sprintf("docker-%02d", n), MgmtIP: ip,
			Observed: true, Status: model.StatusUp, Source: "portainer"})
		s.Addresses = append(s.Addresses, model.Address{DeviceKey: env + "host", IP: ip, Source: "portainer"})
		for _, c := range hosts[n] {
			s.Guests = append(s.Guests, model.Device{Key: env + "ct:" + c, Kind: model.KindOther, Name: c, ParentKey: env + "host",
				GuestKind: model.GuestContainer, GuestID: c, Status: model.StatusUp, Source: "portainer"})
		}
	}
	for _, n := range whole {
		s.GuestLists = append(s.GuestLists, fmt.Sprintf("env/%d:", n))
	}
	return s
}

// A container deleted from a Docker host behind Portainer goes, the last one of a host too; made again, it is the same one.
func TestDeletedContainerBehindPortainer(t *testing.T) {
	for name, left := range map[string][]string{"others left": {"photos"}, "the last one": nil} {
		w := newWorld(t)
		all := snaps(portainer(map[int][]string{1: append([]string{"budget"}, left...), 11: {"wiki"}}, 1, 11))
		w.cycle(all)
		id := w.device("budget").ID
		after := snaps(portainer(map[int][]string{1: left, 11: {"wiki"}}, 1, 11))
		if evs := w.cycle(after); len(evs) != 0 || !w.device("budget").Unlisted || !w.device("budget").Present {
			t.Fatalf("%s: after one cycle: %+v\n%s", name, w.device("budget"), kinds(evs))
		}
		evs := w.cycle(after)
		want(t, evs, model.EventDeviceRemoved)
		if w.find("budget") != nil || w.find("wiki") == nil || !strings.HasSuffix(evs[0].Summary, "deleted from Docker") {
			t.Errorf("%s: %q", name, evs[0].Summary)
		}
		w.cycle(all)
		if got := w.device("budget").ID; got != id {
			t.Errorf("%s: ID %s, was %s", name, got, id)
		}
	}
}

// Komodo, Arcane and Dockhand say per host what they saw, like Portainer (decisions 0158, 0162).
func TestDeletedContainerBehindOtherManagers(t *testing.T) {
	for _, kind := range []string{"komodo", "arcane", "dockhand"} {
		as := func(s *collector.Snapshot) *collector.Snapshot {
			s.Kind = kind
			for i := range s.Devices {
				s.Devices[i].Source = kind
			}
			for i := range s.Guests {
				s.Guests[i].Source = kind
			}
			return s
		}
		w := newWorld(t)
		w.cycle(snaps(as(portainer(map[int][]string{1: {"budget", "photos"}, 11: {"wiki"}}, 1, 11))))
		down := as(portainer(map[int][]string{11: {"wiki"}}, 11))
		down.Unread = []string{"env/1:"}
		for range 3 {
			if evs := w.cycle(snaps(down)); len(evs) != 0 || !w.device("budget").Present {
				t.Fatalf("%s, the host is down: %+v\n%s", kind, w.device("budget"), kinds(evs))
			}
		}
		up := snaps(as(portainer(map[int][]string{1: {"photos"}, 11: {"wiki"}}, 1, 11)))
		w.cycle(up)
		want(t, w.cycle(up), model.EventDeviceRemoved)
		if w.find("budget") != nil || w.find("photos") == nil {
			t.Errorf("%s: budget stayed, or photos went", kind)
		}
	}
}

// A host and its container that were in the inventory twice, once per manager, are joined: nothing was deleted and nothing is gone, so
// nothing is said (decision 0166).
func TestJoinedDuplicatesLeaveQuietly(t *testing.T) {
	arcane := func(host string) *collector.Snapshot {
		s := portainer(map[int][]string{1: {"budget"}}, 1)
		s.Collector, s.Kind = "arc", "arcane"
		s.Devices[0].Source, s.Guests[0].Source = "arcane", "arcane"
		s.Devices[0].Name, s.Devices[0].Hostname, s.Devices[0].MgmtIP, s.Addresses = host, host, "", nil
		return s
	}
	ptr := portainer(map[int][]string{1: {"budget"}}, 1)
	ptr.Devices[0].Hostname = ptr.Devices[0].Name
	w := newWorld(t)
	w.cycle(snaps(ptr, arcane("another-name")))
	if n := len(w.state.Devices); n != 4 {
		t.Fatalf("%d devices before", n)
	}
	for range 3 {
		if evs := w.cycle(snaps(ptr, arcane(ptr.Devices[0].Name))); len(evs) != 0 {
			t.Fatalf("events: %s", kinds(evs))
		}
	}
	containers, hosts := 0, 0
	for _, d := range w.state.Devices {
		switch {
		case d.GuestKind == model.GuestContainer:
			containers++
		case d.Present:
			hosts++
		}
	}
	if containers != 1 || hosts != 1 {
		t.Errorf("%d containers, %d hosts present: %+v", containers, hosts, w.state.Devices)
	}
}

// A host that doesn't answer keeps its containers as they were, whatever another host says; one that was deleted goes once it answers.
func TestContainersOfAHostPortainerCantReach(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(portainer(map[int][]string{1: {"budget", "photos"}, 11: {"wiki"}}, 1, 11)))
	down := portainer(map[int][]string{11: {"wiki"}}, 11)
	down.Unread = []string{"env/1:"}
	for range 5 {
		if evs := w.cycle(snaps(down)); len(evs) != 0 || !w.device("budget").Present || !w.device("docker-01").Present {
			t.Fatalf("the host is down: %+v\n%s", w.device("budget"), kinds(evs))
		}
	}
	up := snaps(portainer(map[int][]string{1: {"photos"}, 11: {"wiki"}}, 1, 11))
	w.cycle(up)
	want(t, w.cycle(up), model.EventDeviceRemoved)
	if w.find("budget") != nil || w.find("photos") == nil {
		t.Error("budget stayed, or photos went")
	}
}

// A list with only some of a host's containers (a token that may not see them all) deletes nothing: "gone", as before. Once it is whole
// again, what isn't in it goes.
func TestContainersPortainerDoesntShow(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(portainer(map[int][]string{1: {"budget", "photos"}, 11: {"wiki"}}, 1, 11)))
	some := snaps(portainer(map[int][]string{1: {"photos"}, 11: {"wiki"}}, 11))
	w.cycle(some)
	want(t, w.cycle(some), model.EventDeviceGone)
	if evs := w.cycle(some); len(evs) != 0 || w.device("budget").Present {
		t.Errorf("budget = %+v\n%s", w.device("budget"), kinds(evs))
	}
	want(t, w.cycle(snaps(portainer(map[int][]string{1: {"photos"}, 11: {"wiki"}}, 1, 11))), model.EventDeviceRemoved)
}

// controller is a UniFi controller listing these devices, each on its own
// port of sw-01.
func controller(name string, devs ...model.Device) *collector.Snapshot {
	s := collector.NewSnapshot(name, "unifi")
	for i, d := range devs {
		d.Key, d.Source, d.Status = "mac:"+d.MACs[0], "unifi", model.StatusUp
		s.Devices = append(s.Devices, d)
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: d.Key, Name: "Port 1", MAC: d.MACs[0],
			Kind: model.IfRJ45, OperUp: true, Source: "unifi"})
		if i > 0 {
			s.Neighbors = append(s.Neighbors, model.Neighbor{DeviceKey: "mac:" + devs[0].MACs[0], LocalPort: "Port 1",
				ChassisID: d.MACs[0], PortID: "Port 1", Source: "unifi"})
		}
	}
	return s
}

func gear(kind model.DeviceKind, name, mac string) model.Device {
	return model.Device{Kind: kind, Name: name, MACs: []string{mac}, ChassisID: mac}
}

var (
	ctlSwitch = gear(model.KindSwitch, "sw-01", "02:00:00:00:02:01")
	ctlAP     = gear(model.KindAP, "ap-garage", "02:00:00:00:02:02")
	ctlCam    = gear(model.KindOther, "cam-01", "02:00:00:00:02:03")
)

// Decision 0128: gone without a word after two scans, removed after 15 minutes.
func TestDeviceDeletedFromUniFi(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(controller("gw", ctlSwitch, ctlAP)))
	id := w.device("ap-garage").ID
	if len(w.state.Links) != 1 {
		t.Fatalf("no cable to the access point: %+v", w.state.Links)
	}
	left := snaps(controller("gw", ctlSwitch))
	for i, present := range []bool{true, false} {
		evs := w.cycle(left)
		if d := w.device("ap-garage"); len(evs) != 0 || !d.Unlisted || d.Present != present {
			t.Fatalf("scan %d: %+v\n%s", i+1, d, kinds(evs))
		}
	}
	evs := w.cycle(left)
	want(t, evs, model.EventDeviceRemoved)
	if w.find("ap-garage") != nil || len(w.state.Links) != 0 || len(w.state.Removed) != 0 ||
		!strings.HasSuffix(evs[0].Summary, "deleted from UniFi") {
		t.Errorf("%+v %+v\n%s", w.state.Links, w.state.Removed, kinds(evs))
	}
	w.cycle(snaps(controller("gw", ctlSwitch, ctlAP)))
	if got := w.device("ap-garage").ID; got != id {
		t.Errorf("adopted again: ID %s, was %s", got, id)
	}
}

// Decision 0175: the same for a TP-Link Omada controller.
func TestDeviceDeletedFromOmada(t *testing.T) {
	omada := func(devs ...model.Device) map[string]*collector.Snapshot {
		s := controller("om", devs...)
		s.Kind = "omada"
		for i := range s.Devices {
			s.Devices[i].Source = "omada"
		}
		return snaps(s)
	}
	w := newWorld(t)
	w.cycle(omada(ctlSwitch, ctlAP))
	w.cycle(omada(ctlSwitch))
	w.cycle(omada(ctlSwitch))
	evs := w.cycle(omada(ctlSwitch))
	want(t, evs, model.EventDeviceRemoved)
	if w.find("ap-garage") != nil || !strings.HasSuffix(evs[0].Summary, "deleted from TP-Link Omada") {
		t.Errorf("%s", kinds(evs))
	}
}

// Removed and adopted again within 15 minutes: the same device, no "is back".
func TestDeviceAdoptedAgain(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(controller("gw", ctlSwitch, ctlAP)))
	w.cycle(snaps(controller("gw", ctlSwitch)))
	w.cycle(snaps(controller("gw", ctlSwitch)))
	evs := w.cycle(snaps(controller("gw", ctlSwitch, ctlAP)))
	if d := w.device("ap-garage"); !d.Present || d.Unlisted || slices.ContainsFunc(evs, func(e model.Event) bool { return e.Kind == model.EventDeviceBack }) {
		t.Errorf("%+v\n%s", d, kinds(evs))
	}
}

// One that was already "gone" before this rule goes on the next scan.
func TestLongGoneUniFiDeviceIsRemoved(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(controller("gw", ctlSwitch, ctlAP)))
	for i := range w.state.Devices {
		if d := &w.state.Devices[i]; d.Name == "ap-garage" {
			d.Present, d.Missing = false, 500
		}
	}
	w.now = w.now.Add(24 * time.Hour)
	want(t, w.cycle(snaps(controller("gw", ctlSwitch))), model.EventDeviceRemoved)
}

// What isn't proof that a device was deleted.
func TestUniFiDeviceKept(t *testing.T) {
	seen := collector.NewSnapshot("rt", "openwrt")
	seen.Devices = []model.Device{{Key: "client:x", Kind: model.KindClient, MACs: ctlAP.MACs, Status: model.StatusUp, Observed: true, Source: "openwrt"}}
	seen.Interfaces = []model.Interface{{DeviceKey: "client:x", MAC: ctlAP.MACs[0], Kind: model.IfEthernet, Source: "openwrt"}}
	for _, tt := range []struct {
		name   string
		dev    model.Device
		first  *collector.Snapshot // also there in the first scan
		after  []*collector.Snapshot
		failed []string
	}{
		{"the controller failed", ctlAP, nil, nil, []string{"gw"}},
		{"it lists nothing", ctlAP, nil, []*collector.Snapshot{controller("gw")}, nil},
		{"another controller answers, its own lists nothing", ctlAP, nil, []*collector.Snapshot{controller("gw"), controller("gw-2", gear(model.KindSwitch, "sw-09", "02:00:00:00:02:09"))}, nil},
		{"moved to another controller", ctlAP, nil, []*collector.Snapshot{controller("gw", ctlSwitch), controller("gw-2", ctlAP)}, nil},
		{"a router still sees it", ctlAP, nil, []*collector.Snapshot{controller("gw", ctlSwitch), seen}, nil},
		{"another source that knows it failed", ctlAP, seen, []*collector.Snapshot{controller("gw", ctlSwitch)}, []string{"rt"}},
		{"a camera", ctlCam, nil, []*collector.Snapshot{controller("gw", ctlSwitch)}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			start := []*collector.Snapshot{controller("gw", ctlSwitch, tt.dev)}
			if tt.first != nil {
				start = append(start, tt.first)
			}
			w.cycle(snaps(start...))
			for range 6 {
				w.cycle(snaps(tt.after...), tt.failed...)
			}
			if w.find(tt.dev.Name) == nil {
				t.Error("removed")
			}
		})
	}
}

// Another vendor's switch that UniFi only sees as a client isn't UniFi's to delete.
func TestForeignSwitchIsNotUniFis(t *testing.T) {
	own := collector.NewSnapshot("sw", "routeros")
	mac := "02:00:00:00:02:07"
	own.Devices = []model.Device{{Key: "self", Kind: model.KindSwitch, Name: "sw-07", MACs: []string{mac}, Status: model.StatusUp, Source: "routeros"}}
	ctl := controller("gw", ctlSwitch)
	ctl.Devices = append(ctl.Devices, model.Device{Key: "client:" + mac, Kind: model.KindClient, MACs: []string{mac}, Status: model.StatusUp, Observed: true, Source: "unifi"})
	ctl.Interfaces = append(ctl.Interfaces, model.Interface{DeviceKey: "client:" + mac, MAC: mac, Kind: model.IfEthernet, Source: "unifi"})
	w := newWorld(t)
	w.cycle(snaps(own, ctl))
	for range 6 {
		w.cycle(snaps(controller("gw", ctlSwitch)))
	}
	if d := w.find("sw-07"); d == nil || d.Present || d.Unlisted {
		t.Errorf("%+v, want it kept as gone", d)
	}
}

// twoCards is web-01 with a second network card, as Proxmox lists it.
func twoCards() *collector.Snapshot {
	s := pve(web)
	s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: "lxc:101", Name: "net1", Kind: model.IfVirtual,
		MAC: macDB, Source: "proxmox"})
	s.Addresses = append(s.Addresses, model.Address{DeviceKey: "lxc:101", Interface: "net1", IP: db.ip, Source: "proxmox"})
	return s
}

// A source that lists each network card as a client, added after Proxmox: the
// guest stays one device, without events.
func TestGuestWithTwoCardsIsOneDevice(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(twoCards()))
	id := w.device("web-01").ID
	seen := arp(web, fakeGuest{mac: macDB, ip: db.ip})
	for i := range 6 {
		if evs := w.cycle(snaps(twoCards(), seen)); len(evs) != 0 || len(w.state.Devices) != 2 || w.device("web-01").ID != id {
			t.Fatalf("cycle %d: %d devices, ID %s (was %s):\n%s", i, len(w.state.Devices), w.device("web-01").ID, id, kinds(evs))
		}
	}
}

// A client that can't be merged with the guest (it has a MAC of its own too)
// must not take the guest's stored device either.
func TestClientDoesNotTakeAGuestsDevice(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(twoCards()))
	id := w.device("web-01").ID
	seen := arp(web, fakeGuest{mac: macDB})
	seen.Devices[1].MACs = []string{macDB, macNew}
	want(t, w.cycle(snaps(twoCards(), seen)), model.EventDeviceNew) // the client
	for i := range 6 {
		if evs := w.cycle(snaps(twoCards(), seen)); len(evs) != 0 || len(w.state.Devices) != 3 || w.device("web-01").ID != id {
			t.Fatalf("cycle %d: %d devices, ID %s (was %s):\n%s", i, len(w.state.Devices), w.device("web-01").ID, id, kinds(evs))
		}
	}
}

// The user's name for a guest hides neither a new guest with its ID nor its own rename (decision 0142).
func TestRenamedGuest(t *testing.T) {
	w := newWorld(t)
	w.cycle(snaps(pve(web, db)))
	d := w.device("db-01")
	id := d.ID
	d.Name, d.ManualFields = "Database", []string{"name"}

	want(t, w.cycle(snaps(pve(web, fakeGuest{"102", "db-02", macDB, "10.0.0.12"}))))
	d = w.device("Database")
	if d.ID != id || d.ReportedName != "db-02" || d.SourceName() != "db-02" || !d.Renamed() {
		t.Fatalf("after its source renamed it: %+v", d)
	}
	want(t, w.cycle(snaps(pve(web, fakeGuest{"102", "cache-01", macNew, "10.0.0.13"}))), model.EventDeviceRemoved, model.EventDeviceNew)
	if w.find("Database") != nil || w.device("cache-01").Renamed() {
		t.Error("the new guest took over the old one's name")
	}
}

func TestDeviceNames(t *testing.T) {
	d := Device{Device: model.Device{Name: "Rack UPS", Hostname: "ups.lan", Source: "nut"}, ReportedName: "ups"}
	if got := strings.Join(d.Names(), " "); got != "Rack UPS ups.lan" {
		t.Errorf("not renamed: %s", got)
	}
	d.ManualFields = []string{"name"}
	if got := strings.Join(d.Names(), " "); got != "Rack UPS ups ups.lan" {
		t.Errorf("renamed: %s", got)
	}
}

// An app deleted from a cluster goes quietly; while the cluster can't list everything it stays.
func TestDeletedAppInACluster(t *testing.T) {
	cluster := func(whole bool, apps ...string) map[string]*collector.Snapshot {
		s := collector.NewSnapshot("k3s", "kubernetes")
		s.Devices = []model.Device{{Key: "cluster", Kind: model.KindOther, Name: "k3s", Status: model.StatusUp, Source: "kubernetes"}}
		for _, a := range apps {
			s.Guests = append(s.Guests, model.Device{Key: "app:" + a, Kind: model.KindOther, Name: a, ParentKey: "cluster",
				GuestKind: model.GuestContainer, GuestID: a, Status: model.StatusUp, Source: "kubernetes"})
		}
		if whole {
			s.GuestLists = []string{"app:"}
		}
		return snaps(s)
	}
	w := newWorld(t)
	w.cycle(cluster(true, "apps/web", "apps/np"))
	w.cycle(cluster(true, "apps/web"))
	want(t, w.cycle(cluster(true, "apps/web")), model.EventDeviceRemoved)
	if w.find("apps/np") != nil || w.find("apps/web") == nil {
		t.Error("the deleted app stayed, or the other one went")
	}
	w = newWorld(t)
	w.cycle(cluster(true, "apps/web", "apps/np"))
	w.cycle(cluster(false, "apps/web"))
	w.cycle(cluster(false, "apps/web"))
	if w.find("apps/np") == nil {
		t.Error("an app went although the list wasn't whole")
	}
}
