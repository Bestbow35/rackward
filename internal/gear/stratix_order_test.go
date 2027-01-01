package gear

import (
	"slices"
	"testing"

	files "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

// Adding a module restarts the printed numbers at 1 on Gi2, but the
// chassis sockets must still take the same manual cables (Port1..Port10).
func TestStratixPortOrder(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"rockwell-automation-1783-mms10", "rockwell-automation-1783-mms10ar"} {
		for _, tc := range []struct {
			part        string
			copper, sfp int
		}{
			{"bare", 0, 0}, {"mmx8t", 8, 0}, {"mmx8e", 8, 0}, {"mmx8s", 0, 8},
			{"mmx6t2s", 6, 2}, {"mmx16t", 16, 0}, {"mmx14t2s", 14, 2},
		} {
			t.Run(id+"/"+tc.part, func(t *testing.T) {
				o := &faceplate.Override{Model: id}
				if tc.part != "bare" {
					o.Parts = map[string]string{"exp": "rockwell-1783-" + tc.part}
				}
				r.Overrides = override{o}
				keys := slices.Concat([]string{"s1", "s2"}, ports(1, 8, "p%d"),
					ports(1, tc.copper, "exp.p%d"), ports(1, tc.sfp, "exp.s%d"))
				labels := slices.Concat(ports(1, 10, "%d"), ports(1, len(keys)-10, "%d"))
				manualNames := ports(1, len(keys), "Port%d")
				manual := live(manualNames...)
				p := l.ByID(id, o.Parts)
				if p == nil || len(p.Kinds) != len(keys) {
					t.Fatalf("want %d manual interfaces", len(keys))
				}
				for i, key := range keys {
					want := model.IfRJ45
					if i < 2 || i >= 10+tc.copper {
						want = model.IfSFP
					}
					if p.Kinds[i] != want {
						t.Errorf("%s (%s): got %s, want %s", manual[i].Name, key, p.Kinds[i], want)
					}
					manual[i].Kind = p.Kinds[i]
				}
				check := func(ifaces []model.Interface, names []string, match string) {
					t.Helper()
					fp := r.Resolve(t.Context(), faceplate.Device{ID: "d"}, ifaces, false)
					if fp.Gear != id || len(fp.Extra) != 0 {
						t.Fatalf("gear %q, extra %v", fp.Gear, fp.Extra)
					}
					byKey := make(map[string]faceplate.Slot)
					for _, b := range fp.Groups {
						for _, s := range b.Ports {
							byKey[s.Socket] = s
						}
					}
					for i, key := range keys {
						s := byKey[key]
						if s.Label != labels[i] || s.Interface != names[i] || s.MatchedBy != match {
							t.Errorf("%s: label %q, interface %q by %q, want %q and %q by %q",
								key, s.Label, s.Interface, s.MatchedBy, labels[i], names[i], match)
						}
					}
				}
				check(manual, manualNames, "port_index")
				// Collected interfaces still use Gi1/Gi2 names even when indices disagree.
				names := slices.Concat(ports(1, 10, "Gi1/%d"), ports(1, len(keys)-10, "Gi2/%d"))
				reversed := slices.Clone(names)
				slices.Reverse(reversed)
				check(reported(reversed), names, "name")
			})
		}
	}
}
