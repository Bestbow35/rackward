package unifi

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/configs"
)

func TestConfigs(t *testing.T) {
	configs.SetMaskKey(nil)
	snap, err := Parse("gw", load(t))
	if err != nil {
		t.Fatal(err)
	}
	var site, sw string
	devices := 0
	for _, c := range snap.Configs {
		switch c.Name {
		case ConfigSite:
			site = c.Content
			if c.DeviceKey != "mac:02:00:00:00:00:56" || c.Masked != 1 || c.Source != "gw" {
				t.Errorf("site config %+v", c)
			}
		case ConfigDevice:
			devices++
			if c.DeviceKey == "mac:02:00:00:00:00:23" {
				sw = c.Content
			}
		}
	}
	if devices != 7 {
		t.Errorf("%d device configs", devices)
	}
	for _, want := range []string{`[network "`, `[wifi "lab-wifi 60000000000000000000b001"]`, `"x_passphrase": "[masked]"`,
		`"group_rekey": 3600`, `[firewall policy "Allow LAN to NAS 60000000000000000000c001"]`} {
		if !strings.Contains(site, want) {
			t.Errorf("site config lacks %q", want)
		}
	}
	for _, bad := range []string{"correct-horse", `"hits"`, "last_hit"} {
		if strings.Contains(site, bad) {
			t.Errorf("site config keeps %q", bad)
		}
	}
	// Port overrides sorted by port, each its own section.
	if !strings.Contains(sw, "[settings]\n") || !strings.Contains(sw, `"snmp_location": "rack-01"`) ||
		strings.Index(sw, "[port 2]") > strings.Index(sw, "[port 5]") || !strings.Contains(sw, `"name": "nas-01"`) {
		t.Errorf("switch config:\n%s", sw)
	}
}
