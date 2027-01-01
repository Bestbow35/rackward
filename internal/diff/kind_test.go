package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A router's view of the provider's box: a client to it. Called a router by the user, it stays one over scans, and its
// leaving is said (decision 0209).
func TestTypeChosenByTheUser(t *testing.T) {
	read := func(there bool) map[string]*collector.Snapshot {
		s := collector.NewSnapshot("fw", "opnsense")
		s.Devices = []model.Device{{Key: "fw", Name: "fw-01", Kind: model.KindRouter, Serial: "S1", Status: model.StatusUp, Source: "opnsense"}}
		if there {
			s.AddClients(nil, nil, []collector.Seen{{MAC: "02:00:00:00:00:77", IP: "10.0.0.254", Hostname: "modem"}})
		}
		return map[string]*collector.Snapshot{"fw": s}
	}
	w := newWorld(t)
	want(t, w.cycle(read(true)), model.EventBaseline)
	d := w.device("modem")
	if d.Kind != model.KindClient || d.ReportedKind != model.KindClient || d.Retyped() {
		t.Fatalf("first seen: %+v", d)
	}
	d.Kind, d.ManualFields = model.KindRouter, []string{"kind"}
	want(t, w.cycle(read(true)))
	if d = w.device("modem"); d.Kind != model.KindRouter || d.SourceKind() != model.KindClient || !d.Retyped() {
		t.Errorf("after a scan: %s, source %s", d.Kind, d.SourceKind())
	}
	var evs []model.Event
	for range 3 {
		evs = append(evs, w.cycle(read(false))...)
	}
	if !strings.Contains(kinds(evs), "device_gone: modem") {
		t.Errorf("its leaving wasn't said:\n%s", kinds(evs))
	}
}
