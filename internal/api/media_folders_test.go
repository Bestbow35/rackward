package api

import (
	"reflect"
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestContainerMounts(t *testing.T) {
	got := containerMounts("hostname: ct\nlxc: [[\"lxc.mount.entry\",\"/tank/a mnt/a none bind,ro 0 0\"],[\"lxc.mount.entry\",\"/dev/dri dev/dri none rbind,optional,create=dir\"],[\"lxc.idmap\",\"u 0 1 2\"]]\n" +
		"memory: 512\nmp0: /mnt/pve/media,mp=/mnt/media,shared=1\nmp10: local:subvol-1-disk-1,mp=/data,size=8G\nmp2: volume=/x,mp=/y,ro=1\nmpx: /no,mp=/no\nrootfs: local:subvol-1-disk-0,size=8G\n")
	want := []GuestMount{{Source: "/tank/a", Path: "/mnt/a", ReadOnly: true}, {Source: "/dev/dri", Path: "/dev/dri"},
		{Key: "mp0", Source: "/mnt/pve/media", Path: "/mnt/media"}, {Key: "mp10", Source: "local:subvol-1-disk-1", Path: "/data"},
		{Key: "mp2", Source: "/x", Path: "/y", ReadOnly: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestMediaGuests(t *testing.T) {
	dev := func(id, parent string, kind model.GuestKind, present bool) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: id, ParentID: parent, GuestKind: kind, GuestID: "1"}, Present: present}
	}
	got := mediaGuests(&diff.State{
		Devices:   []diff.Device{dev("host", "", "", true), dev("ct", "host", model.GuestLXC, true), dev("vm", "host", model.GuestVM, true), dev("old", "host", model.GuestLXC, false)},
		Addresses: []model.Address{{DeviceID: "ct", IP: "10.0.1.5"}, {DeviceID: "ct", IP: "10.0.1.5"}, {DeviceID: "host", IP: "10.0.1.1"}},
		Configs:   []diff.ConfigState{{DeviceID: "ct", Name: "Container config", Content: "mp0: /a,mp=/b\n"}, {DeviceID: "vm", Name: "VM config", Content: "name: vm\n"}},
	})
	if len(got) != 2 || !got[0].Known || got[0].Host != "host" || len(got[0].IPs) != 1 || len(got[0].Mounts) != 1 || got[1].Known || got[1].Mounts == nil {
		t.Errorf("got %+v", got)
	}
}

func TestMediaAppFolders(t *testing.T) {
	got := mediaAppFolders([]store.MediaApp{{Name: "r", Kind: "radarr", Folders: &store.MediaFolders{Roots: []string{"/m"}}},
		{Name: "p", Kind: "plex", Folders: &store.MediaFolders{Music: []string{"/mu"}, Sections: []store.MediaSection{{Type: "movie", Roots: []string{"/m"}}, {Type: "show", Roots: []string{"/t"}}}}},
		{Name: "s", Kind: "seerr"}})
	if got[0].Movies[0] != "/m" || got[1].Movies[0] != "/m" || got[1].Shows[0] != "/t" || got[1].Music[0] != "/mu" || got[2].Downloads == nil {
		t.Errorf("got %+v", got)
	}
}
