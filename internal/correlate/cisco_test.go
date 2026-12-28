package correlate

import (
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func ciscoSnap(t *testing.T, name, dir string) *sb {
	t.Helper()
	raw, err := collector.ReadRaw("../../testdata/snmp/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := collector.ParserFor("snmp")
	s, err := p(name, raw)
	if err != nil {
		t.Fatal(err)
	}
	return &sb{s}
}

// A Catalyst on its own puts what it hears over CDP on the map: the access point, the phone and the second switch, each on
// its port, and the server the MAC table of VLAN 20 has (decision 0174).
func TestCiscoSwitchAlone(t *testing.T) {
	srv := snap("pve", "proxmox").dev(model.Device{Key: "n", Name: "srv-01", Kind: model.KindServer, MACs: []string{"02:00:00:00:0a:50"}}).
		port("n", "eno1", "02:00:00:00:0a:50")
	r := run(t, ciscoSnap(t, "sw", "synthetic-cisco-catalyst"), srv)
	got := linkStr(r)
	for _, want := range []string{"Gi1/0/2-ap-hall:Gi0", "Gi1/0/3-SEP020000000A01:Port 1", "sw-core-01.lab.example:Te1/1/1", "srv-01:eno1"} {
		if !slices.ContainsFunc(got, func(l string) bool { return strings.Contains(l, want) }) {
			t.Errorf("no cable %s in %q", want, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("cables %q", got)
	}
	for _, l := range r.Links {
		if l.Source == model.LinkLLDP && !strings.HasPrefix(l.Evidence[0], "CDP") {
			t.Errorf("evidence %q", l.Evidence)
		}
	}
}

// With the controller and the second switch read too, each thing is there once: the access point has the controller's record
// and the switch's cable.
func TestCiscoTogether(t *testing.T) {
	attic := snap("attic", "snmp").dev(model.Device{Key: "self", Name: "sw-attic-01.lab.example", Kind: model.KindSwitch, MgmtIP: "10.0.0.3", Serial: "SN-SYN-3560",
		MACs: []string{"02:00:00:00:0f:00"}})
	attic.s.Interfaces = append(attic.s.Interfaces, model.Interface{DeviceKey: "self", Name: "Te1/0/1", Aliases: []string{"TenGigabitEthernet1/0/1"}, Kind: model.IfEthernet, Source: "snmp"})
	attic.s.Neighbors = append(attic.s.Neighbors, model.Neighbor{DeviceKey: "self", LocalPort: "Te1/0/1", Protocol: "cdp", SysName: "sw-core-01.lab.example",
		PortID: "TenGigabitEthernet1/1/1", MgmtIPs: []string{"10.0.0.2"}})
	r := run(t, ciscoSnap(t, "sw", "synthetic-cisco-catalyst"), ciscoSnap(t, "wlc", "synthetic-cisco-controller"), attic)
	count := map[string]int{}
	for _, d := range r.Devices {
		count[d.Name]++
		if d.Name == "ap-hall" && (d.Observed || d.Serial != "SN-SYN-AP01" || len(d.Sources) != 2) {
			t.Errorf("ap-hall %+v", d)
		}
	}
	for _, n := range []string{"ap-hall", "ap-attic", "sw-attic-01.lab.example", "sw-core-01.lab.example", "wlc-01"} {
		if count[n] != 1 {
			t.Errorf("%s is there %d times (notes %v)", n, count[n], r.Notes)
		}
	}
	both := 0
	for _, l := range r.Links {
		if l.Confidence == model.ConfLLDPBoth {
			both++
		}
	}
	if both != 1 {
		t.Errorf("the two switches name each other's port: %q", linkStr(r))
	}
}
