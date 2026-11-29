package api

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

// A host seen only as bond0 still has its cables: one per switch port.
func TestLogicalLink(t *testing.T) {
	ix := &index{ifaces: map[string]*model.Interface{
		"sw/Port1": {Name: "Port1", Kind: model.IfSFPPlus}, "sw/LAG1": {Name: "LAG1", Kind: model.IfBond},
		"host/bond0": {Name: "bond0", Kind: model.IfBond}, "host/eno1": {Name: "eno1", Kind: model.IfRJ45},
	}}
	at := func(d, i string) model.Endpoint { return model.Endpoint{DeviceID: d, Interface: i} }
	for _, c := range []struct {
		name    string
		a, b    model.Endpoint
		logical bool
	}{
		{"member port to the host's bond", at("sw", "Port1"), at("host", "bond0"), false},
		{"bond to bond", at("sw", "LAG1"), at("host", "bond0"), true},
		{"bond to an unknown port", at("sw", "LAG1"), at("host", ""), true},
		{"port to port", at("sw", "Port1"), at("host", "eno1"), false},
		{"port to an unknown port", at("sw", "Port1"), at("host", ""), false},
	} {
		if got := logicalLink(ix, c.a, c.b); got != c.logical {
			t.Errorf("%s: logical = %v", c.name, got)
		}
	}
}

func TestCableEnd(t *testing.T) {
	ix := &index{ifaces: map[string]*model.Interface{"host/bond0": {Name: "bond0", Kind: model.IfBond},
		"sw/Port1": {Name: "Port1", Kind: model.IfSFPPlus}}}
	if got := cableEnd(ix, "host", End{DeviceID: "host", Interface: "bond0", Label: "bond0"}); got != (LabelEnd{DeviceID: "host", Device: "host"}) {
		t.Errorf("bond end %+v", got)
	}
	if got := cableEnd(ix, "sw", End{DeviceID: "sw", Interface: "Port1", Label: "Port 1"}); got.Iface != "Port1" || got.Port != "Port 1" {
		t.Errorf("port end %+v", got)
	}
}
