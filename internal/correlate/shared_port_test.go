package correlate

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Several devices on one port that cables added by hand join: one of them is plugged
// in there, and no hidden switch. Which one isn't said, so no link either.
func TestSharedPort(t *testing.T) {
	// hub, reader, pc and tv have the MACs 0x41 to 0x44.
	cable := func(a, b string) model.Link {
		return model.Link{A: model.Endpoint{DeviceID: "dev_" + a}, B: model.Endpoint{DeviceID: "dev_" + b}, Source: model.LinkManual}
	}
	for _, tc := range []struct {
		name        string
		macs        []string
		cables      []model.Link
		want        []string // the devices of the shared port
		links       []string // besides those by hand
		suggestions int
	}{
		{"joined", []string{mac(0x41), mac(0x42)}, []model.Link{cable("reader", "hub")}, []string{"hub", "reader"}, nil, 0},
		{"joined in a chain", []string{mac(0x41), mac(0x42), mac(0x43)}, []model.Link{cable("reader", "pc"), cable("hub", "reader")}, []string{"hub", "pc", "reader"}, nil, 0},
		{"no cable", []string{mac(0x41), mac(0x42)}, nil, nil, nil, 1},
		{"one isn't joined", []string{mac(0x41), mac(0x42), mac(0x43)}, []model.Link{cable("reader", "hub")}, nil, nil, 1},
		{"two pairs", []string{mac(0x41), mac(0x42), mac(0x43), mac(0x44)}, []model.Link{cable("reader", "hub"), cable("pc", "tv")}, nil, nil, 1},
		{"joined by way of one that isn't there", []string{mac(0x41), mac(0x42)}, []model.Link{cable("reader", "pc"), cable("pc", "hub")}, nil, nil, 1},
		{"an unknown MAC", []string{mac(0x41), mac(0x42), mac(0x7001)}, []model.Link{cable("reader", "hub")}, nil, nil, 1},
		{"only one of them", []string{mac(0x41)}, []model.Link{cable("reader", "hub")}, nil, []string{"sw-core:Port5-hub:? fdb 50"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			man := manualSet(nil, nil, tc.cables...)
			for _, n := range []string{"hub", "reader", "pc", "tv"} {
				man.CorrelateIDs["dev_"+n] = "ctl/" + n
			}
			r := CorrelateWith([]*collector.Snapshot{core("Port5").fdb("s", "Port5", tc.macs...).s, clients("hub", "reader", "pc", "tv").s}, man)
			var got []string
			for _, p := range r.SharedPorts {
				if p.Port != (model.Endpoint{DeviceID: "sw/s", Interface: "Port5"}) || p.Evidence == "" {
					t.Errorf("shared port %+v", p)
				}
				got = append(got, r.Device(p.DeviceID).Name)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("shared by %q, want %q", got, tc.want)
			}
			links := slices.DeleteFunc(slices.Clone(r.Links), func(l model.Link) bool { return l.Source == model.LinkManual })
			if l := linkStr(&Result{Devices: r.Devices, Links: links}); !slices.Equal(l, tc.links) {
				t.Errorf("links %q, want %q", l, tc.links)
			}
			if len(r.Suggestions) != tc.suggestions {
				t.Errorf("suggestions %+v, want %d", r.Suggestions, tc.suggestions)
			}
		})
	}

	// A switch, or a port whose cable was added by hand: nothing to say.
	man := manualSet(nil, nil, cable("reader", "hub"), model.Link{A: model.Endpoint{DeviceID: "dev_sw", Interface: "Port5"}, B: model.Endpoint{DeviceID: "dev_hub"}, Source: model.LinkManual})
	man.CorrelateIDs["dev_sw"], man.CorrelateIDs["dev_hub"], man.CorrelateIDs["dev_reader"] = "sw/s", "ctl/hub", "ctl/reader"
	r := CorrelateWith([]*collector.Snapshot{core("Port5").fdb("s", "Port5", mac(0x41), mac(0x42)).s, clients("hub", "reader").s}, man)
	if len(r.SharedPorts) != 0 {
		t.Errorf("port cabled by hand: %+v", r.SharedPorts)
	}
	man = manualSet(nil, nil, cable("sw2", "hub"))
	man.CorrelateIDs["dev_sw2"], man.CorrelateIDs["dev_hub"] = "two/s2", "ctl/hub"
	two := snap("two", "swos").dev(model.Device{Key: "s2", Name: "sw-two", MACs: []string{mac(9)}})
	r = CorrelateWith([]*collector.Snapshot{core("Port5").fdb("s", "Port5", mac(0x41), mac(9)).s, two.s, clients("hub").s}, man)
	if len(r.SharedPorts) != 0 {
		t.Errorf("a switch behind the port: %+v", r.SharedPorts)
	}
}
