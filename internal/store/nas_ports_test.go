package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestNASPorts(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	dsm := collector.NewSnapshot("dsm", "synology")
	dsm.Devices = []model.Device{{Key: "nas", Source: "synology", Kind: model.KindNAS, Serial: "NAS-01"}}
	cycle(t, s, []*collector.Snapshot{dsm}, time.Now())
	st, err := s.LoadState(ctx)
	must(t, err)
	id := st.Devices[0].ID
	const mac = "02:00:00:00:00:ab"
	save := func(ports []model.NASPort, want error) {
		t.Helper()
		if err := s.SetNASPorts(ctx, id, "NAS-01", ports); !errors.Is(err, want) {
			t.Fatalf("ports %v: got %v, want %v", ports, err, want)
		}
	}
	check := func(want ...model.NASPort) {
		t.Helper()
		st, err := s.LoadState(ctx)
		must(t, err)
		if got := st.NASPorts[id]; !slices.Equal(got, want) {
			t.Fatalf("ports: got %v, want %v", got, want)
		}
	}
	// Save one card, then edit it after the first scan has applied it.
	save([]model.NASPort{{MAC: "02-00-00-00-00-AB", Port: 1}}, nil)
	cycle(t, s, []*collector.Snapshot{dsm}, time.Now())
	check(model.NASPort{MAC: mac, Port: 1})
	save([]model.NASPort{{MAC: mac, Port: 2}}, nil)
	check(model.NASPort{MAC: mac, Port: 2})
	for _, invalid := range [][]model.NASPort{
		nil, {{MAC: "bad"}}, {{MAC: "01:80:c2:00:00:0e"}}, {{MAC: "00:00:00:00:00:00"}},
		{{MAC: mac, Port: -1}}, {{MAC: mac, Port: 257}},
		{{MAC: mac, Port: 1}, {MAC: "02-00-00-00-00-AB", Port: 2}},
		{{MAC: mac, Port: 1}, {MAC: "02:00:00:00:00:ac", Port: 1}},
	} {
		save(invalid, ErrInvalid)
	}
	check(model.NASPort{MAC: mac, Port: 2}) // failed edits are atomic
	save([]model.NASPort{}, nil)
	check()
	ports := []model.NASPort{{MAC: mac}, {MAC: "02:00:00:00:00:ac"}, {MAC: "02:00:00:00:00:ad", Port: 256}}
	save(ports, nil)
	check(ports...)

	// A replacement at the same address must not inherit these assignments.
	_, err = s.DB().ExecContext(ctx, `UPDATE device SET serial = 'NAS-02' WHERE id = ?`, id)
	must(t, err)
	check()
	save([]model.NASPort{}, ErrConflict)
	_, err = s.DB().ExecContext(ctx, `DELETE FROM device WHERE id = ?`, id)
	must(t, err)
	var n int
	must(t, s.DB().QueryRowContext(ctx, `SELECT count(*) FROM nas_port`).Scan(&n))
	if n != 0 {
		t.Errorf("deleted NAS left %d assignments", n)
	}
	save(ports, ErrNotFound)
}

func TestNASPortBondMAC(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	const mac = "02:00:00:00:00:ab"
	dsm := collector.NewSnapshot("dsm", "synology")
	dsm.Devices = []model.Device{{Key: "nas", Source: "synology", Kind: model.KindNAS, Serial: "NAS-01"}}
	dsm.Interfaces = []model.Interface{
		{DeviceKey: "nas", Name: "ovs_bond0", Kind: model.IfBond, MAC: mac, Source: "synology"},
		{DeviceKey: "nas", Name: "eth0", Kind: model.IfEthernet, BondParent: "ovs_bond0", PortIndex: 1, Source: "synology"},
		{DeviceKey: "nas", Name: "eth1", Kind: model.IfEthernet, BondParent: "ovs_bond1", PortIndex: 2, Source: "synology"},
	}
	scan := func() map[string]model.Interface {
		t.Helper()
		cycle(t, s, []*collector.Snapshot{dsm}, time.Now())
		st, err := s.LoadState(ctx)
		must(t, err)
		ifs := map[string]model.Interface{}
		for _, i := range st.Interfaces {
			ifs[i.Name] = i
		}
		return ifs
	}
	id := scan()["ovs_bond0"].DeviceID
	save := func(port int) error {
		return s.SetNASPorts(ctx, id, "NAS-01", []model.NASPort{{MAC: mac, Port: port}})
	}
	must(t, save(1))
	ifs := scan()
	member, bond := ifs["eth0"], ifs["ovs_bond0"]
	if member.MAC != mac || member.Source != model.SourceNASPort || member.BondParent != "ovs_bond0" ||
		bond.MAC != mac || bond.Source != "synology" {
		t.Fatalf("assignment or bond lost: %+v", ifs)
	}
	must(t, save(1)) // a confirmed member must stay editable
	for _, port := range []int{2, 3} {
		if err := save(port); !errors.Is(err, ErrConflict) {
			t.Errorf("LAN %d is outside the bond, got %v", port, err)
		}
	}
	dsm.Interfaces[1].BondParent = ""
	if i := scan()["eth0"]; i.Source != "synology" || i.MAC != "" {
		t.Errorf("assignment followed the jack out of the bond: %+v", i)
	}
}

