package gate_test

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/gate"
)

// labFixtures are scrubbed recordings of the dev lab, with the CRS317 on
// SwitchOS 2.18. unifi / swos / proxmox are from the same moment; truenas
// (M7) was recorded later from the same, unchanged cabling. The shared scrub
// map gives the NAS the same fake MACs everywhere.
var labFixtures = []struct{ kind, dir string }{
	{"unifi", "../../testdata/unifi/unifi-os"},
	{"swos", "../../testdata/swos/2.18"},
	{"proxmox", "../../testdata/proxmox/9.2"},
	{"truenas", "../../testdata/truenas/25.10"},
}

// snmpFixtures: the same lab with the CRS317 read over SNMP alone (M8
// Done-when, decision 0017): its SwitchOS v2c agent recorded 2026-11-22 from the
// same, unchanged cabling, in place of the swos recording.
var snmpFixtures = []struct{ kind, dir string }{
	{"unifi", "../../testdata/unifi/unifi-os"},
	{"snmp", "../../testdata/snmp/swos-2.18"},
	{"proxmox", "../../testdata/proxmox/9.2"},
	{"truenas", "../../testdata/truenas/25.10"},
}

func replay(t *testing.T) []*collector.Snapshot { return replaySet(t, labFixtures) }

func replaySet(t *testing.T, set []struct{ kind, dir string }) []*collector.Snapshot {
	t.Helper()
	var snaps []*collector.Snapshot
	for _, f := range set {
		raw, err := collector.ReadRaw(f.dir)
		if err != nil {
			t.Fatal(err)
		}
		parse, ok := collector.ParserFor(f.kind)
		if !ok {
			t.Fatalf("no parser for %s", f.kind)
		}
		s, err := parse(f.kind, raw)
		if err != nil {
			t.Fatalf("%s: %v", f.dir, err)
		}
		snaps = append(snaps, s)
	}
	return snaps
}

// TestFixtureGate runs the M1 gate (SwitchOS variant) in CI: the scrubbed lab
// recordings must reproduce the scrubbed answer key exactly.
func TestFixtureGate(t *testing.T) {
	key, err := gate.Load("../../testdata/gate/expected-topology.yaml")
	if err != nil {
		t.Fatal(err)
	}
	res := correlate.Correlate(replay(t))
	report(t, key, gate.Compare(key, res))
}

// TestFixtureGateSNMP: the MikroTik switch works through SNMP alone (M8
// Done-when): same answer key, graded with its SNMP variant — every link on
// the switch from MAC tables, both LAGs bond-level, zero duplicates.
func TestFixtureGateSNMP(t *testing.T) {
	key, err := gate.Load("../../testdata/gate/expected-topology.yaml")
	if err != nil {
		t.Fatal(err)
	}
	res := correlate.Correlate(replaySet(t, snmpFixtures))
	report(t, key, gate.Compare(key, res))
	t.Run("one LAG link missing fails", func(t *testing.T) {
		res := correlate.Correlate(replaySet(t, snmpFixtures))
		for i, l := range res.Links {
			if strings.HasPrefix(l.A.Interface, "BridgePort") || strings.HasPrefix(l.B.Interface, "BridgePort") {
				res.Links = append(res.Links[:i], res.Links[i+1:]...)
				break
			}
		}
		if rep := gate.Compare(key, res); rep.Passed(key) || rep.Missing < 2 {
			t.Errorf("dropping a LAG link must fail both member cables: %s", rep.Summary(key))
		}
	})
}

// The gate must actually catch mistakes: break the result and expect failures.
func TestFixtureGateCatchesErrors(t *testing.T) {
	key, err := gate.Load("../../testdata/gate/expected-topology.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("missing link", func(t *testing.T) {
		res := correlate.Correlate(replay(t))
		res.Links = res.Links[1:]
		if rep := gate.Compare(key, res); rep.Passed(key) || rep.Missing == 0 {
			t.Errorf("dropping a link must fail the gate: %s", rep.Summary(key))
		}
	})
	t.Run("wrong port", func(t *testing.T) {
		res := correlate.Correlate(replay(t))
		for i := range res.Links {
			if res.Links[i].Source == "lldp" {
				res.Links[i].A.Interface = "Port 3"
				break
			}
		}
		if rep := gate.Compare(key, res); rep.Passed(key) {
			t.Errorf("a wrong port must fail the gate: %s", rep.Summary(key))
		}
	})
	t.Run("duplicate device", func(t *testing.T) {
		res := correlate.Correlate(replay(t))
		for i := range res.Devices {
			if res.Devices[i].Kind == "switch" {
				d := res.Devices[i]
				d.ID += "-dup"
				res.Devices = append(res.Devices, d)
				break
			}
		}
		if rep := gate.Compare(key, res); rep.Passed(key) || rep.Duplicates == 0 {
			t.Errorf("a duplicate must fail the gate: %s", rep.Summary(key))
		}
	})
	t.Run("wrong source", func(t *testing.T) {
		res := correlate.Correlate(replay(t))
		for i := range res.Links {
			if res.Links[i].Source == "lacp" {
				res.Links[i].Source = "fdb"
			}
		}
		if rep := gate.Compare(key, res); rep.Passed(key) || rep.Wrong == 0 {
			t.Errorf("a wrong source must fail the gate: %s", rep.Summary(key))
		}
	})
}
