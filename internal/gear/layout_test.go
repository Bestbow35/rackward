package gear

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"testing"

	files "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

type override struct{ o *faceplate.Override }

func (s override) FaceplateOverride(context.Context, string) (*faceplate.Override, error) {
	return s.o, nil
}

func live(names ...string) []model.Interface {
	out := []model.Interface{}
	for i, n := range names {
		out = append(out, model.Interface{Name: n, Kind: model.IfRJ45, PortIndex: i + 1})
	}
	return out
}

func ports(from, to int, pattern string) []string {
	out := []string{}
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf(pattern, i))
	}
	return out
}

// TestLivePortsLandInTheirSockets runs gear layouts through the resolver: a
// live port must sit where that port is printed.
func TestLivePortsLandInTheirSockets(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, vendor, model string
		choose              string
		live                []string
		want                []string // live port per network socket, left to right and top to bottom of each block
		approximate         bool
	}{
		{name: "gateway", vendor: "Ubiquiti", model: "UDM-Pro", live: ports(1, 11, "Port %d"), want: ports(1, 11, "Port %d")},
		{name: "right to left", vendor: "Ubiquiti", model: "UniFi Cloud Gateway Max", live: ports(1, 5, "Port %d"), want: []string{"Port 5", "Port 4", "Port 3", "Port 2", "Port 1"}},
		{name: "names from the catalog", vendor: "MikroTik", model: "CRS326-24G-2S+RM", live: append(ports(1, 24, "ether%d"), "sfp-sfpplus1", "sfp-sfpplus2"), want: append(ports(1, 24, "ether%d"), "sfp-sfpplus1", "sfp-sfpplus2")},
		{name: "a computer is a guess", vendor: "Minisforum", model: "MS-01", live: []string{"enp2s0f0np0", "enp2s0f1np1", "enp87s0", "enp90s0"}, want: []string{"enp87s0", "enp90s0", "enp2s0f0np0", "enp2s0f1np1"}, approximate: true},
		{name: "a server's card", vendor: "Dell", model: "PowerEdge R730", live: ports(1, 4, "eno%d"), want: append([]string{""}, ports(1, 4, "eno%d")...), approximate: true},
		{name: "a router with named ports", vendor: "GL.iNet", model: "GL-MT6000", live: append([]string{"eth1"}, ports(1, 5, "lan%d")...), want: append([]string{"eth1"}, ports(1, 5, "lan%d")...)},
		{name: "chosen by hand", vendor: "", model: "", choose: "tp-link-tl-sg108e", live: ports(1, 8, "Port%d"), want: ports(1, 8, "Port%d")},
	} {
		t.Run(c.name, func(t *testing.T) {
			r.Overrides = nil
			if c.choose != "" {
				r.Overrides = override{&faceplate.Override{Model: c.choose}}
			}
			fp := r.Resolve(context.Background(), faceplate.Device{ID: "d1", Vendor: c.vendor, Model: c.model}, live(c.live...), false)
			got := []string{}
			for _, b := range fp.Groups {
				for _, s := range b.Ports {
					if b.Type != faceplate.Console {
						got = append(got, s.Interface)
					}
				}
			}
			if fp.Source != faceplate.SourceGear || fp.Approximate != c.approximate || len(fp.Extra) > 0 {
				t.Errorf("source %q approximate %v extra %v", fp.Source, fp.Approximate, fp.Extra)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("sockets\n  got  %v\n  want %v", got, c.want)
			}
		})
	}
}

// TestBlocksOfPorts: the small gaps are after as many columns on the faceplate
// as in a rack.
func TestBlocksOfPorts(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"mikrotik-crs326-24g-2s-rm": 4, "ubiquiti-usw-pro-max-16-poe": 8} {
		r.Overrides = override{&faceplate.Override{Model: id}}
		got := 0
		for _, b := range r.Resolve(context.Background(), faceplate.Device{ID: "d1"}, nil, false).Groups {
			got = max(got, b.ClusterCols)
		}
		if got != want {
			t.Errorf("%s: a gap after every %d columns, want %d", id, got, want)
		}
	}
}

