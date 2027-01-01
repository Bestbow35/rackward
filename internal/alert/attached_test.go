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
		gone := usbPrinter("old-pve", "", now)
		gone.Present = false
		st.Devices = append(st.Devices, gone, usbPrinter("prn-gone", "old-pve", now))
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
	// A machine that is gone can't take the printer with it.
	if im := g.Impact(DeviceKey("old-pve")); len(im.Devices) != 0 {
		t.Errorf("old-pve dead: %+v", im.Devices)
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
		if n := len(l.loop.held); n != 1 {
			t.Errorf("%d warnings held, want 1", n)
		}
		l.setGuest("pve-01", model.StatusUp)
		l.cycle()
		for range 12 { // messages of one step go out side by side, so in any order: this one has to have its own
			if l.wait(5 * time.Second); len(l.sent.titles()) > 1 {
				break
			}
		}
		l.wantSent(2, "DOWN: pve-01 offline", "RESOLVED: pve-01 offline")
		l.wait(time.Hour)
		l.wantSent(3, "DOWN: pve-01 offline", "RESOLVED: pve-01 offline", "needs a look: queue is stopped")
	})
	t.Run("the host is back, but its alert stays open for a guest", func(t *testing.T) {
		l := lab(t)
		l.emit(down(l, "db"))
		l.wait(2 * time.Minute)
		l.emit(down(l, "pve-01")) // joins it
		l.wait(5 * time.Minute)
		l.emit(l.setHealth("printer", model.HealthPrinter, "printer", model.HealthWarning, "queue is stopped"))
		l.wait(5 * time.Minute)
		l.wantSent(1)
		l.setGuest("pve-01", model.StatusUp)
		l.cycle()
		l.wait(2 * time.Minute)
		l.wantSent(2, "DOWN", "needs a look: queue is stopped")
		if n := l.open(); n != 2 {
			t.Errorf("%d alerts open, want the guest's and the printer's", n)
		}
	})
	t.Run("printer warning over before the host is back", func(t *testing.T) {
		l := lab(t)
		l.emit(down(l, "pve-01"))
		l.wait(5 * time.Minute)
		l.emit(l.setHealth("printer", model.HealthPrinter, "printer", model.HealthWarning, "queue is stopped"))
		l.wait(5 * time.Minute)
		l.setHealth("printer", model.HealthPrinter, "printer", model.HealthOK)
		l.setGuest("pve-01", model.StatusUp)
		l.cycle()
		l.wait(time.Hour)
		l.wantSent(2, "DOWN: pve-01 offline", "RESOLVED: pve-01 offline")
		if live, err := l.st.LiveAlerts(l.ctx); err != nil || len(live.Pending) != 0 {
			t.Errorf("still pending: %+v (%v)", live, err)
		}
	})
	t.Run("printer warning, its host gone for good", func(t *testing.T) {
		l := lab(t)
		for i := range l.state.Devices {
			if d := &l.state.Devices[i]; d.ID == "pve-01" {
				d.Present = false
			}
		}
		l.emit(l.setHealth("printer", model.HealthPrinter, "printer", model.HealthWarning, "queue is stopped"))
		l.wait(5 * time.Minute)
		l.wantSent(1, "needs a look: queue is stopped")
	})
	t.Run("printer warning while the host is up", func(t *testing.T) {
		l := lab(t)
		l.emit(l.setHealth("printer", model.HealthPrinter, "printer", model.HealthWarning, "queue is stopped"))
		l.wait(time.Minute)
		l.wantSent(1, "needs a look: queue is stopped")
	})
}

