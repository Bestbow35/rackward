package correlate

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// esxiSnap parses a recorded ESXi agent (decision 0051) as the snmp collector would.
func esxiSnap(t *testing.T, dir string) *collector.Snapshot {
	t.Helper()
	raw, err := collector.ReadRaw("../../testdata/snmp/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := collector.ParserFor("snmp")
	s, err := p("esxi", raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// An ESXi host cabled to a switch: the switch's MAC table lists the host's
// uplink and its VMs' MACs on one port. That is one cable to the host, and
// the VMs sit on the host: none gets a cable of its own.
func TestESXiVMsAreBehindTheHostsPort(t *testing.T) {
	for _, dir := range []string{"esxi-6.7u3", "esxi-8.0u3"} {
		t.Run(dir, func(t *testing.T) {
			esxi := esxiSnap(t, dir)
			var uplink string
			for _, i := range esxi.Interfaces {
				if i.DeviceKey == esxi.Devices[0].Key && i.Kind != model.IfVirtual && i.MAC != "" && uplink == "" {
					uplink = i.MAC
				}
			}
			var vmMACs []string
			for _, i := range esxi.Interfaces {
				if i.Kind == model.IfVirtual && i.MAC != "" {
					vmMACs = append(vmMACs, i.MAC)
				}
			}
			if uplink == "" {
				t.Fatalf("no physical interface MAC on the host: %+v", esxi.Interfaces)
			}
			t.Logf("host %s uplink %s, %d VM NIC MACs, %d guests", esxi.Devices[0].Name, uplink, len(vmMACs), len(esxi.Guests))

			sw := snap("sw", "swos").
				dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(0x7001)}}).
				port("s", "Port5", "").port("s", "Port6", "")
			sw.fdb("s", "Port5", append([]string{uplink}, vmMACs...)...)
			sw.fdb("s", "Port6", mac(0x61)) // something else, unknown
			r := run(t, sw, &sb{esxi})

			host := esxi.Devices[0].Name
			if got := linkStr(r); len(got) != 1 || !strings.HasPrefix(got[0], "sw-core:Port5-"+host+":") || !strings.HasSuffix(got[0], " fdb 50") {
				t.Errorf("links = %q (want one: switch Port5 to the host)\nnotes %v", got, r.Notes)
			}
			guests := 0
			for _, d := range r.Devices {
				if d.IsGuest() {
					guests++
					if d.ParentKey == "" && d.ParentID == "" {
						t.Errorf("guest %s has no host", d.Name)
					}
				}
			}
			if guests != len(esxi.Guests) {
				t.Errorf("guests = %d, want %d", guests, len(esxi.Guests))
			}
		})
	}
}
