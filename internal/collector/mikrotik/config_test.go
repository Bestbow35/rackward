package mikrotik

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/configs"
)

func TestConfig(t *testing.T) {
	configs.SetMaskKey(nil)
	snap, err := Parse("ros", "10.0.1.103", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Configs) != 1 {
		t.Fatalf("configs %+v", snap.Configs)
	}
	c := snap.Configs[0]
	if c.Name != ConfigName || c.DeviceKey != "self" || c.Format != "routeros" || c.Masked != 1 {
		t.Errorf("config %+v", c)
	}
	for _, want := range []string{
		"/system identity\nset name=dev-01\n",
		"/ip route\nadd disabled=false distance=1 dst-address=0.0.0.0/0 gateway=10.0.0.1 routing-table=main static=true\n",
		`add action=drop chain=input comment="drop the rest from WAN" disabled=false in-interface-list=WAN log=false log-prefix=""`,
		"/snmp community\nadd addresses=10.0.0.0/24",
		`name="[masked]"`,
	} {
		if !strings.Contains(c.Content, want) {
			t.Errorf("config lacks %q", want)
		}
	}
	for _, bad := range []string{"lab-community", "bytes=", "packets=", "10.0.0.0/24 gateway=bridge", ".id=", "running="} {
		if strings.Contains(c.Content, bad) {
			t.Errorf("config keeps %q", bad)
		}
	}
}
