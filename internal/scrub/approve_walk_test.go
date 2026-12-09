package scrub

import (
	"strings"
	"testing"
)

// An all-zero forwarding entry and a subnet mask identify nothing; a real
// address elsewhere, and a mask-shaped value outside the mask column, still do.
func TestWalkConstantsAreNotLeaks(t *testing.T) {
	check := func(walk string) string {
		bad, err := Unapproved("snmp", map[string][]byte{"walk.txt": []byte(walk)})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(bad, "\n")
	}
	if got := check(".1.3.6.1.2.1.17.7.1.2.2.1.2.3.0.0.0.0.0.0 i 0\n.1.3.6.1.2.1.4.20.1.3.10.0.0.1 a 192.0.0.0\n"); strings.Contains(got, "real ") {
		t.Errorf("constants reported as real:\n%s", got)
	}
	for _, walk := range []string{
		".1.3.6.1.2.1.4.20.1.3.10.0.0.1 a 192.168.7.9\n",
		".1.3.6.1.2.1.4.21.1.7.10.0.0.1 a 192.0.0.0\n",
		".1.3.6.1.2.1.17.7.1.2.2.1.2.3.0.17.34.51.68.85 i 1\n",
	} {
		if got := check(walk); !strings.Contains(got, "real ") {
			t.Errorf("not reported: %s", walk)
		}
	}
}
