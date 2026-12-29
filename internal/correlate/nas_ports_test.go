package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestNASPortConfirmation(t *testing.T) {
	const id = "storage/nas"
	nas := snap("storage", "synology").dev(model.Device{Key: "nas", Kind: model.KindNAS, Serial: "NAS-A"})
	sw := snap("net", "snmp").dev(model.Device{Key: "switch"}).port("switch", "g1", mac(11)).port("switch", "g2", mac(12)).fdb("switch", "g1", mac(1))
	client := snap("controller", "omada").dev(model.Device{Key: "client", Kind: model.KindClient, Observed: true}).port("client", "", mac(1))
	inputs := []*collector.Snapshot{nas.s, sw.s, client.s}
	confirm := func(port int) *Result {
		m := &Manual{NASPorts: map[string]NASPorts{id: {Serial: "NAS-A", Ports: []model.NASPort{{MAC: mac(1), Port: port}}}}}
		return CorrelateWith(inputs, m)
	}
	check := func(port int, local, remote string) {
		t.Helper()
		r := confirm(port)
		if len(r.Devices) != 2 || len(r.Links) != 1 {
			t.Fatalf("devices %+v links %+v", r.Devices, r.Links)
		}
		l := r.Links[0]
		a, b := l.A, l.B
		if a.DeviceID == id {
			a, b = b, a
		}
		if b.DeviceID != id || b.Interface != local || a.Interface != remote || l.Source != model.LinkFDB {
			t.Fatalf("port %d: %+v", port, l)
		}
	}
	check(0, "", "g1")
	check(2, "eth1", "g1")
	sw.s.FDB[0].Port = "g2"
	check(2, "eth1", "g2")
	// The confirmation must not change its input or invent a link without switch evidence.
	if len(nas.s.Interfaces) != 0 || len(nas.s.Devices[0].MACs) != 0 || len(Correlate(inputs).Devices) != 3 {
		t.Fatal("confirmation persisted in collector snapshot")
	}
	sw.s.FDB = nil
	if r := confirm(2); len(r.Links) != 0 || r.Interface(id, "eth1").OperUp {
		t.Fatal("invented a physical connection")
	}
	nas.s.Devices[0].Serial = "NAS-B"
	if r := confirm(2); len(r.Devices) != 3 || r.Interface(id, "eth1") != nil {
		t.Fatal("replacement inherited original NIC")
	}
}

func TestNASPortVeto(t *testing.T) {
	for _, tc := range []struct {
		name          string
		extra         *sb
		port, address string
	}{
		{"same jack, different NIC", nil, "eth1", mac(2)},
		{"same NIC, different jack", nil, "eth0", mac(1)},
		{"other owner", snap("other", "snmp").dev(model.Device{Key: "other"}).port("other", "g1", mac(1)), "", ""},
		{"wireless", snap("wifi", "unifi").dev(model.Device{Key: "client", Kind: model.KindClient, Observed: true}).port("client", "", mac(1), kind(model.IfWireless)), "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := snap("storage", "synology").dev(model.Device{Key: "nas", Kind: model.KindNAS, Serial: "NAS-A"})
			inputs := []*collector.Snapshot{d.s}
			if tc.extra != nil {
				inputs = append(inputs, tc.extra.s)
			} else {
				d.port("nas", tc.port, tc.address)
			}
			m := &Manual{NASPorts: map[string]NASPorts{"storage/nas": {Serial: "NAS-A", Ports: []model.NASPort{{MAC: mac(1), Port: 2}}}}}
			r := CorrelateWith(inputs, m)
			if len(r.Notes) == 0 || len(r.Devices) != len(inputs) {
				t.Fatalf("conflict not recorded: %+v", r.Notes)
			}
			if i := r.Interface("storage/nas", "eth1"); i != nil && i.MAC == mac(1) {
				t.Fatal("conflicting assignment accepted")
			}
		})
	}
}
