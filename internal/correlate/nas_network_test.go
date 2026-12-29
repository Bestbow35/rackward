package correlate_test

import (
	"fmt"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/mikrotik"
	"github.com/Bestbow35/rackward/internal/collector/omada"
	"github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/collector/swos"
	"github.com/Bestbow35/rackward/internal/collector/synology"
	"github.com/Bestbow35/rackward/internal/collector/unifi"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// Give the DSM system view a NIC seen in an existing switch fixture.
// No IP, DNS, matching host name or controller-specific join is needed.
func TestNASNetworkIdentity(t *testing.T) {
	ros := func(name string, raw collector.Raw) (*collector.Snapshot, error) {
		return mikrotik.Parse(name, "10.0.0.42", raw)
	}
	for _, tc := range []struct {
		path             string
		parse            collector.ParseFunc
		port, mac, iface string
		source           model.LinkSource
	}{
		{"unifi/unifi-os", unifi.Parse, "Port 8", "02:00:00:00:00:3f", "eth1", model.LinkFDB},
		{"omada/synthetic-6.4", omada.Parse, "Port 4", "02:00:00:00:07:20", "eth1", model.LinkFDB},
		{"mikrotik/synthetic-7", ros, "sfp-sfpplus15", "02:00:00:00:00:1b", "eth1", model.LinkFDB},
		{"swos/2.18", swos.Parse, "Port15", "02:00:00:00:00:1b", "eth1", model.LinkFDB},
		{"snmp/swos-2.18", snmp.Parse, "Port15", "02:00:00:00:00:1b", "eth1", model.LinkFDB},
		{"snmp/synthetic-lldp", snmp.Parse, "g1", "02:00:00:00:20:01", "eth0", model.LinkLLDP},
		{"snmp/synthetic-lldp", snmp.Parse, "g2", "02:00:00:00:30:01", "eth1", ""}, // also holds an unknown MAC
	} {
		t.Run(tc.path+"-"+tc.port, func(t *testing.T) {
			raw, err := collector.ReadRaw("../../testdata/" + tc.path)
			if err != nil {
				t.Fatal(err)
			}
			sw, err := tc.parse("network", raw)
			if err != nil {
				t.Fatal(err)
			}
			dsm := collector.Raw{
				synology.FileInfo:    []byte(`{"success":true,"data":{"model":"DS918+","serial":"SYNTHETIC123"}}`),
				synology.FileNetwork: []byte(`{"success":true,"data":{"hostname":"storage-01","interfaces":[]}}`),
			}
			for _, visible := range []bool{false, true} {
				if visible {
					dsm[synology.FileSystemNetwork] = []byte(fmt.Sprintf(`{"success":true,"data":{"nif":[{"id":"%s","mac":"%s","status":"connected"}]}}`, tc.iface, tc.mac))
				}
				nas, err := synology.Parse("dsm", dsm)
				if err != nil {
					t.Fatal(err)
				}
				r := correlate.Correlate([]*collector.Snapshot{sw, nas})
				id := "dsm/" + nas.Devices[0].Key
				if r.Device(id) == nil {
					t.Fatal("NAS missing")
				}
				count := 0
				for _, l := range r.Links {
					a, b := l.A, l.B
					if a.DeviceID == id {
						a, b = b, a
					}
					if b.DeviceID != id {
						continue
					}
					count++
					if a.Interface != tc.port || b.Interface != tc.iface || l.Source != tc.source {
						t.Errorf("unexpected link %+v", l)
					}
				}
				want := 0
				if visible && tc.source != "" {
					want = 1
				}
				if count != want {
					t.Errorf("NIC present=%v: got %d links, expected %d", visible, count, want)
				}
			}
		})
	}
}
