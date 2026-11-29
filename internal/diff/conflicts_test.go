package diff

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Two hosts a source reports, each with an address; ip sets the second one's.
func conflictWorld(ip2, iface2 string, down2 bool) map[string]*collector.Snapshot {
	a := collector.NewSnapshot("a", "test")
	a.Devices = []model.Device{{Key: "h1", Kind: model.KindServer, Name: "nas-01", Serial: "S1", MACs: []string{"02:00:00:00:00:01"},
		Status: model.StatusUp, Source: "test"}}
	a.Addresses = []model.Address{{DeviceKey: "h1", Interface: "eth0", IP: "10.0.0.5", PrefixLen: 24, Source: "test"},
		{DeviceKey: "h1", Interface: "docker0", IP: "172.17.0.1", PrefixLen: 16, Source: "test"}}
	b := collector.NewSnapshot("b", "test")
	st := model.StatusUp
	if down2 {
		st = model.StatusDown
	}
	b.Devices = []model.Device{{Key: "h2", Kind: model.KindServer, Name: "pi-01", Serial: "S2", MACs: []string{"02:00:00:00:00:02"},
		Status: st, Source: "test"}}
	b.Addresses = []model.Address{{DeviceKey: "h2", Interface: iface2, IP: ip2, PrefixLen: 24, Source: "test"},
		{DeviceKey: "h2", Interface: "docker0", IP: "172.17.0.1", PrefixLen: 16, Source: "test"}}
	return map[string]*collector.Snapshot{"a": a, "b": b}
}

func TestIPConflict(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(conflictWorld("10.0.0.6", "eth0", false)), model.EventBaseline)
	want(t, w.cycle(conflictWorld("10.0.0.6", "eth0", false))) // docker0 on both: not a conflict

	evs := w.cycle(conflictWorld("10.0.0.5", "eth0", false))
	want(t, evs, model.EventIPConflict)
	if e := evs[0]; e.Subject != "ip:10.0.0.5" || !strings.Contains(e.Summary, "nas-01 and pi-01") {
		t.Errorf("event %+v", e)
	}
	if len(w.state.Conflicts) != 1 || len(w.state.Conflicts[0].DeviceIDs) != 2 {
		t.Fatalf("conflicts %+v", w.state.Conflicts)
	}
	want(t, w.cycle(conflictWorld("10.0.0.5", "eth0", false))) // still: no repeat

	// Its source failing doesn't clear it; one cycle without it doesn't either.
	want(t, w.cycle(conflictWorld("10.0.0.6", "eth0", false), "b"))
	want(t, w.cycle(conflictWorld("10.0.0.6", "eth0", false)))
	want(t, w.cycle(conflictWorld("10.0.0.6", "eth0", false)), model.EventIPConflictCleared)
	if len(w.state.Conflicts) != 0 {
		t.Fatalf("conflicts %+v", w.state.Conflicts)
	}

	// A stopped device's configured address isn't on the network.
	want(t, w.cycle(conflictWorld("10.0.0.5", "eth0", true)), model.EventDeviceDown)
	want(t, w.cycle(conflictWorld("10.0.0.5", "eth0", false)), model.EventDeviceUp, model.EventIPConflict)
}

// A conflict that's there on the very first cycle is reported with the baseline.
func TestIPConflictOnBaseline(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(conflictWorld("10.0.0.5", "eth0", false)), model.EventBaseline, model.EventIPConflict)
}

func TestCountableIP(t *testing.T) {
	for _, c := range []struct {
		ip, iface string
		ok        bool
	}{
		{"10.0.0.5", "eth0", true}, {"10.0.0.5", "", true}, {"10.0.0.5", "br-lan", true}, {"2001:db8::5", "eth0", true},
		{"172.17.0.1", "docker0", false}, {"172.18.0.1", "br-0123456789ab", false}, {"127.0.0.1", "", false},
		{"169.254.1.1", "eth0", false}, {"fe80::1", "eth0", false}, {"10.0.3.1", "lxcbr0", false},
		{"192.168.122.1", "virbr0", false}, {"224.0.0.1", "", false},
	} {
		a, _ := parseAddr(c.ip)
		if got := model.CountableIP(a, c.iface); got != c.ok {
			t.Errorf("CountableIP(%s, %s) = %v", c.ip, c.iface, got)
		}
	}
}

func parseAddr(s string) (netip.Addr, error) { return netip.ParseAddr(s) }
