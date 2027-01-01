package synology

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestOpenVSwitchBond(t *testing.T) {
	raw := load(t)
	raw[FileNetwork] = []byte(`{"success":true,"data":{"interfaces":[
		{"id":"ovs_bond0","type":"ovsbond","mac":"02:00:00:00:22:01","ip":[{"address":"10.0.0.22","netmask":"255.255.255.0"}]},
		{"id":"bond1","type":"bond","ip":[{"address":"10.0.1.22","netmask":"255.255.255.0"}]}]}}`)
	raw[FileSystemNetwork] = []byte(`{"success":true,"data":{"nif":[
		{"id":"ovs_bond0","type":"ovsbond","status":"connected","speed":2000,"mac":"02:00:00:00:22:01"}]}}`)
	s, err := Parse("storage", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Interfaces) != 2 || len(s.Addresses) != 2 {
		t.Fatalf("interfaces %+v, addresses %+v", s.Interfaces, s.Addresses)
	}
	want := map[string]string{"bond1": "10.0.1.22", "ovs_bond0": "10.0.0.22"}
	for _, p := range s.Interfaces {
		if want[p.Name] == "" || p.Kind != model.IfBond || !p.OperUp || p.MAC != "" || p.PortIndex != 0 {
			t.Errorf("unexpected logical interface %+v", p)
		}
	}
	for _, a := range s.Addresses {
		if a.IP != want[a.Interface] {
			t.Errorf("address on wrong interface %+v", a)
		}
		delete(want, a.Interface)
	}
}

func TestOpenVSwitchBondType(t *testing.T) {
	for _, tc := range []struct {
		id, kind string
		want     bool
	}{
		{"ovs_bond1", "ovsbond", true},
		{"ovs_bond0", "bridge", false},
		{"ovs_bond0", "", false},
		{"ovs_bond0.10", "ovsbond", false},
		{"ovs_eth0", "ovsbond", false},
		{"ovs_bond", "ovsbond", false},
		{"bond0", "ovsbond", false},
	} {
		if got := isOVSBond(tc.id, tc.kind); got != tc.want {
			t.Errorf("isOVSBond(%q, %q) = %t", tc.id, tc.kind, got)
		}
	}
}
