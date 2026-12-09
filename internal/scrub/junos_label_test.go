package scrub

import "testing"

// Junos factory interface names identify nothing and carry the unit structure a
// fixture is recorded for; user descriptions are still replaced.
func TestJunosFactoryNamesKept(t *testing.T) {
	m := &Map{Labels: map[string]string{}}
	for _, s := range []string{"ge-0/0/1", "ge-0/1/0.0", "xe-0/1/0", "ae0", "ae0.0", "me0.0", "vme", "bme0.32768",
		"lo0.16384", "vlan", "vlan.0", "lsi", "dsc", "tap", "gre", "ipip", "pime", "pimd", "mtun"} {
		if got := m.Label(s); got != s {
			t.Errorf("Label(%q) = %q, want it kept", s, got)
		}
	}
	for _, s := range []string{"nas ge-0/0/1", "ge-0/0/1 to office", "gre-to-office", "vlan servers", "ae0 uplink"} {
		if got := m.Label(s); got == s {
			t.Errorf("Label(%q) kept a user label", s)
		}
	}
}
