package mikrotik

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParseLogs(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/mikrotik/synthetic-logs")
	if err != nil {
		t.Fatal(err)
	}
	es, err := ParseLogs(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 9 { // the debug line is dropped
		t.Fatalf("%d entries, want 9: %+v", len(es), es)
	}
	loc := time.FixedZone("-05:00", -5*3600)
	want := []struct {
		ts      time.Time
		cat     model.LogCategory
		action  string
		outcome string
		actor   string
		remote  string
	}{
		{time.Date(2026, 11, 21, 23, 59, 10, 0, loc), model.LogSystem, "", "", "", ""},
		{time.Date(2026, 11, 22, 9, 0, 1, 0, loc), model.LogLogin, "login", model.OutcomeSuccess, "admin", "10.0.0.50"},
		{time.Date(2026, 11, 22, 9, 1, 0, 0, loc), model.LogAccess, "ssh_failed", model.OutcomeFailure, "admin", "10.0.0.66"},
		{time.Date(2026, 11, 22, 9, 2, 0, 0, loc), model.LogPort, "port_down", "", "", ""},
		{time.Date(2026, 11, 22, 9, 2, 5, 0, loc), model.LogPort, "port_up", "", "", ""},
		{time.Date(2026, 11, 22, 9, 3, 0, 0, loc), model.LogConfig, "config_changed", "", "admin", ""},
		{time.Date(2026, 11, 22, 9, 4, 0, 0, loc), model.LogNetwork, "", "", "", ""},
		{time.Date(2026, 11, 22, 9, 5, 0, 0, loc), model.LogLogin, "logout", model.OutcomeSuccess, "admin", "10.0.0.50"},
		{time.Date(2026, 11, 22, 9, 7, 0, 0, loc), model.LogAccess, "ssh_login", model.OutcomeSuccess, "admin", "10.0.0.50"},
	}
	for i, w := range want {
		e := es[i]
		if !e.TS.Equal(w.ts) || e.Category != w.cat || e.Action != w.action || e.Outcome != w.outcome || e.Actor != w.actor || e.Remote != w.remote {
			t.Errorf("%d %q: got %v %s/%s/%s %s@%s, want %+v", i, e.Message, e.TS, e.Category, e.Action, e.Outcome, e.Actor, e.Remote, w)
		}
	}
	if es[2].Severity != model.SevWarning || es[0].Severity != model.SevInfo {
		t.Errorf("severities: %s %s", es[2].Severity, es[0].Severity)
	}
	if es[4].Subject != "sfp-sfpplus1" || es[4].Attrs["speed"] != "10G" {
		t.Errorf("link up: %+v", es[4])
	}
	// Re-reading the same buffer gives the same keys.
	again, _ := ParseLogs(raw)
	for i := range es {
		if es[i].Key != again[i].Key || es[i].Key == "" {
			t.Fatalf("keys not stable: %q %q", es[i].Key, again[i].Key)
		}
	}
}
