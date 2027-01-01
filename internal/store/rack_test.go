package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

func TestRacks(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	cycle(t, s, dumbLab(), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sw, client := "", ""
	for _, d := range st.Devices {
		switch d.Name {
		case "sw-core":
			sw = d.ID
		case "c3":
			client = d.ID
		}
	}
	if sw == "" || client == "" {
		t.Fatal("lab devices missing")
	}

	for _, bad := range []struct {
		name         string
		units, width int
	}{{"", 12, 19}, {"r", 0, 19}, {"r", MaxRackUnits + 1, 19}, {"r", 12, 23}} {
		if _, err := s.AddRack(ctx, bad.name, bad.units, bad.width); !errors.Is(err, ErrInvalid) {
			t.Errorf("AddRack(%q, %d, %d): %v", bad.name, bad.units, bad.width, err)
		}
	}
	a, err := s.AddRack(ctx, " Main rack ", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRack(ctx, "Main rack", 6, 10); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate name: %v", err)
	}
	b, err := s.AddRack(ctx, "Mini", 6, 10)
	if err != nil {
		t.Fatal(err)
	}

	swItem, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "switch", DeviceID: sw, Preset: "generic-switch-24", Position: 10, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRackItem(ctx, RackItem{RackID: b, Kind: "switch", DeviceID: sw, Position: 1, Height: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("mounting a device twice: %v", err)
	}
	if _, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "server", DeviceID: "nope", Position: 1, Height: 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown device: %v", err)
	}
	for _, bad := range []RackItem{
		{RackID: a, Kind: "toaster", Position: 1, Height: 1},
		{RackID: a, Kind: "patch", Ports: 97, Position: 1, Height: 1},
		{RackID: a, Kind: "patch", Preset: "Not A Slug", Position: 1, Height: 1},
	} {
		if _, err := s.AddRackItem(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("AddRackItem(%+v): %v", bad, err)
		}
	}
	if _, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "shelf", Position: 9, Height: 2}); !errors.Is(err, ErrConflict) {
		t.Errorf("overlap U9–U10 with the switch at U10: %v", err)
	}
	if _, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "shelf", Position: 12, Height: 2}); !errors.Is(err, ErrInvalid) {
		t.Errorf("past the top: %v", err)
	}
	// Passive gear can link a device too: a UPS with a network card.
	ups, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "ups", DeviceID: client, Model: "Smart-UPS 1500", Position: 1, Height: 2})
	if err != nil {
		t.Fatal(err)
	}
	patch, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "patch", Label: "Patch A", Ports: 48, Position: 11, Height: 1})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.UpdateRack(ctx, a, "Main rack", 10, 19, nil); !errors.Is(err, ErrConflict) {
		t.Errorf("shrinking below the patch panel at U11: %v", err)
	}
	if err := s.UpdateRack(ctx, a, "Main", 11, 19, nil); err != nil {
		t.Errorf("resize to what is mounted: %v", err)
	}
	if err := s.UpdateRackItem(ctx, patch, RackItem{RackID: a, Kind: "patch", Position: 10, Height: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("move onto the switch: %v", err)
	}
	if err := s.UpdateRackItem(ctx, ups, RackItem{RackID: a, Kind: "ups", DeviceID: sw, Position: 1, Height: 2}); !errors.Is(err, ErrConflict) {
		t.Errorf("link a device mounted elsewhere: %v", err)
	}
	if err := s.UpdateRackItem(ctx, swItem, RackItem{RackID: a, Kind: "switch", DeviceID: sw, Position: 9, Height: 2}); err != nil {
		t.Errorf("resize in place (ignores itself): %v", err)
	}
	if err := s.UpdateRackItem(ctx, swItem, RackItem{RackID: b, Kind: "switch", DeviceID: sw, Model: "CRS305", Preset: "generic-switch-24", Position: 5, Height: 2}); err != nil {
		t.Errorf("move to the other rack: %v", err)
	}
	if err := s.UpdateRackItem(ctx, 999, RackItem{RackID: b, Kind: "blank", Position: 1, Height: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update unknown item: %v", err)
	}

	racks, err := s.Racks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(racks) != 2 || racks[0].Name != "Main" || racks[0].Units != 11 || racks[1].Width != 10 || len(racks[0].Items) != 2 ||
		racks[0].Items[0].DeviceID != client || racks[0].Items[1].Ports != 48 ||
		len(racks[1].Items) != 1 || racks[1].Items[0].DeviceID != sw || racks[1].Items[0].Model != "CRS305" || racks[1].Items[0].Preset != "generic-switch-24" {
		t.Errorf("racks: %+v", racks)
	}

	if err := s.DeleteRack(ctx, b); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "switch", DeviceID: sw, Position: 3, Height: 1}); err != nil {
		t.Errorf("deleting a rack unmounts its devices: %v", err)
	}
	if err := s.DeleteRackItem(ctx, patch); err != nil {
		t.Error(err)
	}
	if err := s.DeleteRackItem(ctx, patch); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
	if err := s.DeleteRack(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete unknown rack: %v", err)
	}
}

