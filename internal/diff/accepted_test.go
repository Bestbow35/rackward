package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestAcceptedHealthCovers(t *testing.T) {
	a := AcceptedHealth{Status: model.HealthWarning, Reasons: []string{"87% full", "last scrub 40 days ago"}}
	for _, c := range []struct {
		status  model.HealthStatus
		reasons []string
		want    bool
	}{
		{model.HealthWarning, []string{"88.5% full"}, true},
		{model.HealthWarning, []string{"last scrub 1 month ago"}, true},
		{model.HealthDegraded, []string{"96% full"}, false},
		{model.HealthWarning, []string{"87% full", "8 pending sectors"}, false},
	} {
		if got := a.Covers(c.status, c.reasons); got != c.want {
			t.Errorf("%s %v: %v", c.status, c.reasons, got)
		}
	}
}

// A backup NAS is on once a week (decision 0190): its share going away and coming back says nothing. Something else wrong
// with it does, and once that is over the word counts again.
func TestAcceptedHealth(t *testing.T) {
	const off = "not active (unreachable or unmounted)"
	w := newWorld(t)
	w.cycle(lab(t))
	read := func(status model.HealthStatus, reasons ...string) []model.Event {
		s := lab(t)
		setHealth(s["proxmox"], "storage/local", status, reasons...)
		return w.cycle(s)
	}
	want(t, read(model.HealthDegraded, off), model.EventHealthDegraded)
	h := healthItem(t, w.state, "storage/local")
	w.state.AcceptedHealth = map[string]AcceptedHealth{HealthSubject(h.DeviceID, &h.Health): {Status: h.Status, Reasons: h.Reasons}}
	w.state.AcceptHealth()
	if h.Status != model.HealthOK || h.Was != model.HealthDegraded || h.Real() != model.HealthDegraded || len(h.Reasons) != 1 {
		t.Fatalf("accepted: %+v", h)
	}
	want(t, read(model.HealthDegraded, off))
	want(t, read(model.HealthOK)) // the NAS is on
	want(t, read(model.HealthDegraded, off))
	want(t, read(model.HealthDegraded, "97% full"), model.EventHealthDegraded)
	want(t, read(model.HealthDegraded, off), model.EventHealthOK)
	if h = healthItem(t, w.state, "storage/local"); h.Was != model.HealthDegraded {
		t.Errorf("the word should count again: %+v", h)
	}
	w.state.AcceptedHealth = nil
	w.state.AcceptHealth()
	if h.Status != model.HealthDegraded || h.Was != "" {
		t.Errorf("taken back: %+v", h)
	}
}

func TestSwitchedOff(t *testing.T) {
	dev := func(id, parent string, present bool, sources ...string) Device {
		d := Device{Device: model.Device{ID: id, ParentID: parent, Kind: model.KindNAS, Status: model.StatusUp}, Present: present}
		d.Sources = sources
		if parent != "" {
			d.GuestKind = model.GuestContainer
		}
		return d
	}
	s := &State{Devices: []Device{dev("nas", "", true, "nas-src", "unifi"), dev("app", "nas", true, "nas-src"), dev("pc", "", true, "unifi")},
		FineOff: map[string]bool{"nas": true}}
	for _, c := range []struct {
		name                      string
		present, failing, answers bool
		want                      int
	}{{"on", true, false, true, 0}, {"nothing answers", true, true, false, 2}, {"one of its apps fails", true, true, true, 0},
		{"gone", false, false, false, 2}, {"no checks, and nothing says it is off", true, false, false, 0}} {
		s.Devices[0].Present = c.present
		got := s.SwitchedOff(func(id string) (bool, bool) { return id == "app" && c.failing, id == "nas" && c.answers })
		if len(got) != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if q := s.QuietSources(); len(q) != 1 || !q["nas-src"] {
		t.Errorf("quiet sources: %v", q)
	}
	if CanBeOff(&model.Device{Kind: model.KindSwitch}) || !CanBeOff(&model.Device{Kind: model.KindNAS}) || !CanBeOff(&model.Device{GuestKind: model.GuestVM}) {
		t.Error("CanBeOff")
	}
}

// A print server's source reads the machine the printers are plugged into, not a printer.
func TestQuietSourcesOfAUSBPrinter(t *testing.T) {
	for _, c := range []struct {
		name, fineOff, host string
		want                bool
	}{
		{"the print server may be off", "box", "box", true},
		{"only the printer may be off", "prn", "box", false},
		{"its machine isn't known", "prn", "", true},
		{"its machine isn't there any more", "prn", "lost", true},
	} {
		s := &State{FineOff: map[string]bool{c.fineOff: true}, Devices: []Device{
			{Device: model.Device{ID: "box", Sources: []string{"linux"}}, Present: true},
			{Device: model.Device{ID: "prn", AttachedID: c.host, Sources: []string{"cups"}}, Present: true},
			{Device: model.Device{ID: "prn2", AttachedID: c.host, Sources: []string{"cups"}}, Present: true},
		}}
		if c.host != "box" { // a source with two machines of its own is never quiet
			s.Devices = s.Devices[:2]
		}
		if got := s.QuietSources()["cups"]; got != c.want {
			t.Errorf("%s: quiet = %v, want %v", c.name, got, c.want)
		}
	}
}
