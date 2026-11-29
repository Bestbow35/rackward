package proxmox

import "testing"

func TestParseUpdates(t *testing.T) {
	snap, err := Parse("pve", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Updates) != 1 {
		t.Fatalf("updates = %+v", snap.Updates)
	}
	u := snap.Updates[0]
	if u.Product != "Proxmox VE" || u.Current != "9.2.21" || u.Latest != "9.3.1" || u.Packages != 4 ||
		u.DeviceKey != snap.Devices[0].Key || u.Source != "pve" {
		t.Errorf("update = %+v", u)
	}

	// Nothing pending: up to date, still reported (it was read).
	raw := load(t)
	raw[AptFile("dev-02")] = []byte(`{"data":[]}`)
	snap, err = Parse("pve", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Updates) != 1 || snap.Updates[0].Latest != "" || snap.Updates[0].Current != "9.2.21" {
		t.Errorf("up to date = %+v", snap.Updates)
	}

	// Not read (permission, or health not due): no report, so the last one is kept.
	raw = load(t)
	delete(raw, AptFile("dev-02"))
	if snap, err = Parse("pve", raw); err != nil || len(snap.Updates) != 0 {
		t.Errorf("not read = %+v, %v", snap.Updates, err)
	}
}