// Migration 00013 turns 00012's "device" items into their device's type and
// keeps everything else.
func TestRackMigration13(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(ctx, path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	cycle(t, s, dumbLab(), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	db := s.db
	fsys, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	var sw string
	if err := db.QueryRowContext(ctx, `SELECT id FROM device WHERE name = 'sw-core'`).Scan(&sw); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO rack (id, name, units) VALUES (1, 'R', 12)`)
	mustExec(t, db, `INSERT INTO rack_item (rack_id, kind, device_id, position, height) VALUES (1, 'device', ?, 12, 1)`, sw)
	mustExec(t, db, `INSERT INTO rack_item (rack_id, kind, label, position, height) VALUES (1, 'ups', 'UPS', 1, 2)`)
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	racks, err := s.Racks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(racks) != 1 || racks[0].Width != 19 || len(racks[0].Items) != 2 ||
		racks[0].Items[0].Kind != "ups" || racks[0].Items[0].Label != "UPS" ||
		racks[0].Items[1].Kind != "switch" || racks[0].Items[1].DeviceID != sw {
		t.Errorf("after 00013: %+v", racks)
	}
	_ = s.Close()
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func TestRackCables(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	a, _ := s.AddRack(ctx, "A", 12, 19)
	b, _ := s.AddRack(ctx, "B", 12, 19)
	patch, err := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "patch", Ports: 24, Position: 12, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	sw, _ := s.AddRackItem(ctx, RackItem{RackID: a, Kind: "switch", Ports: 24, Position: 11, Height: 1})
	other, _ := s.AddRackItem(ctx, RackItem{RackID: b, Kind: "patch", Position: 1, Height: 1})

	c, err := s.AddRackCable(ctx, RackCable{AItem: patch, APort: "1", BItem: sw, BPort: "p1", Color: "yellow", Media: "copper", LinkID: "lnk_1"})
	if err != nil {
		t.Fatal(err)
	}
	// The panel's back is its own port; it leaves the rack.
	exit, err := s.AddRackCable(ctx, RackCable{AItem: patch, APort: "r1", Exit: "office wall jack 3", LinkID: "lnk_1"})
	if err != nil {
		t.Fatal(err)
	}
	// Across racks is fine.
	if _, err := s.AddRackCable(ctx, RackCable{AItem: sw, APort: "s1", BItem: other, BPort: "1", Media: "fiber", SpeedMbps: 10000}); err != nil {
		t.Errorf("cable between racks: %v", err)
	}
	for _, bad := range []RackCable{
		{AItem: patch, APort: "1", BItem: sw, BPort: "p2"},                      // port 1 taken
		{AItem: sw, APort: "p3", BItem: sw, BPort: "p1"},                        // p1 taken (other side)
		{AItem: patch, APort: "r1", Exit: "again"},                              // back of 1 taken
		{AItem: patch, APort: "2", BItem: patch, BPort: "2"},                    // same port
		{AItem: patch, APort: "2", BItem: sw, BPort: "p2", Color: "chartreuse"}, // bad color
		{AItem: patch, APort: "2", BItem: sw, BPort: "p2", Media: "string"},     // bad media
		{AItem: patch, APort: "", BItem: sw, BPort: "p2"},                       // no port
		{AItem: patch, APort: "2"},                                              // leaves, but to where?
		{AItem: patch, APort: "2", BItem: sw},                                   // item without a port
		{AItem: patch, APort: "2", BItem: 999, BPort: "1"},                      // unknown item
	} {
		if _, err := s.AddRackCable(ctx, bad); err == nil {
			t.Errorf("AddRackCable(%+v) accepted", bad)
		}
	}
	if err := s.UpdateRackCable(ctx, c, CableLook{Color: "red", Label: "uplink", Media: "copper", SpeedMbps: 2500}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRackCable(ctx, exit, CableLook{Color: "blue"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("an exit must keep saying where it goes: %v", err)
	}
	if err := s.UpdateRackCable(ctx, exit, CableLook{Color: "blue", Exit: "office 3"}); err != nil {
		t.Fatal(err)
	}
	cs, err := s.RackCables(ctx)
	if err != nil || len(cs) != 3 || cs[0].Color != "red" || cs[0].SpeedMbps != 2500 || cs[0].LinkID != "lnk_1" ||
		cs[1].BItem != 0 || cs[1].Exit != "office 3" || cs[2].Media != "fiber" {
		t.Fatalf("cables: %+v %v", cs, err)
	}
	// Moving an item to another rack keeps its cables.
	if err := s.UpdateRackItem(ctx, sw, RackItem{RackID: b, Kind: "switch", Position: 5, Height: 1}); err != nil {
		t.Fatal(err)
	}
	if cs, _ := s.RackCables(ctx); len(cs) != 3 {
		t.Errorf("move to another rack dropped cables: %+v", cs)
	}
	// Replug an end; a taken port is refused.
	if err := s.UpdateRackCable(ctx, c, CableLook{Color: "red", BPort: "p9"}); err != nil {
		t.Errorf("replug: %v", err)
	}
	if err := s.UpdateRackCable(ctx, c, CableLook{Color: "red", BPort: "s1"}); !errors.Is(err, ErrConflict) {
		t.Errorf("replug onto a taken port: %v", err)
	}
	// A route is all or nothing.
	if _, err := s.AddRackRoute(ctx, []RackCable{
		{AItem: sw, APort: "p5", BItem: patch, BPort: "5", LinkID: "lnk_2"},
		{AItem: patch, APort: "r5", BItem: sw, BPort: "s1", LinkID: "lnk_2"}, // s1 is taken
	}); !errors.Is(err, ErrConflict) {
		t.Errorf("route with a taken port: %v", err)
	}
	if cs, _ := s.RackCables(ctx); len(cs) != 3 {
		t.Errorf("a failed route left cables behind: %+v", cs)
	}
	if ids, err := s.AddRackRoute(ctx, []RackCable{
		{AItem: sw, APort: "p5", BItem: patch, BPort: "5", LinkID: "lnk_2"},
		{AItem: patch, APort: "r5", Exit: "desk", LinkID: "lnk_2"},
	}); err != nil || len(ids) != 2 {
		t.Fatalf("route: %v %v", ids, err)
	}
	if n, err := s.DeleteRackRoute(ctx, "lnk_2"); err != nil || n != 2 {
		t.Errorf("delete route: %d %v", n, err)
	}
	if err := s.DeleteRackItem(ctx, patch); err != nil {
		t.Fatal(err)
	}
	if cs, _ := s.RackCables(ctx); len(cs) != 1 {
		t.Errorf("cables outlived their item: %+v", cs)
	}
	if err := s.DeleteRackCable(ctx, exit); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete a removed cable: %v", err)
	}
}

func TestBMCs(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	cycle(t, s, dumbLab(), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, d := range st.Devices {
		ids[d.Name] = d.ID
	}
	host, ctl, ctl2 := ids["sw-core"], ids["c3"], ids["c4"]
	if host == "" || ctl == "" || ctl2 == "" {
		t.Fatalf("lab devices missing: %v", ids)
	}
	r, _ := s.AddRack(ctx, "R", 12, 19)
	off, _ := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "server", Label: "r740 (off)", Position: 1, Height: 2})
	linked, _ := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "server", DeviceID: host, Position: 3, Height: 2})

	for _, bad := range []BMC{{DeviceID: ctl}, {DeviceID: ctl, HostDeviceID: host, HostItemID: off}, {DeviceID: ctl, HostDeviceID: ctl},
		{DeviceID: "nope", HostDeviceID: host}, {DeviceID: ctl, HostDeviceID: "nope"}, {DeviceID: ctl, HostItemID: 999}} {
		if err := s.SetBMC(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("SetBMC(%+v): %v", bad, err)
		}
	}
	// A rack item linked to a device is stored as the device.
	if err := s.SetBMC(ctx, BMC{DeviceID: ctl, HostItemID: linked}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBMC(ctx, BMC{DeviceID: ctl2, HostItemID: off}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.BMCs(ctx)
	want := []BMC{{DeviceID: ctl2, HostItemID: off}, {DeviceID: ctl, HostDeviceID: host}}
	if ctl < ctl2 {
		want[0], want[1] = want[1], want[0]
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("BMCs = %+v, want %+v", got, want)
	}
	// A controller isn't a host, a host isn't a controller.
	if err := s.SetBMC(ctx, BMC{DeviceID: host, HostDeviceID: ids["c5"]}); !errors.Is(err, ErrConflict) {
		t.Errorf("host as controller: %v", err)
	}
	if err := s.SetBMC(ctx, BMC{DeviceID: ids["c5"], HostDeviceID: ctl}); !errors.Is(err, ErrConflict) {
		t.Errorf("controller as host: %v", err)
	}
	// One per host: the host's new controller replaces the old one.
	if err := s.SetBMC(ctx, BMC{DeviceID: ctl2, HostDeviceID: host}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.BMCs(ctx); len(got) != 1 || got[0] != (BMC{DeviceID: ctl2, HostDeviceID: host}) {
		t.Fatalf("after replacing: %+v", got)
	}
	// Removing the rack item it was on removes it.
	if err := s.SetBMC(ctx, BMC{DeviceID: ctl, HostItemID: off}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRackItem(ctx, off); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.BMCs(ctx); len(got) != 1 {
		t.Fatalf("after unmounting its host: %+v", got)
	}
	if err := s.DeleteBMC(ctx, ctl2); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBMC(ctx, ctl2); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}

func TestRackCableFarEnd(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	r, _ := s.AddRack(ctx, "R", 12, 19)
	patch, _ := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "patch", Ports: 24, Position: 12, Height: 1})
	srv, _ := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "server", Position: 1, Height: 2})
	sw, _ := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "switch", Ports: 24, Position: 11, Height: 1})
	out, err := s.AddRackCable(ctx, RackCable{AItem: patch, APort: "r2", Exit: "192.0.2.10", Color: "blue"})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := s.AddRackCable(ctx, RackCable{AItem: sw, APort: "p1", BItem: srv, BPort: "nic", Color: "blue"})
	look := CableLook{Color: "blue"}
	// Out of the rack → into the server's management port.
	l := look
	l.BItem, l.BPort = srv, "bmc"
	if err := s.UpdateRackCable(ctx, out, l); err != nil {
		t.Fatal(err)
	}
	cs, _ := s.RackCables(ctx)
	if c := find(cs, out); c.BItem != srv || c.BPort != "bmc" || c.Exit != "" {
		t.Fatalf("plugged in: %+v", c)
	}
	// Onto a port that has a cable: refused.
	l.BPort = "nic"
	if err := s.UpdateRackCable(ctx, out, l); !errors.Is(err, ErrConflict) {
		t.Errorf("onto a taken port: %v", err)
	}
	// Needs a port, and both choices at once is wrong.
	l.BPort = ""
	if err := s.UpdateRackCable(ctx, out, l); !errors.Is(err, ErrInvalid) {
		t.Errorf("no port: %v", err)
	}
	l = look
	l.BItem, l.BPort, l.Leaves = srv, "bmc", true
	if err := s.UpdateRackCable(ctx, out, l); !errors.Is(err, ErrInvalid) {
		t.Errorf("both: %v", err)
	}
	// Back out of the rack.
	l = look
	l.Leaves, l.Exit = true, "office"
	if err := s.UpdateRackCable(ctx, out, l); err != nil {
		t.Fatal(err)
	}
	cs, _ = s.RackCables(ctx)
	if c := find(cs, out); c.BItem != 0 || c.BPort != "" || c.Exit != "office" {
		t.Fatalf("left the rack: %+v", c)
	}
	_ = other
}

func find(cs []RackCable, id int64) RackCable {
	for _, c := range cs {
		if c.ID == id {
			return c
		}
	}
	return RackCable{}
}

// The host is the hardware, whether the controller points to its device or
// directly to an item. A guest is still a guest if its parent is missing.
func TestRackHostOnly(t *testing.T) {
	ctx := t.Context()
	s := open(t)
	for _, id := range []string{"host", "ctl", "other", "guest"} {
		mustExec(t, s.DB(), `INSERT INTO device (id, kind, source, first_seen, last_seen) VALUES (?, 'server', 'test', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, id)
	}
	r, err := s.AddRack(ctx, "R", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	blank := RackItem{RackID: r, Kind: "server", Position: 1, Height: 1}
	off, err := s.AddRackItem(ctx, blank)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []BMC{{DeviceID: "ctl", HostDeviceID: "host"}, {DeviceID: "other", HostItemID: off}} {
		if err := s.SetBMC(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	host := RackItem{RackID: r, Kind: "server", DeviceID: "host", Position: 2, Height: 1}
	if _, err := s.AddRackItem(ctx, host); err != nil {
		t.Fatal(err)
	}
	refused := func(id string) {
		t.Helper()
		it := RackItem{RackID: r, Kind: "computer", DeviceID: id, Position: 3, Height: 1}
		if _, err := s.AddRackItem(ctx, it); !errors.Is(err, ErrConflict) {
			t.Fatalf("mounted %s as separate hardware: %v", id, err)
		}
		if err := s.UpdateRackItem(ctx, off, it); !errors.Is(err, ErrConflict) {
			t.Fatalf("linked %s to another item: %v", id, err)
		}
	}
	refused("ctl")
	refused("other")
	for _, kind := range []string{"vm", "lxc", "container", "app"} {
		mustExec(t, s.DB(), `UPDATE device SET guest_kind = ? WHERE id = 'guest'`, kind)
		refused("guest")
	}
}

func TestRackMountedController(t *testing.T) {
	ctx := t.Context()
	s := open(t)
	cycle(t, s, dumbLab(), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, d := range st.Devices {
		ids[d.Name] = d.ID
	}
	b := BMC{DeviceID: ids["c3"], HostDeviceID: ids["c4"]}
	r, err := s.AddRack(ctx, "R", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	it := RackItem{RackID: r, Kind: "computer", DeviceID: b.DeviceID, Position: 1, Height: 1}
	id, err := s.AddRackItem(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetBMC(ctx, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("mounted device became a controller: %v", err)
	}

	// A layout saved before this check remains editable. Removing the extra
	// item leaves the management relationship intact, even across Undo.
	mustExec(t, s.DB(), `INSERT INTO device_bmc (device_id, host_device_id) VALUES (?, ?)`, b.DeviceID, b.HostDeviceID)
	if err := s.SetBMC(ctx, b); err != nil {
		t.Fatal(err)
	}
	it.Position = 2
	if err := s.UpdateRackItem(ctx, id, it); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRackItem(ctx, id); err != nil {
		t.Fatal(err)
	}
	undo, err := s.LastRackUndo(ctx)
	if err != nil || undo == nil {
		t.Fatalf("missing undo: %v", err)
	}
	if _, err := s.UndoRack(ctx, undo.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.BMCs(ctx); err != nil || len(got) != 1 || got[0] != b {
		t.Fatalf("controller changed: %+v %v", got, err)
	}
	if got, err := s.Racks(ctx); err != nil || len(got) != 1 || len(got[0].Items) != 1 || got[0].Items[0].Position != 2 || got[0].Items[0].DeviceID != b.DeviceID {
		t.Fatalf("item changed: %+v %v", got, err)
	}
}

// A shelf item keeps its pose when duplicated or moved between U racks.
// Taking it off the shelf or moving the whole shelf into a media box clears it.
func TestRackShelfOrientation(t *testing.T) {
	ctx, s := t.Context(), open(t)
	wide, err := s.AddRack(ctx, "Wide", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	small, err := s.AddRack(ctx, "Small", 8, 10)
	if err != nil {
		t.Fatal(err)
	}
	box, err := s.AddBox(ctx, "Closet", 52)
	if err != nil {
		t.Fatal(err)
	}
	add := func(it RackItem) int64 {
		t.Helper()
		id, err := s.AddRackItem(ctx, it)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	get := func(id int64) RackItem {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range racks {
			for _, it := range r.Items {
				if it.ID == id {
					return it
				}
			}
		}
		t.Fatalf("no item %d", id)
		return RackItem{}
	}
	shelf := add(RackItem{Kind: "shelf", RackID: wide, Position: 2, Height: 3})
	a := add(RackItem{Kind: "router", ShelfID: shelf, Orientation: "horizontal"})
	b := add(get(a))
	if it := get(b); it.Orientation != "horizontal" || it.Height != 3 || it.Position != 2 {
		t.Fatalf("duplicate: %+v", it)
	}
	sh := get(shelf)
	sh.RackID = small
	if err := s.UpdateRackItem(ctx, shelf, sh); err != nil {
		t.Fatal(err)
	}
	it := get(a)
	if it.RackID != small || it.Orientation != "horizontal" {
		t.Fatalf("in 10-inch rack: %+v", it)
	}
	it.ShelfID, it.Position, it.Height = 0, 6, 1
	if err := s.UpdateRackItem(ctx, a, it); err != nil || get(a).Orientation != "" {
		t.Fatal("off the shelf:", get(a), err)
	}
	sh.RackID = box
	if err := s.UpdateRackItem(ctx, shelf, sh); err != nil || get(b).Orientation != "" {
		t.Fatal("moved into box:", get(b), err)
	}
	if err := s.UpdateRackItem(ctx, b, RackItem{Kind: "router", ShelfID: shelf, Orientation: "vertical"}); err != nil || get(b).Orientation != "" {
		t.Fatal("on box shelf:", get(b), err)
	}
}

// An existing shelf and its cables survive the upgrade, and changing the
// orientation can be undone. Undo steps from before rooms are gone (00100).
func TestRackMigration98(t *testing.T) {
	ctx, s := t.Context(), open(t)
	fsys, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, s.db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 97); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s.db, `INSERT INTO rack (id, name, units) VALUES (1, 'R', 12)`)
	mustExec(t, s.db, `INSERT INTO rack_item (id, rack_id, kind, position, height) VALUES (1, 1, 'shelf', 5, 2)`)
	mustExec(t, s.db, `INSERT INTO rack_item (id, rack_id, kind, position, height, shelf_id) VALUES (2, 1, 'router', 5, 2, 1)`)
	mustExec(t, s.db, `INSERT INTO rack_cable (a_item, a_port, exit) VALUES (2, 'wan', 'Office')`)
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check := func(want string, n int) RackItem {
		t.Helper()
		rs, err := s.Racks(ctx)
		if err != nil || len(rs) != 1 || len(rs[0].Items) != 2 {
			t.Fatal(rs, err)
		}
		it := rs[0].Items[1]
		if it.Orientation != want || it.ShelfID != 1 || it.Position != 5 || it.Height != 2 {
			t.Fatalf("want %q, got %+v", want, it)
		}
		if cs, err := s.RackCables(ctx); err != nil || len(cs) != n || n > 0 && (cs[0].AItem != it.ID || cs[0].APort != "wan") {
			t.Fatal("cables:", cs, err)
		}
		return it
	}
	it := check("", 1)
	for _, o := range []string{"vertical", "horizontal"} {
		it.Orientation = o
		if err := s.UpdateRackItem(ctx, it.ID, it); err != nil {
			t.Fatal(err)
		}
		check(o, 1)
	}
	undo := func() {
		t.Helper()
		u, err := s.LastRackUndo(ctx)
		if err != nil || u == nil {
			t.Fatal("missing undo", err)
		}
		if _, err := s.UndoRack(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	undo()
	check("vertical", 1)
	undo()
	check("", 1)
	if u, err := s.LastRackUndo(ctx); err != nil || u != nil {
		t.Fatal("a step from before the upgrade:", u, err)
	}
}