func TestNASPortConflicts(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	const card, other, wired, wifi = "02:00:00:00:00:01", "02:00:00:00:00:02", "02:00:00:00:00:03", "02:00:00:00:00:04"
	dsm := collector.NewSnapshot("dsm", "synology")
	dsm.Devices = []model.Device{
		{Key: "a", Source: "synology", Kind: model.KindNAS, Serial: "NAS-A"},
		{Key: "b", Source: "synology", Kind: model.KindNAS, Serial: "NAS-B", MACs: []string{other}},
	}
	dsm.Interfaces = []model.Interface{{DeviceKey: "a", Name: "eth0", Kind: model.IfEthernet, MAC: card, PortIndex: 1, Source: "synology"}}
	ctl := collector.NewSnapshot("ctl", "unifi")
	ctl.Devices = []model.Device{
		{Key: "lan", Source: "unifi", Kind: model.KindClient, Observed: true, MACs: []string{wired}},
		{Key: "wifi", Source: "unifi", Kind: model.KindClient, Observed: true, MACs: []string{wifi}},
	}
	ctl.Interfaces = []model.Interface{{DeviceKey: "wifi", Kind: model.IfWireless, MAC: wifi, Source: "unifi"}}
	cycle(t, s, []*collector.Snapshot{dsm, ctl}, time.Now())
	st, err := s.LoadState(ctx)
	must(t, err)
	ids := map[string]string{}
	for _, d := range st.Devices {
		ids[d.Serial] = d.ID
	}
	set := func(serial, mac string, port int, want error) {
		t.Helper()
		err := s.SetNASPorts(ctx, ids[serial], serial, []model.NASPort{{MAC: mac, Port: port}})
		if !errors.Is(err, want) {
			t.Errorf("%s, MAC %s, port %d: got %v, want %v", serial, mac, port, err, want)
		}
	}
	set("NAS-A", card, 1, nil)
	set("NAS-A", card, 2, ErrConflict)
	set("NAS-A", wired, 1, ErrConflict)
	set("NAS-A", other, 0, ErrConflict)
	set("NAS-A", wifi, 2, ErrConflict)
	set("NAS-A", wired, 2, nil)
	set("NAS-B", wired, 1, ErrConflict)
	must(t, s.SetNASPorts(ctx, ids["NAS-A"], "NAS-A", []model.NASPort{}))
	set("NAS-B", wired, 1, nil)

	// A replacement hides the previous serial's assignments. Only the card
	// explicitly reassigned to A changes hands, even if B comes back.
	spare := model.NASPort{MAC: "02:00:00:00:00:05", Port: 2}
	must(t, s.SetNASPorts(ctx, ids["NAS-B"], "NAS-B", []model.NASPort{{MAC: wired, Port: 1}, spare}))
	_, err = s.DB().ExecContext(ctx, `UPDATE device SET serial = 'NAS-C' WHERE id = ?`, ids["NAS-B"])
	must(t, err)
	set("NAS-A", wired, 2, nil)
	_, err = s.DB().ExecContext(ctx, `UPDATE device SET serial = 'NAS-B' WHERE id = ?`, ids["NAS-B"])
	must(t, err)
	set("NAS-B", wired, 1, ErrConflict)
	st, err = s.LoadState(ctx)
	must(t, err)
	if !slices.Equal(st.NASPorts[ids["NAS-B"]], []model.NASPort{spare}) ||
		!slices.Equal(st.NASPorts[ids["NAS-A"]], []model.NASPort{{MAC: wired, Port: 2}}) {
		t.Errorf("assignments after the original NAS returned: %v", st.NASPorts)
	}
}
