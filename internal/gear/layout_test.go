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

// A cable saved on the rack socket must land on the same interface, whether
// a collector supplies its name or the device was added by hand.
func TestDetailedChassisSockets(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id          string
		device      faceplate.Device
		names, keys []string // reported interfaces in device order, sockets in drawing order
	}{
		{"netgear-jgs516pe", faceplate.Device{Vendor: "Ubiquiti", ModelCode: "USL16LP"}, ports(1, 16, "Port %d"), ports(1, 16, "p%d")},
		{"free-freebox-pop", faceplate.Device{Model: "FBXGW8-R1"}, ports(1, 3, "Port%d"), ports(1, 3, "p%d")},
		{"synology-ds918-plus", faceplate.Device{Vendor: "Synology", Model: "DS918+"}, []string{"eth0", "eth1"}, []string{"p1", "p2"}},
		{"hpe-dl360p-gen8", faceplate.Device{Vendor: "HPE", Model: "ProLiant DL360p Gen8"}, ports(1, 4, "eno%d"), []string{"p4", "p3", "p2", "p1", "bmc"}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			d := tc.device
			d.ID = "d1"
			r.Overrides = override{&faceplate.Override{Model: tc.id}}
			sockets := ports(1, len(tc.names), "p%d")
			if slices.Contains(tc.keys, "bmc") {
				sockets = append(sockets, "bmc")
			}
			check := func(ifaces []model.Interface, names []string) {
				t.Helper()
				fp := r.Resolve(t.Context(), d, ifaces, false)
				if fp.Source != faceplate.SourceGear || fp.Gear != tc.id || len(fp.Extra) > 0 {
					t.Fatalf("source %q, gear %q, extra %v", fp.Source, fp.Gear, fp.Extra)
				}
				var keys []string
				got := map[string]string{}
				for _, b := range fp.Groups {
					for _, s := range b.Ports {
						if b.Type != faceplate.Console {
							keys = append(keys, s.Socket)
							got[s.Socket] = s.Interface
						}
					}
				}
				if !slices.Equal(keys, tc.keys) {
					t.Errorf("socket order %v, want %v", keys, tc.keys)
				}
				for i, key := range sockets {
					var want string // the host does not report its separate iLO
					if i < len(names) {
						want = names[i]
					}
					if got[key] != want {
						t.Errorf("%s: got %q, want %q", key, got[key], want)
					}
				}
			}
			manual := ports(1, len(tc.keys), "Port%d")
			check(live(manual...), manual)
			reverse := slices.Clone(tc.names)
			slices.Reverse(reverse) // names take precedence over a stale port index
			check(reported(reverse), tc.names)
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
		{"reported switch", "Ubiquiti", "USL16LP", "", faceplate.SourceHint, "ubiquiti-usw-lite-16-poe"},
		{"switch by name", "NETGEAR", "JGS516PE", "", faceplate.SourceGear, "netgear-jgs516pe"},
		{"router by reference", "Free", "FBXGW8-R1", "", faceplate.SourceGear, "free-freebox-pop"},
		{"NAS by model", "Synology", "DS918+", "", faceplate.SourceGear, "synology-ds918-plus"},
		{"eight small bays", "HPE", "ProLiant DL360p Gen8 (8 SFF)", "", faceplate.SourceGear, "hpe-dl360p-gen8"},
		{"unspecified drive cage", "HPE", "ProLiant DL360p Gen8", "", faceplate.SourceCatalog, ""},
		{"old catalog choice", "HPE", "ProLiant DL360p Gen8", "hpe-proliant-dl360p-gen8", faceplate.SourceCatalog, ""},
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

// The physical layout must preserve cable endpoints even when the controller
// reports interfaces out of order. Only gear models have permanent socket IDs.
func TestUniFiFronts(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	const (
		rack = "silver screen right"
		desk = "white desk center"
	)
	for _, c := range []struct {
		code, look    string
		copper, fiber int
		sockets       bool
	}{
		{"UDMPRO", rack, 9, 2, true},                     // UDM-Pro
		{"UDMPROSE", rack, 9, 2, true},                   // UDM-SE
		{"UDMPROMAX", rack, 9, 2, true},                  // UDM-Pro-Max
		{"UDMEA4C", rack, 10, 4, true},                   // UDM-Beast
		{"UXGPRO", rack, 2, 2, false},                    // UXG-Pro
		{"UXGENT", rack, 2, 4, true},                     // UXG-Enterprise
		{"UDMENT", rack, 2, 4, false},                    // EFG
		{"UGW4", "silver right", 4, 2, false},            // USG-PRO-4
		{"UCGF", desk, 5, 2, true},                       // UCG-Fiber
		{"UCGMAX", desk, 5, 0, true},                     // UCG-Max
		{"UDRULT", desk, 5, 0, true},                     // UCG-Ultra
		{"UCGA6AD", "graphite desk center", 5, 1, true},  // UCG-Industrial
		{"UXGA6AA", desk, 5, 2, true},                    // UXG-Fiber
		{"UXGB", desk, 5, 0, false},                      // UXG-Max
		{"UXG", desk, 2, 0, false},                       // UXG-Lite
		{"UEX", desk, 2, 0, false},                       // UX
		{"UX7", desk, 2, 0, false},                       // UX7
		{"UDM", desk, 5, 0, false},                       // UDM
		{"UDR", desk, 5, 0, true},                        // UDR
		{"UDR7", desk, 4, 1, true},                       // UDR7
		{"UDR5G", desk, 4, 1, true},                      // UDR-5G-Max
		{"USL8A", rack, 0, 8, true},                      // USW-Aggregation
		{"USLP24P", rack, 24, 2, true},                   // USW-Pro-24-PoE
		{"USPM16P", "silver screen center", 16, 2, true}, // USW-Pro-Max-16-PoE
	} {
		t.Run(c.code, func(t *testing.T) {
			ifs := live(ports(1, c.copper+c.fiber, "Port %d")...)
			for i := c.copper; i < len(ifs); i++ {
				ifs[i].Kind = model.IfSFPPlus
				if c.code == "UGW4" {
					ifs[i].Kind = model.IfSFP
				}
				if c.fiber == 4 && i >= c.copper+2 {
					ifs[i].Kind = model.IfSFP28
				}
			}
			want := slices.Clone(ifs)
			slices.Reverse(ifs)
			fp := r.Resolve(t.Context(), faceplate.Device{Vendor: "Ubiquiti", ModelCode: c.code}, ifs, false)
			if fp.Look != c.look {
				t.Errorf("look = %q, want %q", fp.Look, c.look)
			}
			count := 0
			for _, g := range fp.Groups {
				for _, s := range g.Ports {
					count++
					if count > len(want) {
						t.Fatalf("more than %d sockets", len(want))
					}
					n := count
					if c.code == "UCGMAX" {
						n = len(ifs) + 1 - count
					}
					if s.Number != n || s.Index != n || s.Interface != fmt.Sprintf("Port %d", n) {
						t.Errorf("position %d: %+v, want port %d", count, s, n)
					}
					if c.sockets {
						key := "p" + strconv.Itoa(n)
						if n > c.copper {
							key = "s" + strconv.Itoa(n-c.copper)
						}
						if s.Socket != key {
							t.Errorf("port %d: socket %q, want %q", n, s.Socket, key)
						}
					}
					switch c.code {
					case "UDMPRO", "UDMPROSE", "UDMPROMAX":
						// RJ45 WAN port 9 sits beside the lower SFP+ cage.
						if n >= 9 && (g.Rows != 2 || s.Row != n%2) {
							t.Errorf("port %d: row %d of %d, want row %d of 2", n, s.Row, g.Rows, n%2)
						}
					case "UXGPRO", "UXGENT", "UDMENT", "UDMEA4C":
						if s.Kind != string(want[n-1].Kind) {
							t.Errorf("port %d: type %s, want %s", n, s.Kind, want[n-1].Kind)
						}
						if g.Rows != 2 || s.Row != (n-1)%2 {
							t.Errorf("port %d: expected paired rows", n)
						}
					case "UDM", "UDR", "UDR7", "UDR5G":
						if g.Cols != 1 || (count > 1 && s.Row == 0 && !g.Break) {
							t.Errorf("port %d: expected a single vertical column", n)
						}
					}
				}
			}
			if count != len(ifs) || len(fp.Extra) != 0 {
				t.Errorf("got %d slots for %d ports, extra %v", count, len(ifs), fp.Extra)
			}
		})
	}
}

// The controller lists copper port 0 first on the XG. Neither the serial
// console nor the extra row on a Dream Wall should shift a cable by one.
func TestUniFiPortOrder(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	// The catalog's USG and UGW8 aren't the USG-3P, Pro 4 or XG-8.
	for _, code := range []string{"USG", "UGWHD4", "UGW8"} {
		n := 4
		if code == "UGW8" {
			n = 8
		}
		ifs := live(ports(1, n, "Port %d")...)
		slices.Reverse(ifs)
		fp := r.Resolve(t.Context(), faceplate.Device{Vendor: "Ubiquiti", ModelCode: code}, ifs, false)
		if fp.Gear != "" {
			t.Errorf("%s matched %s", code, fp.Gear)
		}
		if code == "UGW8" {
			if fp.Source != faceplate.SourceGeneric || fp.Match == nil || fp.Match.SKU != code || len(fp.Extra) != 0 || fp.Layout.PortCount() != n {
				t.Error("UGW8 should keep all eight reported ports without assuming a Pro 4 or XG-8 layout")
			}
		} else if fp.Source != faceplate.SourceCatalog || fp.Look != "white desk center" || !slices.Equal(fp.Extra, []string{"Port 4"}) {
			t.Errorf("%s: expected the USG catalog panel plus port 4, got %s, look %q, extra %v", code, fp.Source, fp.Look, fp.Extra)
		}
	}
	for _, c := range []struct {
		code, sku, look string
		sockets         []string // in controller order, starting at port_index 1
	}{
		{"UGW3", "USG-3P", "white desk center", []string{"p1", "p2", "p3"}},
		{"UGWXG", "USG-XG-8", "silver screen right", []string{"p1", "s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8"}},
		{"UDW", "UDW", "white desk right", append(ports(1, 16, "p%d"), "s1", "p17", "p18", "s2")},
	} {
		t.Run(c.sku, func(t *testing.T) {
			names := ports(1, len(c.sockets), "Port %d")
			ifs := live(names...)
			for i, key := range c.sockets {
				if key[0] == 's' {
					ifs[i].Kind = model.IfSFPPlus
				}
			}
			slices.Reverse(ifs)
			fp := r.Resolve(t.Context(), faceplate.Device{Vendor: "Ubiquiti", ModelCode: c.code}, ifs, false)
			if fp.Source != faceplate.SourceGear || fp.Look != c.look || len(fp.Extra) != 0 {
				t.Fatalf("got %s, look %q, extra %v", fp.Source, fp.Look, fp.Extra)
			}
			var slots []faceplate.Slot
			for _, g := range fp.Groups {
				if g.Break != (c.code == "UDW" && len(slots) == 17) {
					t.Errorf("unexpected line break setting after %d sockets", len(slots))
				}
				slots = append(slots, g.Ports...)
			}
			if c.code != "UDW" {
				if len(slots) == 0 || slots[0].Socket != "c1" || slots[0].Index != 0 || slots[0].Interface != "" {
					t.Fatal("expected an unbound serial console before the data ports")
				}
				slots = slots[1:]
			}
			if len(slots) != len(c.sockets) {
				t.Fatalf("got %d ports, want %d", len(slots), len(c.sockets))
			}
			for i, s := range slots {
				idx, label, row := i, strconv.Itoa(i+1), 0
				switch c.code {
				case "UGW3":
					label = []string{"WAN1", "LAN1", "WAN2/LAN2"}[i]
				case "UGWXG":
					idx = (i + 1) % len(slots)
					label = strconv.Itoa(idx)
					row = i % 2
					if idx == 0 {
						row = 1
					}
				}
				if s.Index != idx+1 || s.Label != label || s.Row != row || s.Socket != c.sockets[idx] || s.Interface != names[idx] {
					t.Errorf("socket %d: %+v, want %q at row %d on %s (%s)", i, s, label, row, c.sockets[idx], names[idx])
				}
			}
		})
	}
}

func TestGearRejectsUnknownLook(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	g := *l.Get("ubiquiti-uxg-enterprise")
	g.Look = "silver unknown"
	if l.Check(&g) == nil {
		t.Error("accepted an unknown look on a gear model")
	}
}

// A speed legend (2.5G, 10G) must not put that jack ahead of LAN 1.
// With no media hints a manual device numbers copper first, then cages.
func TestGatewaySockets(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id            string
		copper, cages int
	}{
		{"orange-livebox-5", 4, 0}, {"orange-livebox-6-fr", 5, 0}, {"orange-livebox-7-fr", 5, 0}, {"orange-livebox-s", 4, 0},
		{"free-freebox-ultra", 4, 2}, {"free-freebox-delta", 4, 1}, {"free-freebox-revolution", 4, 1},
		{"sfr-box-7-fibre", 4, 0}, {"sfr-box-8-fibre", 4, 0}, {"sfr-box-8x", 4, 1}, {"sfr-box-10-plus", 4, 0},
		{"bouygues-f5688b", 5, 1}, {"bouygues-f5696b", 3, 0},
	} {
		t.Run(tc.id, func(t *testing.T) {
			r.Overrides = override{&faceplate.Override{Model: tc.id}}
			keys := append(ports(1, tc.copper, "p%d"), ports(1, tc.cages, "s%d")...)
			for _, pattern := range []string{"Port%d", "Port %d", "LAN%d", "eth%d"} {
				names := ports(1, len(keys), pattern)
				fp := r.Resolve(t.Context(), faceplate.Device{ID: "router"}, live(names...), false)
				if fp.Gear != tc.id || len(fp.Extra) > 0 {
					t.Fatalf("gear %s, extra %v", fp.Gear, fp.Extra)
				}
				got := map[string]string{}
				for _, b := range fp.Groups {
					for _, s := range b.Ports {
						got[s.Socket] = s.Interface
					}
				}
				for i, k := range keys {
					if got[k] != names[i] {
						t.Errorf("%s expects %s, got %v", k, names[i], got)
						break
					}
				}
			}
		})
	}
}

// NetBox counts two telephone jacks ahead of the fast LAN. A previously saved
// NetBox slug must keep that order even after installing the French models.
func TestLiveboxCatalogCompatibility(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	for version, fast := range map[string]string{"6": "LAN 2.5G", "7": "10G"} {
		id := "orange-livebox-" + version
		r.Overrides = override{&faceplate.Override{Model: id}}
		inputs := live(ports(1, 7, "Port%d")...)
		for i := range inputs {
			inputs[i].Source = model.SourceManual
		}
		d := faceplate.Device{ID: "router", Vendor: "Orange", Model: "Livebox " + version}
		legacy := r.Resolve(t.Context(), d, inputs, false)
		if legacy.Gear != "" || len(legacy.Extra) != 0 {
			t.Fatalf("%s unexpectedly remapped to %q, extra %v", id, legacy.Gear, legacy.Extra)
		}
		r.Overrides = override{&faceplate.Override{Model: id + "-fr"}}
		mapped := r.Resolve(t.Context(), d, live("1", "2", "3", "4", "Tel.1", "Tel.2", fast), false)
		if !slices.Equal(mapped.Extra, []string{"Tel.1", "Tel.2"}) {
			t.Errorf("%s unexpected extras %v", id, mapped.Extra)
		}
		for _, b := range mapped.Groups {
			for _, s := range b.Ports {
				if s.Socket == "p5" && s.Interface != fast {
					t.Errorf("%s p5 mapped to %q", id, s.Interface)
				}
			}
		}
	}
}

func TestCarrierAccessSockets(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	check := func(id string, keys, names []string) {
		t.Helper()
		r.Overrides = override{&faceplate.Override{Model: id}}
		plate := l.ByID(id, nil)
		if plate == nil || len(plate.Kinds) != len(keys) {
			t.Fatalf("%s: wrong logical port count", id)
		}
		fp := r.Resolve(t.Context(), faceplate.Device{ID: "edge"}, live(names...), false)
		if fp.Gear != id || len(fp.Extra) > 0 {
			t.Fatalf("gear %s, extra %v", fp.Gear, fp.Extra)
		}
		got := map[string]string{}
		for _, b := range fp.Groups {
			for _, s := range b.Ports {
				if s.Interface != "" {
					got[s.Socket] = s.Interface
				}
			}
		}
		for i, k := range keys {
			if got[k] != names[i] {
				t.Errorf("%s: want %s on %s, got %v", id, names[i], k, got)
			}
		}
		if len(got) != len(keys) {
			t.Errorf("%s: extra mappings %v", id, got)
		}
	}
	for _, v := range []string{"132", "140", "150"} {
		id := "orange-livebox-business-" + v
		check(id, ports(1, 5, "p%d"), ports(1, 5, "Port%d"))
		check(id, []string{"p5", "p4", "p3", "p2", "p1"}, []string{"1/0", "0/3", "0/2", "0/1", "0/0"})
		check(id, []string{"p1", "p2", "p3", "p4", "s1"}, []string{"0/0", "0/1", "0/2", "0/3", "SFP"})
	}
	for id, keys := range map[string][]string{
		"rad-etx-203ax-2sfp-4utp":           {"s1", "s2", "p1", "p2", "p3", "p4", "m1"},
		"rad-etx-203ax-2sfp-2sfp2utp":       {"s1", "s2", "p1", "p2", "s3", "s4", "m1"},
		"rad-etx-203ax-me-2sfp-4utp":        {"s1", "s2", "p1", "p2", "p3", "p4", "m1"},
		"rad-etx-203ax-n-1sfp1utp-2utp2sfp": {"s1", "p1", "p2", "p3", "s2", "s3", "m1"},
		"rad-etx-205a-acr-19":               {"p1", "p2", "p3", "p4", "p5", "p6", "m1"},
	} {
		check(id, keys, ports(1, 7, "Port%d"))
	}
}
