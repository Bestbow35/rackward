package diff

import (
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