// TestChosenModelGoesFirst: another model than the reported one, chosen by the
// user, isn't drawn with the reported one's hint file; the same one still is.
func TestChosenModelGoesFirst(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	alone := "" // a model with network ports that the port catalog doesn't have
	for id, g := range l.Gear {
		if g.NetBox == "" && l.ByID(id, nil) != nil {
			alone = id
		}
	}
	if alone == "" {
		t.Fatal("no such model in the library")
	}
	for _, c := range []struct{ name, vendor, model, choose, source, gear string }{
		{"nothing chosen", "MikroTik", "CRS317-1G-16S+", "", faceplate.SourceHint, ""},
		{"another gear model", "MikroTik", "CRS317-1G-16S+", "mikrotik-crs326-24g-2s-rm", faceplate.SourceGear, "mikrotik-crs326-24g-2s-rm"},
		{"another catalog type", "MikroTik", "CRS317-1G-16S+", "mikrotik-crs326-24g-2s-plus-rm", faceplate.SourceGear, "mikrotik-crs326-24g-2s-rm"},
		{"one without a catalog type", "MikroTik", "CRS317-1G-16S+", alone, faceplate.SourceGear, alone},
		{"the reported one", "Ubiquiti", "USW-Flex-Mini", "ubiquiti-usw-flex-mini", faceplate.SourceHint, "ubiquiti-usw-flex-mini"},
		{"a slug that is gone", "MikroTik", "CRS317-1G-16S+", "no-such-model", faceplate.SourceHint, ""},
	} {
		r.Overrides = nil
		if c.choose != "" {
			r.Overrides = override{&faceplate.Override{Model: c.choose}}
		}
		fp := r.Resolve(context.Background(), faceplate.Device{ID: "d1", Vendor: c.vendor, Model: c.model}, nil, false)
		if fp.Source != c.source || fp.Gear != c.gear {
			t.Errorf("%s: source %q gear %q, want %q %q", c.name, fp.Source, fp.Gear, c.source, c.gear)
		}
	}
}

// A cable drawn in a rack is saved with the library's key, one on a live port
// with the port's name: the faceplate says which is which. Every model, with
// its usual parts and with a card in every slot, must name the same sockets on
// both, in the same places.
func TestFaceplateNamesTheRacksSockets(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for id, g := range l.Gear {
		full := map[string]string{}
		for _, s := range g.Slots {
			if s.Type == "pcie" {
				full[s.ID] = "intel-x520-da2"
			}
		}
		for _, parts := range []map[string]string{nil, full} {
			want := map[string]string{} // key → label
			for _, p := range l.Place(g, parts).All() {
				if _, ok := layoutType(Group{Type: p.Type, Role: p.Role}); ok {
					want[p.Key] = p.Label
				}
			}
			got := map[string]faceplate.Slot{}
			if p := l.ByID(id, parts); p != nil {
				r.Overrides = override{&faceplate.Override{Model: id, Parts: parts}}
				for _, b := range r.Resolve(context.Background(), faceplate.Device{ID: "d1"}, nil, true).Groups {
					for _, s := range b.Ports {
						if _, twice := got[s.Socket]; twice || s.Socket == "" {
							t.Errorf("%s: socket %q", id, s.Socket)
						}
						got[s.Socket] = s
					}
				}
			}
			for k, label := range want {
				if x, ok := got[k]; !ok || x.Label != label && strconv.Itoa(x.Number) != label {
					t.Errorf("%s: %s is %q in a rack, %q on the faceplate", id, k, label, x.Label)
				}
				delete(got, k)
			}
			if len(got) > 0 {
				t.Errorf("%s: only on the faceplate: %v", id, got)
			}
		}
	}
}

// The words for a socket: one of each kind (decision 0119).
func TestSocketText(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	card := map[string]string{"pcie1": "intel-x520-da2"}
	for _, c := range []struct {
		id    string
		parts map[string]string
		key   string
		want  string
	}{
		{"mikrotik-crs326-24g-2s-rm", nil, "p7", "Port 7"},
		{"ubiquiti-udm-pro", nil, "p9", "Port 9 (WAN)"},
		{"dell-r730", nil, "bmc", "iDRAC"},
		{"dell-r730", card, "pcie1.s1", "PCIe slot 1: Port 1"},
		{"dell-r730", nil, "pcie1.s1", ""}, // no card in it
		{"tripp-lite-rs-1215-ra", nil, "o3", "Outlet 3"},
		{"mikrotik-crs326-24g-2s-rm", nil, "p99", ""},
		{"no-such-model", nil, "p1", ""},
	} {
		if got := l.SocketText(c.id, c.parts, c.key); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.id, c.key, got, c.want)
		}
	}
}
