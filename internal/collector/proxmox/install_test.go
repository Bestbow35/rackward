package proxmox

import "testing"

func TestInstallOf(t *testing.T) {
	for tags, want := range map[string]bool{"arr;community-script": true, "community-script": true, "community-script;docker": false, "arr": false, "": false} {
		if got := installOf(tags) != nil; got != want {
			t.Errorf("%q: %v", tags, got)
		}
	}
}
