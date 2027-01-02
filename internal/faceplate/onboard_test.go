package faceplate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestOnboardPorts(t *testing.T) {
	for _, prefix := range []string{"", "flom.", "ndc."} {
		slots := []Slot{{Socket: "bmc", Label: "iLO"}, {Socket: prefix + "p2", Kind: "rj45", Number: 2, Label: "2"}, {Socket: prefix + "p1", Kind: "rj45", Number: 1, Label: "1"}}
		phys := []model.Interface{{Name: "eno1", Kind: model.IfEthernet}, {Name: "eno2", Kind: model.IfEthernet}}
		for _, tc := range []struct {
			name   string
			change func([]Slot, []model.Interface)
		}{
			{"missing controller", func(s []Slot, _ []model.Interface) { s[0].Socket = "p3" }},
			{"gap", func(_ []Slot, p []model.Interface) { p[1].Name = "eno3" }},
			{"other naming", func(_ []Slot, p []model.Interface) { p[0].Name = "eth0" }},
			{"duplicate", func(s []Slot, _ []model.Interface) { s[2] = s[1] }},
			{"extra card", func(s []Slot, _ []model.Interface) { s[2].Socket = "pcie1.p1" }},
			{"explicit index", func(_ []Slot, p []model.Interface) { p[1].PortIndex = 1 }},
			{"pinned", func(s []Slot, _ []model.Interface) { s[2].Pinned = "eno2" }},
			{"already assigned", func(s []Slot, _ []model.Interface) { s[2].Interface = "eno2" }},
		} {
			ss, ports := append([]Slot(nil), slots...), append([]model.Interface(nil), phys...)
			tc.change(ss, ports)
			if assignOnboard([]Block{{Ports: ss}}, ports) || ss[1].Interface != "" {
				t.Errorf("%s %s: ambiguous bank was modified", prefix, tc.name)
			}
		}
		if !assignOnboard([]Block{{Ports: slots}}, phys) || slots[0].Interface != "" || slots[1].Interface != "eno2" || slots[2].Interface != "eno1" {
			t.Errorf("%s: wrong mapping %+v", prefix, slots)
		}
	}
}
