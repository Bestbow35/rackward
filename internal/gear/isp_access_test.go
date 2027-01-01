package gear

import (
	"strings"
	"testing"

	files "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate"
)

// The ISP panels have their own IDs. Neither the reported model nor a saved
// NetBox choice should silently move an existing cable to a different socket.
func TestMikroTikAccessPanelsAreOptIn(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ model, slug string }{
		{"RB3011UiAS-RM", "mikrotik-rb3011uias-rm"},
		{"CCR1009-7G-1C-PC", "mikrotik-ccr1009-7g-1c-pc"},
	} {
		d := faceplate.Device{ID: "edge", Vendor: "MikroTik", Model: c.model}
		for _, choice := range []string{"", c.slug} {
			r.Overrides = nil
			if choice != "" {
				r.Overrides = override{&faceplate.Override{Model: choice}}
			}
			fp := r.Resolve(t.Context(), d, nil, false)
			if fp.Gear != "" || fp.Match == nil || fp.Match.Type == nil || fp.Match.Type.Slug != c.slug {
				t.Errorf("%s choice %q: expected NetBox %s, got gear %q and match %v", c.model, choice, c.slug, fp.Gear, fp.Match)
			}
		}
	}
}

// Exercise each alternative of a combo port separately. The other opening
// stays empty, and the reported interface count must not grow by one.
func TestISPAccessPortNames(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id             string
		names, sockets []string
	}{
		{"mikrotik-rb3011uias-rm-lcd", append(ports(1, 10, "ether%d"), "sfp1"), append(ports(1, 10, "p%d"), "s1")},
		{"mikrotik-ccr1009-7g-1c-pc-combo", append(ports(1, 7, "ether%d"), "combo1"), append(ports(1, 7, "p%d"), "s1")},
		{"mikrotik-ccr1009-7g-1c-pc-combo", append(ports(1, 7, "ether%d"), "combo1-rj45"), ports(1, 8, "p%d")},
		{"ielo-converter-1g", []string{"SFP", "RJ45"}, []string{"s1", "p1"}},
		{"rad-etx-102-100fx-4utp", ports(1, 6, "Port%d"), strings.Fields("s1 p2 p3 p4 p5 p6")},
		{"rad-etx-2i-10g-2sfpp-4sfp", strings.Fields("1/1 1/2 3/1 3/2 3/3 3/4 MNG-ETH"), append(ports(1, 6, "s%d"), "m1")},
		{"rad-etx-2i-10g-b-4sfpp-8sfp", append(ports(1, 12, "Port%d"), "MNG-ETH"), append(ports(1, 12, "s%d"), "m1")},
		{"oneaccess-one700-2p-av2-5t-a", strings.Fields("1/0 0/3 0/2 0/1 0/0"), strings.Fields("p5 p4 p3 p2 p1")},
		{"oneaccess-one700-2p-av2-5t-a", strings.Fields("0/0 0/1 0/2 0/3 SFP"), strings.Fields("p1 p2 p3 p4 s1")},
	} {
		t.Run(c.id, func(t *testing.T) {
			if p := l.ByID(c.id, nil); p == nil || len(p.Kinds) != len(c.names) {
				t.Fatalf("expected %d logical ports", len(c.names))
			}
			r.Overrides = override{&faceplate.Override{Model: c.id}}
			fp := r.Resolve(t.Context(), faceplate.Device{ID: "edge"}, live(c.names...), false)
			got := map[string]string{}
			for _, b := range fp.Groups {
				for _, s := range b.Ports {
					if s.Interface != "" {
						got[s.Socket] = s.Interface
					}
				}
			}
			if fp.Gear != c.id || len(fp.Extra) > 0 || len(got) != len(c.names) {
				t.Fatalf("gear %q, mappings %v, extra %v", fp.Gear, got, fp.Extra)
			}
			for i, key := range c.sockets {
				if got[key] != c.names[i] {
					t.Errorf("%s: got %q, want %q", key, got[key], c.names[i])
				}
			}
		})
	}
}
