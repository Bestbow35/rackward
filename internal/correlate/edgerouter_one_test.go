package correlate

import (
	"errors"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/router"
	"github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/model"
)

// The EdgeRouter source with the ARP table in it gives the map the two
// sources give (TestEdgeRouterTwoSources), from the same recordings.
func TestEdgeRouterOneSource(t *testing.T) {
	raw, err := collector.ReadRaw("../../testdata/edgeos/3.0.1")
	if err != nil {
		t.Fatal(err)
	}
	walk, err := collector.ReadRaw("../../testdata/snmp/edgeos-3.0.1")
	if err != nil {
		t.Fatal(err)
	}
	other, err := snmp.Parse("snmp", walk)
	if err != nil {
		t.Fatal(err)
	}
	web, err := router.ParseEdgeOS("edge", raw)
	if err != nil {
		t.Fatal(err)
	}
	// The recorded ARP table, with the provider's router the walk has too.
	raw[router.EdARP] = []byte(`[{"ip":"10.0.9.254","mac":"02:00:00:00:00:32"},{"ip":"10.0.3.20","mac":"02:00:00:00:00:0f"},
		{"ip":"10.0.3.21","mac":"02:00:00:00:00:10"},{"ip":"10.0.3.100","mac":"02:00:00:00:00:2b"},{"ip":"10.0.1.20","mac":"02:00:00:00:00:04"},
		{"ip":"10.0.1.21","mac":"02:00:00:00:00:05"},{"ip":"10.0.1.100","mac":"02:00:00:00:00:2a"}]`)
	one, err := router.ParseEdgeOS("edge", raw)
	if err != nil {
		t.Fatal(err)
	}
	clients := func(res *Result) string {
		var out []string
		for _, d := range res.Devices {
			if d.Kind == model.KindClient {
				out = append(out, d.MgmtIP+"="+d.Name)
			}
		}
		return strings.Join(out, " ")
	}
	a, b := clients(Correlate([]*collector.Snapshot{one})), clients(Correlate([]*collector.Snapshot{web, other}))
	if n := len(strings.Fields(a)); n != 6 || !same(a, b) {
		t.Errorf("one source: %s\ntwo: %s", a, b)
	}
	if both := Correlate([]*collector.Snapshot{one, other}); !same(clients(both), a) || len(both.Devices) != 7 { // kept as it was: no doubles
		t.Errorf("both: %d devices, %s", len(both.Devices), clients(both))
	}

	// SNMP fails: the read goes on, and the clients keep their last state.
	delete(raw, router.EdARP)
	raw[router.FileMissing] = []byte("devices (ARP table over SNMP): " + errors.New("request timeout").Error() + "\n")
	res := Correlate([]*collector.Snapshot{must(router.ParseEdgeOS("edge", raw))})
	if len(res.Unread) != 1 || res.Unread[0] != "edge/client:" {
		t.Errorf("unread = %v", res.Unread)
	}
}

func same(a, b string) bool {
	m := map[string]int{}
	for _, x := range strings.Fields(a) {
		m[x]++
	}
	for _, x := range strings.Fields(b) {
		m[x]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}

func must(s *collector.Snapshot, err error) *collector.Snapshot {
	if err != nil {
		panic(err)
	}
	return s
}
