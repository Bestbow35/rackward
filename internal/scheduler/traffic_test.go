package scheduler

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// What went through a port since earlier scans, from what it counted in all: starting
// over when it was down or counts anew, but not when its device didn't answer.
func TestMeter(t *testing.T) {
	var m meter
	t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	scan := func(min int, want string, ports ...string) {
		t.Helper()
		by := map[string]*collector.Snapshot{}
		var snaps []*collector.Snapshot
		for _, p := range ports { // "a p1 100 10"; "a" is a switch without any
			var name, port string
			var in, out uint64
			_, _ = fmt.Sscan(p, &name, &port, &in, &out)
			if by[name] == nil {
				by[name] = collector.NewSnapshot(name, "snmp")
				snaps = append(snaps, by[name])
			}
			if port != "" {
				by[name].Traffic = append(by[name].Traffic, model.Traffic{DeviceKey: "self", Port: port, In: in, Out: out})
			}
		}
		m.since(snaps, t0.Add(time.Duration(min)*time.Minute))
		var got []string
		for _, s := range snaps {
			for _, x := range s.Traffic {
				got = append(got, fmt.Sprintf("%s %s %d %d @%d", s.Collector, x.Port, x.In, x.Out, int(x.Since.Sub(t0).Minutes())))
			}
		}
		slices.Sort(got)
		if g := strings.Join(got, ", "); g != want {
			t.Errorf("minute %d: %s\nwant %s", min, g, want)
		}
	}
	scan(0, "", "a p1 1000 500", "b q1 500 1000")
	scan(5, "a p1 100 10 @0, b q1 10 100 @0", "a p1 1100 510", "b q1 510 1100")
	scan(10, "a p1 200 20 @0", "a p1 1200 520")                                  // b didn't answer
	scan(15, "a p1 300 30 @0, b q1 30 300 @0", "a p1 1300 530", "b q1 530 1300") // and goes on
	scan(20, "a p1 400 40 @0", "a p1 1400 540", "b")                             // b's port is down
	scan(25, "a p1 500 50 @0", "a p1 1500 550", "b q1 550 1500")                 // and starts over
	scan(30, "a p1 100 10 @25, a p1 600 60 @0, b q1 10 100 @25", "a p1 1600 560", "b q1 560 1600")
	scan(35, "b q1 20 200 @25", "a p1 7 7", "b q1 570 1700") // a restarted
	scan(40, "a p1 1 1 @35, b q1 10 100 @35, b q1 30 300 @25", "a p1 8 8", "b q1 580 1800")
	scan(100, "a p1 3 3 @35, b q1 20 200 @35", "a p1 10 10", "b q1 590 1900") // an hour: the next stretch
	scan(105, "a p1 1 1 @100, a p1 4 4 @35, b q1 10 100 @100, b q1 30 300 @35", "a p1 11 11", "b q1 600 2000")
	scan(170, "a p1 5 5 @100, b q1 20 200 @100", "a p1 15 15", "b q1 610 2100")
	if len(m.starts) != 2 {
		t.Errorf("%d starts kept, want 2", len(m.starts))
	}
}

// Two switches with a bond of two cables: which ports each is in isn't known at first,
// and is once enough went through them.
func TestBondCablesKnownFromTraffic(t *testing.T) {
	// MB per scan, per port of the first switch: received, sent. The second has it the other way round.
	rate := map[string][2]uint64{"port25": {90, 40}, "port26": {20, 70}}
	n := uint64(0)
	read := func(name, dir string, far bool) *replay {
		return &replay{name: name, kind: "snmp", dir: "../../testdata/snmp/" + dir, mutate: func(s *collector.Snapshot) {
			for i := range s.Traffic {
				x := &s.Traffic[i]
				r := rate[x.Port]
				if far {
					r[0], r[1] = r[1], r[0]
				}
				x.In, x.Out = x.In+n*r[0]<<20, x.Out+n*r[1]<<20
			}
		}}
	}
	s, st := newSched(t, read("a", "fortiswitch-124g-8.0.0", false), read("b", "fortiswitch-124g-fpoe-8.0.0", true))
	s.Timeout = 10 * time.Second
	for i, want := range []string{"label-02-port25 label-02-port26", "port25-port25 port26-port26", "port25-port25 port26-port26"} {
		n = uint64(i)
		c, err := s.RunCycle(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && len(c.Events) > 0 {
			t.Errorf("scan %d: %v", i, kinds(c.Events))
		}
		state, err := st.LoadState(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range state.Links {
			if a, b := l.A.Interface, l.B.Interface; strings.HasPrefix(b, "port2") && (strings.HasPrefix(a, "port2") || a == "label-02") {
				got = append(got, a+"-"+b)
			}
		}
		slices.Sort(got)
		if g := strings.Join(got, " "); g != want {
			t.Errorf("scan %d: %s, want %s", i, g, want)
		}
	}
}
