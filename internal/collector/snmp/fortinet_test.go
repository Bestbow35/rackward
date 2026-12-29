package snmp

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestFortiTrunks(t *testing.T) {
	for text, want := range map[string][]fortiTrunk{
		"TRUNK-A: port25  port26 ::TRUNK-B: port27 ::": {{"TRUNK-A", []string{"port25", "port26"}}, {"TRUNK-B", []string{"port27"}}},
		"to: core: port1 ::":                           {{"to: core", []string{"port1"}}},
		"EMPTY: ::TRUNK-B: port27 ::":                  {{"TRUNK-B", []string{"port27"}}},
		"TRUNK-A: port25  port26 ::TRUNK-B: port2":     {{"TRUNK-A", []string{"port25", "port26"}}}, // cut short: port2 or port27?
		"TRUNK-A: port25":                              nil,
		"no trunks":                                    nil,
		"":                                             nil,
	} {
		if got := fortiTrunks(text); !reflect.DeepEqual(got, want) {
			t.Errorf("fortiTrunks(%q) = %v, want %v", text, got, want)
		}
	}
}

// The recorded FortiSwitches: their trunks are bonds with their ports in them, and
// a neighbour heard on a trunk is reported on the trunk, which is all they say.
func TestFortiSwitchRecorded(t *testing.T) {
	for dir, want := range map[string]struct {
		bonds, nbrs []string
	}{
		"fortiswitch-124g-8.0.0": {
			bonds: []string{"label-01 10000: port30", "label-02 20000: port25 port26", "label-03 10000: port27"},
			nbrs: []string{
				"label-01 → 02:00:00:00:00:1f x4 []",
				"label-02 → 02:00:00:00:00:07 port25 [10.0.1.11]",
				"label-02 → 02:00:00:00:00:07 port26 [10.0.1.11]",
				"label-03 → 02:00:00:00:00:18 port25 [10.0.1.12]",
			},
		},
		// Its table of the neighbours' addresses counts them differently, so no
		// address is known to be a neighbour's.
		"fortiswitch-124g-fpoe-8.0.0": {
			bonds: []string{"label-03 10000: port27", "label-08 20000: port25 port26", "label-19 10000: port29"},
			nbrs: []string{
				"label-03 → 02:00:00:00:00:18 port26 []",
				"label-08 → 02:00:00:00:00:0c port25 []",
				"label-08 → 02:00:00:00:00:0c port26 []",
				"label-19 → 02:00:00:00:00:39 port25 []",
				"port28 → 02:00:00:00:00:23 Gi2/1 []",
			},
		},
	} {
		s := load(t, dir)
		members := map[string][]string{}
		for _, i := range s.Interfaces {
			if i.BondParent != "" {
				members[i.BondParent] = append(members[i.BondParent], i.Name)
			}
		}
		var bonds, nbrs []string
		for _, i := range s.Interfaces {
			if i.Kind == model.IfBond {
				slices.Sort(members[i.Name])
				bonds = append(bonds, fmt.Sprintf("%s %d: %s", i.Name, i.SpeedMbps, strings.Join(members[i.Name], " ")))
			}
		}
		for _, n := range s.Neighbors {
			nbrs = append(nbrs, fmt.Sprintf("%s → %s %s %v", n.LocalPort, n.ChassisID, n.PortID, n.MgmtIPs))
		}
		slices.Sort(bonds)
		slices.Sort(nbrs)
		if !slices.Equal(bonds, want.bonds) {
			t.Errorf("%s bonds:\n got %q\nwant %q", dir, bonds, want.bonds)
		}
		if !slices.Equal(nbrs, want.nbrs) {
			t.Errorf("%s neighbours:\n got %q\nwant %q", dir, nbrs, want.nbrs)
		}
		ports := 0
		for _, i := range s.Interfaces {
			if i.Kind.IsPhysical() {
				ports++
				if strings.HasPrefix(i.Name, "internal") {
					t.Errorf("%s: %s is a port, want the switch's own address", dir, i.Name)
				}
			}
		}
		var counted []string
		for _, x := range s.Traffic {
			if x.In == 0 || x.Out == 0 {
				t.Errorf("%s: %+v", dir, x)
			}
			counted = append(counted, x.Port)
		}
		var trunked []string
		for _, m := range members {
			trunked = append(trunked, m...)
		}
		slices.Sort(trunked)
		slices.Sort(counted)
		if !slices.Equal(counted, trunked) {
			t.Errorf("%s: traffic of %q, want the ports in trunks: %q", dir, counted, trunked)
		}
		if ports != 30 {
			t.Errorf("%s: %d ports, want 30", dir, ports)
		}
		if d := s.Devices[0]; d.Vendor != "Fortinet" || model.MustMAC(d.ChassisID) == "" {
			t.Errorf("%s: vendor %q, chassis %q", dir, d.Vendor, d.ChassisID)
		}
	}
}