// A machine that may be off takes its printer along quietly, as it does a guest; while it is on, the printer's trouble counts.
func TestAttachedToAMachineThatMayBeOff(t *testing.T) {
	for _, c := range []struct {
		name string
		host model.Status
		gone bool
		want []string

		hostGone bool
	}{
		{name: "off, printer offline", host: model.StatusDown},
		{name: "off, printer gone", host: model.StatusDown, gone: true},
		{name: "gone, printer offline", hostGone: true},
		{name: "on, printer offline", host: model.StatusUp, want: []string{"DOWN: printer offline"}},
		{name: "on, printer gone", host: model.StatusUp, gone: true, want: []string{"DOWN: printer gone"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLab(t, Rule{Name: "infra", Kinds: []string{"device_down", "device_gone"}, Notify: []string{"ntfy"}})
			l.state.Devices = append(l.state.Devices, usbPrinter("printer", "pve-01", l.now))
			l.save() // known before it goes
			ev := model.Event{TS: l.now, Kind: model.EventDeviceDown, DeviceID: "printer", Summary: "printer down"}
			p := &l.state.Devices[len(l.state.Devices)-1]
			p.Status = model.StatusDown
			if c.gone {
				p.Status, p.Present, ev.Kind = model.StatusUnknown, false, model.EventDeviceGone
			}
			l.setGuest("pve-01", c.host) // sets the status of any device
			for i := range l.state.Devices {
				if d := &l.state.Devices[i]; d.ID == "pve-01" {
					d.Present = !c.hostGone
				}
			}
			l.save()
			if err := l.st.SetFineOff(l.ctx, []string{"pve-01"}, true); err != nil {
				t.Fatal(err)
			}
			if c.hostGone {
				l.down(allServices()...) // nothing on it answers: it is off
			}
			l.emit(ev)
			l.wait(5 * time.Minute)
			l.wantSent(len(c.want), c.want...)
		})
	}
}

// A printer that may be off is quiet while it is offline, also when that was told before. What else it has is told once it
// is on.
func TestPrinterThatMayBeOff(t *testing.T) {
	lab := func(t *testing.T) (*testLab, func(st model.Status, why ...string) model.Event, func()) {
		l := newLab(t, Rule{Name: "infra", Kinds: []string{"health_warning"}, Notify: []string{"ntfy"}, Remind: time.Hour})
		l.state.Devices = append(l.state.Devices, usbPrinter("printer", "pve-01", l.now))
		l.save()
		says := func(st model.Status, why ...string) model.Event {
			l.setGuest("printer", st) // sets the status of any device
			status := model.HealthOK
			if len(why) > 0 {
				status = model.HealthWarning
			}
			return l.setHealth("printer", model.HealthPrinter, "printer", status, why...)
		}
		fine := func() {
			if err := l.st.SetFineOff(l.ctx, []string{"printer"}, true); err != nil {
				t.Fatal(err)
			}
		}
		return l, says, fine
	}
	t.Run("offline", func(t *testing.T) {
		l, says, fine := lab(t)
		fine()
		l.emit(says(model.StatusDown, "offline"))
		l.wait(2 * time.Hour)
		l.wantSent(0)
		looks := map[time.Time]bool{}
		for range 24 { // two minutes
			l.wait(5 * time.Second)
			looks[l.loop.looked] = true
		}
		if len(l.loop.held) != 1 || len(looks) > 3 {
			t.Errorf("%d warnings held, want 1; the lab read %d times in two minutes, want once a minute", len(l.loop.held), len(looks))
		}
		l.emit(says(model.StatusUnknown))
		l.wait(time.Hour)
		l.wantSent(0)
	})
	t.Run("on again with low toner", func(t *testing.T) {
		l, says, fine := lab(t)
		fine()
		l.emit(says(model.StatusDown, "offline"))
		l.wait(5 * time.Minute)
		says(model.StatusUnknown, "Black toner is low")
		l.cycle()
		l.wait(5 * time.Minute)
		l.wantSent(1, "needs a look: Black toner is low")
	})
	t.Run("told before", func(t *testing.T) {
		l, says, fine := lab(t)
		l.emit(says(model.StatusDown, "offline"))
		l.wait(5 * time.Minute)
		l.wantSent(1, "needs a look: offline")
		fine()
		for range 12 {
			says(model.StatusDown, "offline")
			l.cycle()
			l.wait(10 * time.Minute)
		}
		l.wantSent(1)
		if n := l.open(); n != 0 {
			t.Errorf("%d alerts still open", n)
		}
	})
}
