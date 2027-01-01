package gear

import (
	"slices"
	"strings"
	"testing"

	files "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

// The RK900l restarts WAN numbering at 1. The 2025 Freebox calls its 10G
// LAN port 0. Neither should change where a manual Port1, Port2, ... lands.
func TestBusinessGatewaySockets(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, keys, names string }{
		{"keyyo-rk600lw", "p1 p2 p3 p4 p5 p6 s1", "LAN1 LAN2 LAN3 WAN1 WAN2 WAN3 SFP"},
		{"keyyo-rk606lw", "p1 p2 p3 p4 p5 p6 s1", "LAN1 LAN2 LAN3 WAN1 WAN2 WAN3 SFP"},
		{"keyyo-rk900l", "p1 p2 p3 p4 p5 p6 p7 p8 m1", "LAN1 LAN2 LAN3 LAN4 WAN1 WAN2 WAN3 WAN4 IPMI"},
		{"keyyo-rk507lw", "p1 p2 p3 s2 s1 p4", "LAN1 LAN2 LAN3 LAN4 WAN1 WAN2"},
		{"keyyo-rk707lw", "p1 p2 p3 s2 s1 p4", "LAN1 LAN2 LAN3 LAN4 WAN1 WAN2"},
		{"free-freebox-pro-2021", "p1 p2 p3 p4 s1 s2 s3", "Port1 Port2 Port3 Port4 LAN10G WAN10G WAN1G"},
		{"free-freebox-pro-2025", "p1 p2 p3 p4 s1 s2", "Port1 Port2 Port3 Port4 Fibre Port0"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			r.Overrides = override{&faceplate.Override{Model: tc.id}}
			keys := strings.Fields(tc.keys)
			check := func(ifaces []model.Interface, want []string) {
				t.Helper()
				fp := r.Resolve(t.Context(), faceplate.Device{ID: "router"}, ifaces, false)
				if fp.Gear != tc.id || len(fp.Extra) != 0 {
					t.Fatalf("gear %q, extra %v", fp.Gear, fp.Extra)
				}
				got := map[string]string{}
				for _, b := range fp.Groups {
					for _, s := range b.Ports {
						got[s.Socket] = s.Interface
					}
				}
				for i, k := range keys {
					if got[k] != want[i] {
						t.Errorf("%s: got %q, want %q", k, got[k], want[i])
					}
				}
			}
			manual := ports(1, len(keys), "Port%d")
			check(live(manual...), manual)
			// Named ports must still match when reported in the opposite order.
			names := strings.Fields(tc.names)
			reverse := slices.Clone(names)
			slices.Reverse(reverse)
			check(reported(reverse), names)
		})
	}
}
