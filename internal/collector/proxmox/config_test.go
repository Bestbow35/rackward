package proxmox

import (
	"strings"
	"testing"
)

func TestGuestConfigs(t *testing.T) {
	snap, err := Parse("pve", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Configs) == 0 || len(snap.Configs) != len(snap.Guests) {
		t.Fatalf("%d configs for %d guests", len(snap.Configs), len(snap.Guests))
	}
	guests := map[string]bool{}
	for _, g := range snap.Guests {
		guests[g.Key] = true
	}
	for _, c := range snap.Configs {
		if !guests[c.DeviceKey] || c.Format != "kv" || c.Ext != ".conf" || c.Source != "pve" {
			t.Errorf("config %+v", c)
		}
		// Scrubbed fixtures keep only the fields the parser reads; a live read keeps every line.
		if strings.Contains(c.Content, "digest:") || !strings.Contains(c.Content, "net0: ") {
			t.Errorf("%s:\n%s", c.DeviceKey, c.Content)
		}
		want := ConfigVM
		if strings.HasPrefix(c.DeviceKey, "lxc:") {
			want = ConfigLXC
		}
		if c.Name != want {
			t.Errorf("%s named %q", c.DeviceKey, c.Name)
		}
	}
}
