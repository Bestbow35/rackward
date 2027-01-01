package api

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Which blocked addresses are the user's own (decision 0211).
func TestBuildBlocked(t *testing.T) {
	dev := func(id, ip string) diff.Device {
		return diff.Device{Device: model.Device{ID: id, MgmtIP: ip}, Present: true}
	}
	st := &diff.State{Devices: []diff.Device{dev("phone", "10.0.0.71"), dev("nas", "10.0.0.9")},
		Routers: []model.RouterInfo{{Networks: []model.Network{{Role: model.RoleWAN, Address: "203.0.113.10"}}}},
		Blockers: []model.Blocker{{Source: "cs", Blocked: []model.Blocked{
			{ID: 1, Scope: model.BlockIP, Value: "10.0.0.71"}, {ID: 2, Scope: model.BlockRange, Value: "10.0.0.0/24"},
			{ID: 3, Scope: model.BlockIP, Value: "10.0.0.200"}, {ID: 4, Scope: model.BlockRange, Value: "203.0.113.0/24"},
			{ID: 5, Scope: model.BlockIP, Value: "198.51.100.1"}, {ID: 6, Scope: model.BlockCountry, Value: "XX"}}}}}
	got := buildBlocked(st, func(id string) string { return id })[0].Blocked
	for i, want := range []struct {
		own, wan bool
		devices  int
	}{{true, false, 1}, {true, false, 2}, {true, false, 0}, {true, true, 0}, {false, false, 0}, {false, false, 0}} {
		if x := got[i]; x.Own != want.own || x.WAN != want.wan || len(x.Devices) != want.devices {
			t.Errorf("%s = %+v", x.Value, x)
		}
	}
}