// The trunk list is read from a FortiSwitch, and only from one: a FortiGate, whose
// numbers are under another branch, isn't asked.
func TestFetchFortiTrunks(t *testing.T) {
	sw, gate := fixtureWalk(t, "fortiswitch-124g-8.0.0", WalkFile), fixtureWalk(t, "fortigate-120g-8.0.3", WalkFile)
	gate[fswTrunks] = sw[fswTrunks]
	for name, c := range map[string]struct {
		walk Walk
		want bool
	}{"FortiSwitch": {sw, true}, "FortiGate": {gate, false}} {
		a := &agent{walks: map[string]Walk{"public": c.walk}}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		raw, err := readerFor(t, a.start(t)).Fetch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(raw[WalkFile]), fswTrunks+" "); got != c.want {
			t.Errorf("%s: trunk list read: %v, want %v", name, got, c.want)
		}
		if missing, ok := raw["_missing.txt"]; ok {
			t.Errorf("%s: not read: %s", name, missing)
		}
	}
}

// An address in an index, with its length before it and without.
func TestRemManAddr(t *testing.T) {
	for idx, want := range map[string]string{
		"9.33.1.1.4.10.0.0.7":                           "10.0.0.7",
		"9.33.1.1.10.0.0.7":                             "10.0.0.7",
		"9.30.3.2.16.253.0.0.0.0.0.0.0.0.0.0.0.0.0.0.1": "fd00::1",
		"9.33.1.1.5.10.0.0.7":                           "invalid IP",
		"9.33.1.1.4.10.0.0.300":                         "invalid IP",
		"9.33.1.6.2.0.0.0.0.7":                          "invalid IP", // a MAC (subtype 6)
		"9.33.1":                                        "invalid IP",
	} {
		if ip, _ := remManAddr(arcs(idx)); ip.String() != want {
			t.Errorf("remManAddr(%s) = %s, want %s", idx, ip, want)
		}
	}
}

// fakeMapper6 maps IPv6 addresses too.
type fakeMapper6 struct{ fakeMapper }

func (m fakeMapper6) IP(r string) string {
	if strings.Contains(r, ":") {
		return "fd00::9"
	}
	return m.fakeMapper.IP(r)
}

// What a FortiSwitch identifies itself and others with, in the forms it uses, does
// not get through the scrubber.
func TestScrubFortiSwitch(t *testing.T) {
	s := func(v string) Value { return Value{Type: 's', Bytes: []byte(v)} }
	n := func(v int64) Value { return Value{Type: 'i', Int: v} }
	got := Scrub(Walk{
		fswTrunks:               s("S124GN0000000001-0: port25  port26 ::uplink: port30 ::S124"),
		lldpLocChassisIDSubtype: n(4),
		lldpLocChassisID:        s("02:00:00:33:44:55"),
		lldpRemManAddrIfSubtype + ".9.33.1.1.192.168.7.8":                              n(2),
		lldpRemManAddrIfSubtype + ".9.33.2.1.4.192.168.7.8":                            n(2),
		lldpRemManAddrIfSubtype + ".9.33.3.2.16.32.1.13.184.0.66.0.1.0.0.0.0.0.0.0.16": n(2),
	}, fakeMapper6{})
	want := Walk{
		fswTrunks:               s("label-x: label-x  label-x ::label-x: label-x ::label-x"),
		lldpLocChassisIDSubtype: n(4),
		lldpLocChassisID:        s("02:00:00:aa:44:55"),
		lldpRemManAddrIfSubtype + ".9.33.1.1.10.9.7.8":                             n(2),
		lldpRemManAddrIfSubtype + ".9.33.2.1.4.10.9.7.8":                           n(2),
		lldpRemManAddrIfSubtype + ".9.33.3.2.16.253.0.0.0.0.0.0.0.0.0.0.0.0.0.0.9": n(2),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("scrubbed:\n got %s\nwant %s", got.Encode(), want.Encode())
	}
}
