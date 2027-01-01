package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestAttached(t *testing.T) {
	const ip = "10.0.0.5"
	usb := func() *sb {
		return snap("cups", "cups").dev(model.Device{Key: "usb/X1", Serial: "X1", Name: "printer", Kind: model.KindOther, AttachedIP: ip})
	}
	server := func(b *sb, key, addr string) *sb {
		return b.dev(model.Device{Key: key, Name: key, Kind: model.KindServer, MgmtIP: addr})
	}
	guest := func(b *sb, key, parent string, gk model.GuestKind) *sb {
		return b.dev(model.Device{Key: key, Name: key, Kind: model.KindServer, ParentKey: parent, GuestKind: gk, MgmtIP: ip})
	}

	for _, c := range []struct {
		name    string
		others  []*sb
		want    string // name of the device it is plugged into
		devices int
	}{
		{"a server", []*sb{server(snap("a", "linux"), "box", ip)}, "box", 2},
		{"a VM", []*sb{guest(server(snap("a", "proxmox"), "box", "10.0.0.4"), "vm", "box", model.GuestVM)}, "box", 3},
		{"a container", []*sb{guest(server(snap("a", "docker"), "box", "10.0.0.4"), "ct", "box", model.GuestContainer)}, "box", 3},
		{"a host and its container", []*sb{guest(server(snap("a", "docker"), "box", ip), "ct", "box", model.GuestContainer)}, "box", 3},
		{"a VM without a known host", []*sb{guest(snap("a", "proxmox"), "vm", "", model.GuestVM)}, "", 2},
		{"two machines", []*sb{server(server(snap("a", "linux"), "one", ip), "two", ip)}, "", 3},
		{"two sources that disagree", []*sb{
			server(server(snap("a", "linux"), "one", ip), "two", "10.0.0.6"),
			snap("b", "cups").dev(model.Device{Key: "usb/X1", Serial: "X1", Name: "printer", Kind: model.KindOther, AttachedIP: "10.0.0.6"}),
		}, "", 3},
		{"nobody", []*sb{server(snap("a", "linux"), "box", "10.0.0.4")}, "", 2},
		{"the printer itself", []*sb{snap("a", "snmp").dev(model.Device{Key: "p", Serial: "X1", Kind: model.KindOther, MgmtIP: ip})}, "", 1},
		// Kind "arcane" sorts before "cups": the record without the address comes first.
		{"a printer another source has too", []*sb{
			server(snap("a", "linux"), "box", ip),
			snap("b", "arcane").dev(model.Device{Key: "p", Serial: "X1", Kind: model.KindOther}),
		}, "box", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := run(t, append(c.others, usb())...)
			if len(r.Devices) != c.devices {
				t.Fatalf("devices = %+v", r.Devices)
			}
			got := ""
			found := false
			for _, d := range r.Devices {
				if d.AttachedIP == "" {
					continue
				}
				found = true
				if d.AttachedID != "" {
					got = r.Device(d.AttachedID).Name
				}
			}
			if !found || got != c.want {
				t.Errorf("attached to %q, want %q (printer found: %v)", got, c.want, found)
			}
			wantLinks(t, r)
		})
	}
}
