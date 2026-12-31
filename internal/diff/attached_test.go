package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

const usbServerIP = "10.0.0.5"

// attachedSnaps are a print server's printer and the machines another source knows, by name and address.
func attachedSnaps(servers map[string]string) map[string]*collector.Snapshot {
	cups := collector.NewSnapshot("cups", "cups")
	cups.Devices = []model.Device{{Key: "usb/A1", Serial: "A1", Name: "printer", Kind: model.KindOther,
		AttachedIP: usbServerIP, Status: model.StatusUnknown, Source: "cups"}}
	linux := collector.NewSnapshot("linux", "linux")
	for name, ip := range servers {
		linux.Devices = append(linux.Devices, model.Device{Key: name, Serial: "Z-" + name, Name: name,
			Kind: model.KindServer, MgmtIP: ip, Status: model.StatusUp, Source: "linux"})
	}
	return map[string]*collector.Snapshot{"cups": cups, "linux": linux}
}

func (w *world) named(name string) Device {
	w.t.Helper()
	for _, d := range w.state.Devices {
		if d.Name == name {
			return d
		}
	}
	w.t.Fatalf("no device %q in %+v", name, w.state.Devices)
	return Device{}
}

func TestAttachedStays(t *testing.T) {
	w := newWorld(t)
	at := func(host string, devices int) {
		t.Helper()
		p := w.named("printer")
		if want := w.named(host).ID; p.AttachedID != want || p.AttachedIP != "" || len(w.state.Devices) != devices {
			t.Fatalf("attached to %q (address %q), want %q; devices %+v", p.AttachedID, p.AttachedIP, want, w.state.Devices)
		}
	}
	box := attachedSnaps(map[string]string{"box": usbServerIP})

	// cups/ sorts before linux/: the printer is added before its host is.
	w.cycle(box)
	at("box", 2)

	want(t, w.cycle(box, "linux"))
	at("box", 2)
	want(t, w.cycle(box, "cups"))
	at("box", 2)

	// The server's address is another machine's now.
	moved := attachedSnaps(map[string]string{"box": "10.0.0.6", "other": usbServerIP})
	want(t, w.cycle(moved), model.EventDeviceNew, model.EventIPChanged)
	at("other", 3)
}

func TestAttachedStatusIsQuiet(t *testing.T) {
	w := newWorld(t)
	snaps := attachedSnaps(map[string]string{"box": usbServerIP})
	w.cycle(snaps)
	for range 3 {
		want(t, w.cycle(snaps))
	}
}
