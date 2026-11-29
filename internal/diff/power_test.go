package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/model"
)

func upsSnap(t *testing.T, dir string) *collector.Snapshot {
	t.Helper()
	raw, err := collector.ReadRaw("../../testdata/snmp/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := collector.ParserFor("snmp")
	s, err := p("ups", raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The APC UPS loses mains: one ups_on_battery while it stays on battery,
// one ups_on_mains when it's back; a failed read in between keeps the
// reading and raises nothing.
func TestUPSOnBatteryOnce(t *testing.T) {
	w := newWorld(t)
	snaps := lab(t)
	snaps["ups"] = upsSnap(t, "apc-smx3000")
	want(t, w.cycle(snaps), model.EventBaseline)
	if len(w.state.Power) != 1 || !w.state.Power[0].Fresh {
		t.Fatalf("power = %+v", w.state.Power)
	}
	want(t, w.cycle(snaps))

	snaps["ups"] = upsSnap(t, "synthetic-apc-onbattery")
	evs := w.cycle(snaps)
	want(t, evs, model.EventUPSOnBattery)
	if e := evs[0]; !strings.HasPrefix(e.Subject, "health:") || !strings.HasSuffix(e.Subject, "/ups/ups") ||
		!strings.Contains(e.Summary, "on battery, 4 h 03 min left") {
		t.Errorf("event = %+v", e)
	}
	want(t, w.cycle(snaps)) // still on battery: nothing new
	want(t, w.cycle(snaps, "ups"))
	if len(w.state.Power) != 1 || w.state.Power[0].Fresh || w.state.Power[0].State != model.UPSOnBattery {
		t.Errorf("kept after a failed read = %+v", w.state.Power)
	}
	snaps["ups"] = upsSnap(t, "apc-smx3000")
	want(t, w.cycle(snaps), model.EventUPSOnMains)
}

func TestUPSLowBattery(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(lab(t)), model.EventBaseline)
	snaps := lab(t)
	snaps["ups"] = upsSnap(t, "synthetic-upsmib")
	evs := w.cycle(snaps)
	// A new UPS already on battery and low says both.
	want(t, evs, model.EventDeviceNew, model.EventUPSOnBattery, model.EventUPSLowBattery)
	for _, e := range evs {
		if e.Kind == model.EventUPSLowBattery && !strings.Contains(e.Summary, "UPS battery low (18%, 3 min left)") {
			t.Errorf("event = %+v", e)
		}
	}
	want(t, w.cycle(snaps))
	for i := range snaps["ups"].Health { // the mains is back and the battery charges
		h := &snaps["ups"].Health[i]
		h.Status, h.Reasons = model.HealthOK, nil
		if h.Kind == model.HealthUPS {
			h.Detail = map[string]any{"state": model.UPSOnline}
		}
	}
	want(t, w.cycle(snaps), model.EventUPSOnMains, model.EventUPSBatteryOK)
}
