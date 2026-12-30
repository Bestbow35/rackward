package alert

import (
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// usbPrinter is a printer as a print server reports it: plugged into host, with a status nobody knows.
func usbPrinter(id, host string, now time.Time) diff.Device {
	return diff.Device{Device: model.Device{ID: id, Name: id, Kind: model.KindOther, Status: model.StatusUnknown,
		Source: "cups", AttachedID: host}, Present: true, FirstSeen: now, LastSeen: now}
}

func TestImpactAttached(t *testing.T) {
	g := impactLab(t, func(st *diff.State) {
		now := st.Devices[0].LastSeen
		cabled := usbPrinter("prn-cabled", "pve", now)
		st.Devices = append(st.Devices, usbPrinter("prn", "pve", now), cabled,
			usbPrinter("prn-guest", "ct-web", now), usbPrinter("prn-lost", "no-such", now))
		st.Links = append(st.Links, diff.Link{ID: "sw-b-prn-cabled", Status: diff.LinkUp, LastSeen: now,
			Link: model.Link{A: model.Endpoint{DeviceID: "sw-b"}, B: model.Endpoint{DeviceID: cabled.ID}}})
	})
	for _, subject := range []string{"pve", "sw-a"} {
		im := g.Impact(DeviceKey(subject))
		i := slices.IndexFunc(im.Devices, func(d ImpactDevice) bool { return d.ID == "prn" })
		if i < 0 || im.Devices[i].Reason != ImpactAttached || im.Devices[i].ViaID != "pve" || im.Devices[i].Via != "pve" {
			t.Errorf("%s dead: prn not attached via pve: %+v", subject, im.Devices)
		}
		// A network path of its own, a guest and an unknown machine: none of them takes a printer down.
		for _, d := range append(im.Devices, im.Degraded...) {
			if d.ID == "prn-cabled" || d.ID == "prn-guest" || d.ID == "prn-lost" {
				t.Errorf("%s dead: %s listed (%s)", subject, d.ID, d.Reason)
			}
		}
	}
	if got := g.GroupOf(DeviceKey("prn")); got != DeviceKey("pve") {
		t.Errorf("group of prn = %q, want its machine", got)
	}
	if host, _ := g.related(DeviceKey("prn")); host != "pve" {
		t.Errorf("related host of prn = %q, want pve", host)
	}
	for _, id := range []string{"prn-cabled", "prn-guest", "prn-lost"} {
		if got := g.GroupOf(DeviceKey(id)); got != "" {
			t.Errorf("group of %s = %q, want none", id, got)
		}
	}
}

// Two devices that claim to be plugged into each other end somewhere.
func TestAttachedLoop(t *testing.T) {
	g := impactLab(t, func(st *diff.State) {
		now := st.Devices[0].LastSeen
		st.Devices = append(st.Devices, usbPrinter("a", "b", now), usbPrinter("b", "a", now))
	})
	if got := g.chain(DeviceKey("a")); !slices.Equal(got, []string{DeviceKey("a"), DeviceKey("b")}) {
		t.Errorf("chain = %v", got)
	}
	g.Root(DeviceKey("a"))
	g.related(DeviceKey("a"))
	if got := ids(g.Impact(DeviceKey("a")).Devices); !slices.Equal(got, []string{"b"}) {
		t.Errorf("impact = %v", got)
	}
}

func TestAttachedOneMessage(t *testing.T) {
	lab := func(t *testing.T) *testLab {
		l := newLab(t, Rule{Name: "infra", Kinds: []string{"device_down", "health_warning"}, Notify: []string{"ntfy"}})
		l.state.Devices = append(l.state.Devices, usbPrinter("printer", "pve-01", l.now))
		l.save()
		return l
	}
	down := func(l *testLab, id string) model.Event {
		l.setGuest(id, model.StatusDown) // sets the status of any device
		return model.Event{TS: l.now, Kind: model.EventDeviceDown, DeviceID: id, Summary: id + " down"}
	}

	t.Run("host and printer down", func(t *testing.T) {
		l := lab(t)
		l.emit(down(l, "printer"), down(l, "pve-01"))
		l.wait(5 * time.Minute)
		l.wantSent(1, "DOWN: pve-01 offline")
	})
	t.Run("only the printer down", func(t *testing.T) {
		l := lab(t)
		l.emit(down(l, "printer"))
		l.wait(5 * time.Minute)
		l.wantSent(1, "DOWN: printer offline")
	})
	t.Run("printer warning while the host is down", func(t *testing.T) {
		l := lab(t)
		l.emit(down(l, "pve-01"))
		l.wait(5 * time.Minute)
		l.emit(l.setHealth("printer", model.HealthPrinter, "printer", model.HealthWarning, "queue is stopped"))
		l.wait(5 * time.Minute)
		l.wantSent(1, "DOWN: pve-01 offline")
	})
	t.Run("printer warning while the host is up", func(t *testing.T) {
		l := lab(t)
		l.emit(l.setHealth("printer", model.HealthPrinter, "printer", model.HealthWarning, "queue is stopped"))
		l.wait(time.Minute)
		l.wantSent(1, "needs a look: queue is stopped")
	})
}
