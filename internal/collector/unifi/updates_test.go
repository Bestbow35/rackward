package unifi

import "testing"

// The controller's firmware list (M19): every device reports what it runs;
// the one the controller can upgrade says to what.
func TestParseFirmwareUpdates(t *testing.T) {
	snap, err := Parse("unifi", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Updates) != 7 {
		t.Fatalf("updates = %d: %+v", len(snap.Updates), snap.Updates)
	}
	var newer int
	for _, u := range snap.Updates {
		if u.Product != "UniFi firmware" || u.Current == "" || u.DeviceKey == "" {
			t.Errorf("update = %+v", u)
		}
		if u.Latest != "" {
			newer++
			if u.Current != "7.5.15.17146" || u.Latest != "7.6.11.17272" {
				t.Errorf("upgradable = %+v", u)
			}
		}
	}
	if newer != 1 {
		t.Errorf("%d upgradable, want 1", newer)
	}
}
