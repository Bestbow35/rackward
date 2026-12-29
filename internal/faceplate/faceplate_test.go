package faceplate

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/faceplates"
	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/model"
)

func resolver(t *testing.T) *Resolver {
	t.Helper()
	r, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// ports makes live interfaces "<prefix><n>" with port_index n.
func ports(prefix string, from, to int, kind model.InterfaceKind) []model.Interface {
	var out []model.Interface
	for n := from; n <= to; n++ {
		out = append(out, model.Interface{Name: fmt.Sprintf("%s%d", prefix, n), PortIndex: n, Kind: kind, OperUp: true})
	}
	return out
}

func slotOf(fp *Faceplate, iface string) *Slot {
	for bi := range fp.Groups {
		for pi := range fp.Groups[bi].Ports {
			if fp.Groups[bi].Ports[pi].Interface == iface {
				return &fp.Groups[bi].Ports[pi]
			}
		}
	}
	return nil
}

func placed(fp *Faceplate) int {
	n := 0
	for _, b := range fp.Groups {
		for _, p := range b.Ports {
			if p.Interface != "" {
				n++
			}
		}
	}
	return n
}

// Decision 0003's test cases: UniFi codes → SKU → device type.
func TestMatchUniFiCodes(t *testing.T) {
	r := resolver(t)
	for code, want := range map[string]string{
		"USPM24P": "USW-Pro-Max-24-PoE", "USL16LP": "USW-Lite-16-PoE", "USMINI": "USW-Flex-Mini",
		"U6ENT": "U6-Enterprise", "UDMPROSE": "UDM-SE", "UAPA693": "U7-Lite", "G7LT": "U7-Lite",
	} {
		m := r.Match(context.Background(), Device{Vendor: "Ubiquiti", ModelCode: code}, "", false)
		if m == nil || m.PartNumber != want || m.By != "unifi-catalog" || m.Type == nil {
			t.Errorf("%s: got %+v, want part %s via unifi-catalog", code, m, want)
		}
	}
	m := r.Match(context.Background(), Device{Vendor: "Ubiquiti", ModelCode: "UDMPROSE"}, "", false)
	if m.Slug != "ubiquiti-unifi-dream-machine-pro-special-edition" || m.Name != "Dream Machine Special Edition" {
		t.Errorf("UDM-SE: %+v", m)
	}
}

func TestMatchNormalization(t *testing.T) {
	r := resolver(t)
	cases := []struct{ vendor, model, part string }{
		{"MikroTik", "CRS317-1G-16S+", "CRS317-1G-16S+"},
		{"MikroTik", "CRS326-24G-2S+", "CRS326-24G-2S+RM"}, // trailing RM dropped
		{"mikrotik", "crs317 1g 16s plus", "CRS317-1G-16S+"},
	}
	for _, c := range cases {
		m := r.Match(context.Background(), Device{Vendor: c.vendor, Model: c.model}, "", false)
		if m == nil || m.PartNumber != c.part {
			t.Errorf("%s %s: got %+v, want %s", c.vendor, c.model, m, c.part)
		}
	}
	if m := r.Match(context.Background(), Device{Vendor: "Nobody", Model: "X-1"}, "", false); m != nil {
		t.Errorf("unknown model matched: %+v", m)
	}
	if got := catalog.Norm("CRS317-1G-16S+RM"); got != "crs3171g16splus" {
		t.Errorf("Norm = %q", got)
	}
}

func TestProMaxHint(t *testing.T) {
	r := resolver(t)
	live := append(ports("Port ", 1, 24, model.IfRJ45), ports("Port ", 25, 26, model.IfSFPPlus)...)
	fp := r.Resolve(context.Background(), Device{Vendor: "Ubiquiti", ModelCode: "USPM24P"}, live, false)
	if fp.Source != SourceHint || fp.Approximate || placed(fp) != 26 || len(fp.Extra) != 0 {
		t.Fatalf("source %s approx %v placed %d extra %v", fp.Source, fp.Approximate, placed(fp), fp.Extra)
	}
	if len(fp.Groups) != 2 || fp.Groups[0].Rows != 1 || fp.Groups[0].Cols != 24 || fp.Groups[0].ClusterCols != 8 {
		t.Errorf("rj45 block: %+v", fp.Groups[0])
	}
	s := slotOf(fp, "Port 25")
	if s == nil || s.Slot != 25 || s.Number != 25 || s.Kind != "sfp+" || s.MatchedBy != "name" {
		t.Errorf("Port 25: %+v", s)
	}
	if s := slotOf(fp, "Port 9"); s.Row != 0 || s.Col != 8 {
		t.Errorf("Port 9 at row %d col %d", s.Row, s.Col)
	}
}

func TestCRS317SwOSAndRouterOS(t *testing.T) {
	r := resolver(t)
	// SwitchOS: Port1..Port17 by position, every cage reported as "sfp".
	swos := append(ports("Port", 1, 16, model.IfSFP), model.Interface{Name: "Port17", PortIndex: 17, Kind: model.IfRJ45})
	swos = append(swos, model.Interface{Name: "LAG1", Kind: model.IfBond})
	fp := r.Resolve(context.Background(), Device{Vendor: "MikroTik", Model: "CRS317-1G-16S+", OS: "SwOS"}, swos, false)
	if fp.Source != SourceHint || placed(fp) != 17 || len(fp.Extra) != 0 {
		t.Fatalf("swos: source %s placed %d extra %v", fp.Source, placed(fp), fp.Extra)
	}
	if s := slotOf(fp, "Port13"); s.Slot != 13 || s.Kind != "sfp+" || s.MatchedBy != "port_index" || s.Col != 12 {
		t.Errorf("Port13: %+v", s)
	}
	if s := slotOf(fp, "Port17"); s.Slot != 17 || s.Label != "ETH/BOOT" || s.Kind != "rj45" {
		t.Errorf("Port17: %+v", s)
	}
	if fp.Groups[0].ClusterCols != 4 {
		t.Errorf("cages of 4: %+v", fp.Groups[0])
	}
	// RouterOS: natural-sorted indexes put ether1 first; names decide.
	ros := []model.Interface{{Name: "ether1", PortIndex: 1, Kind: model.IfRJ45}}
	for n := 1; n <= 16; n++ {
		ros = append(ros, model.Interface{Name: fmt.Sprintf("sfp-sfpplus%d", n), PortIndex: n + 1, Kind: model.IfSFPPlus})
	}
	fp = r.Resolve(context.Background(), Device{Vendor: "MikroTik", Model: "CRS317-1G-16S+", OS: "RouterOS"}, ros, false)
	if placed(fp) != 17 {
		t.Fatalf("routeros placed %d, extra %v", placed(fp), fp.Extra)
	}
	if s := slotOf(fp, "ether1"); s.Slot != 17 || s.MatchedBy != "name" {
		t.Errorf("ether1: %+v", s)
	}
	if s := slotOf(fp, "sfp-sfpplus1"); s.Slot != 1 || s.MatchedBy != "name" {
		t.Errorf("sfp-sfpplus1: %+v", s)
	}
}

func TestUDMSEAndLite16Layout(t *testing.T) {
	r := resolver(t)
	live := append(ports("Port ", 1, 9, model.IfRJ45), ports("Port ", 10, 11, model.IfSFPPlus)...)
	fp := r.Resolve(context.Background(), Device{Vendor: "Ubiquiti", ModelCode: "UDMPROSE"}, live, false)
	if fp.Source != SourceHint || placed(fp) != 11 {
		t.Fatalf("UDM-SE: %s placed %d", fp.Source, placed(fp))
	}
	pos := func(name string) [3]int {
		s := slotOf(fp, name)
		for gi, g := range fp.Groups {
			for _, p := range g.Ports {
				if p.Slot == s.Slot {
					return [3]int{gi, s.Row, s.Col}
				}
			}
		}
		return [3]int{-1}
	}
	want := map[string][3]int{"Port 1": {0, 0, 0}, "Port 2": {0, 1, 0}, "Port 7": {0, 0, 3}, "Port 8": {0, 1, 3},
		"Port 9": {1, 1, 0}, "Port 10": {2, 0, 0}, "Port 11": {2, 1, 0}}
	for n, w := range want {
		if got := pos(n); got != w {
			t.Errorf("UDM-SE %s at %v, want %v", n, got, w)
		}
	}
	fp = r.Resolve(context.Background(), Device{Vendor: "Ubiquiti", ModelCode: "USL16LP"}, ports("Port ", 1, 16, model.IfRJ45), false)
	if s := slotOf(fp, "Port 3"); s.Row != 0 || s.Col != 1 {
		t.Errorf("Lite 16 Port 3: %+v", s)
	}
	if s := slotOf(fp, "Port 16"); s.Row != 1 || s.Col != 7 {
		t.Errorf("Lite 16 Port 16: %+v", s)
	}
	if fp.Groups[0].ClusterCols != 4 {
		t.Errorf("Lite 16 blocks: %+v", fp.Groups[0])
	}
	if !slotOf(fp, "Port 1").PoE || slotOf(fp, "Port 9").PoE {
		t.Errorf("Lite 16 PoE from the catalog: ports 1-8 only")
	}
}

func TestRuleCatalogAndGeneric(t *testing.T) {
	r := resolver(t)
	// No hint file for the 48-port model: catalog ports + vendor rule.
	live := append(ports("Port ", 1, 48, model.IfRJ45), ports("Port ", 49, 52, model.IfSFPPlus)...)
	fp := r.Resolve(context.Background(), Device{Vendor: "Ubiquiti", Model: "USW-Pro-Max-48-PoE"}, live, false)
	if fp.Source != SourceRule || !fp.Approximate || placed(fp) != 52 {
		t.Fatalf("rule: %s approx %v placed %d extra %v", fp.Source, fp.Approximate, placed(fp), fp.Extra)
	}
	if g := fp.Groups[0]; g.Rows != 2 || g.Cols != 24 || g.ClusterCols != 8 {
		t.Errorf("48-port block: %+v", g)
	}
	if s := slotOf(fp, "Port 2"); s.Row != 1 || s.Col != 0 {
		t.Errorf("odd-top: Port 2 %+v", s)
	}
	// A MikroTik CRS326: blocks of 8 by its rule (decision 0083).
	live = append(ports("ether", 1, 24, model.IfRJ45), ports("sfp-sfpplus", 1, 2, model.IfSFPPlus)...)
	fp = r.Resolve(context.Background(), Device{Vendor: "MikroTik", Model: "CRS326-24G-2S+", OS: "RouterOS"}, live, false)
	if fp.Source != SourceRule || !fp.Approximate || fp.Groups[0].Rows != 2 || fp.Groups[0].ClusterCols != 4 || placed(fp) != 26 {
		t.Fatalf("CRS326 rule: %s %+v placed %d extra %v", fp.Source, fp.Groups[0], placed(fp), fp.Extra)
	}
	// Catalog, no panel or rule: 2 rows, odd on top, blocks of 12 for 48 copper ports.
	r.Panels = nil
	live = append(ports("GigabitEthernet1/0/", 1, 48, model.IfRJ45), ports("GigabitEthernet1/1/", 1, 4, model.IfSFP)...)
	fp = r.Resolve(context.Background(), Device{Vendor: "Cisco", Model: "C9200L-48P-4G"}, live, false)
	if fp.Source != SourceCatalog || fp.Groups[0].Rows != 2 || fp.Groups[0].ClusterCols != 6 || fp.Groups[2].Label != "Mgmt" {
		t.Fatalf("catalog: %s %+v, last %+v", fp.Source, fp.Groups[0], fp.Groups[len(fp.Groups)-1])
	}
	// Unknown model: the collector's own ports, in natural order.
	live = []model.Interface{{Name: "eno10", Kind: model.IfEthernet}, {Name: "eno2", Kind: model.IfEthernet},
		{Name: "vmbr0", Kind: model.IfBridge}, {Name: "eno1", Kind: model.IfEthernet}}
	fp = r.Resolve(context.Background(), Device{Vendor: "Acme", Model: "Box"}, live, false)
	if fp.Source != SourceGeneric || fp.Match != nil || placed(fp) != 3 || fp.Groups[0].Ports[1].Interface != "eno2" {
		t.Fatalf("generic: %+v", fp.Groups)
	}
}

// Decision 0083: rules can put the cages first and the management port last
// (Aruba 2930F), and even-top numbers 2 above 1.
func TestRuleOrderAndEvenTop(t *testing.T) {
	r := resolver(t)
	ty, _ := r.Catalog.Lookup("HPE", "JL253A")
	if ty == nil {
		t.Fatal("JL253A not in the catalog")
	}
	l, cp := catalogLayout(ty, r.Rules.Find(ty))
	var kinds []string
	for _, g := range l.Groups {
		kinds = append(kinds, g.Type+"/"+g.Label)
	}
	if got := strings.Join(kinds, " "); got != "sfp+/ rj45/ rj45/Mgmt" || len(cp) != 29 || !cp[28].MgmtOnly {
		t.Errorf("2930F: %s, %d ports", got, len(cp))
	}
	if b := place(l, cp, ""); b[0].Ports[0].Number != 25 || b[1].Ports[0].Number != 1 || b[0].Ports[0].Name != "25" {
		t.Errorf("2930F numbers: cages from %d (%q), copper from %d", b[0].Ports[0].Number, b[0].Ports[0].Name, b[1].Ports[0].Number)
	}
	ev := &Layout{Model: "x", Groups: []Group{{Type: "rj45", Count: 4, Rows: 2, Order: "even-top"}}}
	if err := ev.Validate(); err != nil {
		t.Fatal(err)
	}
	b := place(ev, nil, "")[0]
	if b.Ports[0].Row != 1 || b.Ports[1].Row != 0 || b.Ports[1].Col != 0 {
		t.Errorf("even-top: %+v", b.Ports[:2])
	}
}

func TestExtraPortsNeverHidden(t *testing.T) {
	r := resolver(t)
	live := append(ports("Port ", 1, 5, model.IfRJ45), model.Interface{Name: "Port 6", PortIndex: 6, Kind: model.IfRJ45})
	fp := r.Resolve(context.Background(), Device{Vendor: "Ubiquiti", ModelCode: "USMINI"}, live, false)
	if placed(fp) != 5 || len(fp.Extra) != 1 || fp.Extra[0] != "Port 6" {
		t.Fatalf("placed %d extra %v", placed(fp), fp.Extra)
	}
	if s := slotOf(fp, "Port 1"); s.Label != "PoE IN" {
		t.Errorf("Flex Mini port 1 label %q", s.Label)
	}
}

type fakeOverrides map[string]*Override

func (f fakeOverrides) FaceplateOverride(_ context.Context, id string) (*Override, error) {
	return f[id], nil
}

func TestOverrides(t *testing.T) {
	r := resolver(t)
	r.Overrides = fakeOverrides{
		"model":  {DeviceID: "model", Model: "mikrotik-crs317-1g-16s-plus-rm"},
		"layout": {DeviceID: "layout", Layout: &Layout{Model: "Mine", Groups: []Group{{Type: "rj45", Count: 4, Rows: 2}}}},
	}
	_ = r.Overrides.(fakeOverrides)["layout"].Layout.Validate()
	fp := r.Resolve(context.Background(), Device{ID: "model", Vendor: "MikroTik", Model: "weird"},
		ports("Port", 1, 17, model.IfSFP), false)
	if fp.Match == nil || fp.Match.By != "override" || fp.Source != SourceHint || placed(fp) != 17 {
		t.Fatalf("chosen model: match %+v source %s placed %d", fp.Match, fp.Source, placed(fp))
	}
	fp = r.Resolve(context.Background(), Device{ID: "layout", Vendor: "Ubiquiti", ModelCode: "USPM24P"},
		ports("Port ", 1, 26, model.IfRJ45), false)
	if fp.Source != SourceOverride || placed(fp) != 4 || len(fp.Extra) != 22 {
		t.Fatalf("layout override: %s placed %d extra %d", fp.Source, placed(fp), len(fp.Extra))
	}
}

// Decision 0083: a custom panel whose groups each number from 1 names every
// position by group and number, pinned ports go where the user put them (and
// nowhere else), and pins, names, breaks and gaps survive an export.
func TestGroupsNumberedFromOneAndPins(t *testing.T) {
	r := resolver(t)
	l := &Layout{Model: "Mine", Groups: []Group{
		{Type: "rj45", Count: 2, Rows: 2, Start: 1, Label: "Mgmt"},
		{Type: "sfp+", Count: 4, Start: 1, NamePattern: "1/2/{n}"},
		{Type: "rj45", Count: 48, Rows: 2, Start: 1, Label: "1gb", Break: true, Gap: 2,
			Ports: []PortSpec{{Interface: "Port1"}, {}, {Label: "NAS"}, {}}},
	}}
	if err := l.Validate(); err != nil {
		t.Fatal(err)
	}
	if n := len(l.Groups[2].Ports); n != 3 {
		t.Errorf("trailing empty port specs are dropped: %d left", n)
	}
	r.Overrides = fakeOverrides{"d": {DeviceID: "d", Layout: l}}
	fp := r.Resolve(context.Background(), Device{ID: "d"}, ports("Port", 1, 52, model.IfRJ45), false)
	titles := fp.Titles()
	for iface, want := range map[string]string{
		"Port1": "1gb 1", // pinned to the first 1gb position
		"Port3": "1/2/1", // by position: the first SFP+ cage, named as the switch names it
		"Port9": "NAS",   // position 9 = 1gb 3, named
		"Port2": "Mgmt 2",
	} {
		if titles[iface] != want {
			t.Errorf("%s: title %q, want %q", iface, titles[iface], want)
		}
	}
	if s := slotOf(fp, "Port1"); s == nil || s.Slot != 7 || s.MatchedBy != "pinned" {
		t.Errorf("Port1 pinned at position 7: %+v", s)
	}
	if s := slotOf(fp, "Port7"); s != nil {
		t.Errorf("a pinned position is never filled by port index: Port7 at %+v", s)
	}
	if b := fp.Groups[2]; !b.Break || b.Gap != 2 {
		t.Errorf("1gb block break/gap: %+v", b)
	}
	back, err := ParseLayout(ExportYAML(l, "Brocade", "test"))
	if err != nil || fmt.Sprint(back.Groups) != fmt.Sprint(l.Groups) {
		t.Errorf("export round trip: %v\n%+v\n%+v", err, back, l.Groups)
	}
	// The Brocade ICX 6450-48P's front: console + management stacked, 2×2 SFP+,
	// 48 copper. Console positions aren't ports: the 52 ports fill the rest.
	icx := &Layout{Model: "ICX6450-48P", Groups: []Group{
		{Type: Console, Count: 2, Rows: 2, Ports: []PortSpec{{Label: "Mgmt"}, {Label: "Console"}}},
		{Type: "sfp+", Count: 4, Rows: 2, Start: 1, NamePattern: "1/2/{n}"},
		{Type: "rj45", Count: 48, Rows: 2, Start: 1, Cluster: 12, NamePattern: "1/1/{n}"},
	}}
	if err := icx.Validate(); err != nil || icx.PortCount() != 52 {
		t.Fatalf("console layout: %v, %d ports", err, icx.PortCount())
	}
	r.Overrides = fakeOverrides{"icx": {DeviceID: "icx", Layout: icx}}
	fp = r.Resolve(context.Background(), Device{ID: "icx"}, ports("Port", 1, 52, model.IfRJ45), false)
	if placed(fp) != 52 || len(fp.Extra) != 0 {
		t.Errorf("console layout: placed %d, extra %v", placed(fp), fp.Extra)
	}
	if s := slotOf(fp, "Port1"); s == nil || s.Slot != 3 || s.Title != "1/2/1" {
		t.Errorf("Port1 is the first SFP+ cage: %+v", s)
	}
	if s := slotOf(fp, "Port52"); s == nil || s.Title != "1/1/48" {
		t.Errorf("Port52 is 1/1/48: %+v", s)
	}
	if c := fp.Groups[0].Ports[1]; c.Interface != "" || c.Index != 0 || c.Title != "Console" {
		t.Errorf("console position: %+v", c)
	}
	noN := &Layout{Model: "x", Groups: []Group{{Type: "rj45", Count: 2, NamePattern: "1/1/"}}}
	if err := noN.Validate(); err == nil {
		t.Error("port names for several ports need {n}")
	}
	dup := &Layout{Model: "x", Groups: []Group{{Type: "rj45", Count: 2, Ports: []PortSpec{{Interface: "eth0"}, {Interface: "ETH0"}}}}}
	if err := dup.Validate(); err == nil {
		t.Error("a port pinned twice must be refused")
	}
}

// Decision 0083: the built-in ICX 6450-48P panel. Ports named with a word in
// front of 1/1/n still find their place, the console sockets stay empty, and
// PoE comes from the catalog's copper ports though the panel lists SFP+ first.
func TestBrocadeICXHint(t *testing.T) {
	r := resolver(t)
	var live []model.Interface
	for n := 1; n <= 48; n++ {
		live = append(live, model.Interface{Name: fmt.Sprintf("GigabitEthernet1/1/%d", n), PortIndex: n, Kind: model.IfRJ45})
	}
	for n := 1; n <= 4; n++ {
		live = append(live, model.Interface{Name: fmt.Sprintf("1/2/%d", n), PortIndex: 48 + n, Kind: model.IfSFPPlus})
	}
	fp := r.Resolve(context.Background(), Device{Vendor: "Brocade", Model: "ICX6450-48P"}, live, false)
	if fp.Source != SourceHint || placed(fp) != 52 || len(fp.Extra) != 0 {
		t.Fatalf("source %s placed %d extra %v", fp.Source, placed(fp), fp.Extra)
	}
	if s := slotOf(fp, "GigabitEthernet1/1/1"); s == nil || s.Title != "1/1/1" || s.MatchedBy != "name" || !s.PoE {
		t.Errorf("1/1/1: %+v", s)
	}
	if s := slotOf(fp, "1/2/1"); s == nil || s.Slot != 3 || s.PoE {
		t.Errorf("1/2/1 is the first SFP+ cage, without PoE: %+v", s)
	}
	if c := fp.Groups[0].Ports; c[0].Label != "Mgmt" || c[1].Label != "Console" || c[0].Interface != "" {
		t.Errorf("console sockets: %+v", c)
	}
}

// Decision 0083: a panel lays out a model as its front photo shows it, numbers
// follow the device wherever a block is drawn, and no port is left out.
func TestPanelLayout(t *testing.T) {
	ty := &catalog.DeviceType{Model: "x", Interfaces: []catalog.Port{
		{Name: "mgmt0", Type: "1000base-t", MgmtOnly: true},
		{Name: "1", Type: "1000base-t"}, {Name: "2", Type: "1000base-t"}, {Name: "3", Type: "1000base-t"},
		{Name: "4", Type: "1000base-x-sfp"}, {Name: "5", Type: "10gbase-x-sfpp"},
	}}
	l, cp, err := panelLayout(ty, "p / K c:2o")
	if err != nil {
		t.Fatal(err)
	}
	b := place(l, cp, "")
	var got []string
	for _, g := range b {
		for _, s := range g.Ports {
			got = append(got, fmt.Sprintf("%s=%d/%d", s.Name, s.Number, s.Index))
		}
	}
	// SFP+ first, the console on a new line, then copper; the SFP the panel
	// doesn't mention and the management port follow.
	if want := "5=5/5 =1/0 1=1/1 2=2/2 3=3/3 4=4/4 mgmt0=1/6"; strings.Join(got, " ") != want {
		t.Errorf("placed %q, want %q", strings.Join(got, " "), want)
	}
	if !b[1].Break || b[len(b)-1].Label != "Mgmt" {
		t.Errorf("groups: %+v", b)
	}
	// Numbers come from names that count up, as the switch prints them.
	named := &catalog.DeviceType{Model: "y", Interfaces: []catalog.Port{
		{Name: "ether1", Type: "1000base-t"}, {Name: "sfp-sfpplus1", Type: "10gbase-x-sfpp"}, {Name: "sfp-sfpplus2", Type: "10gbase-x-sfpp"},
	}}
	nl, ncp, err := panelLayout(named, "p c")
	if err != nil {
		t.Fatal(err)
	}
	if nb := place(nl, ncp, ""); nb[0].Ports[0].Number != 1 || nb[0].Ports[1].Number != 2 || nb[1].Ports[0].Number != 1 || nb[0].Ports[0].Index != 2 {
		t.Errorf("numbered from names: %+v", nb)
	}
	// g8 leaves eight port widths before the next block.
	if gl, _, err := panelLayout(ty, "c:2o g8 p"); err != nil || gl.Groups[1].Gap != 8 || gl.Groups[0].Gap != 0 {
		t.Errorf("gap token: %v %+v", err, gl)
	}
	if _, err := ParsePanels([]byte(`panels: [{panel: "c g25 p", models: [a]}]`)); err == nil {
		t.Error("a gap over 24 must be refused")
	}
	if _, _, err := panelLayout(ty, "q c"); err == nil {
		t.Error("a block with no port must be reported")
	}
	if _, err := ParsePanels([]byte(`panels: [{panel: "z:2", models: [a]}]`)); err == nil {
		t.Error("a bad block must be refused")
	}
}

// Every model in _panels.yaml is in the catalog and every block finds its ports.
func TestPanelsFitTheCatalog(t *testing.T) {
	r := resolver(t)
	if len(r.Panels) == 0 {
		t.Fatal("no panels")
	}
	for slug, panel := range r.Panels {
		ty := r.Catalog.BySlug(slug)
		if ty == nil {
			t.Errorf("%s: not in the catalog", slug)
			continue
		}
		l, cp, err := panelLayout(ty, panel)
		if err != nil {
			t.Errorf("%s: %v", slug, err)
		}
		if l.PortCount() != len(ty.Interfaces) || len(cp) != len(ty.Interfaces) {
			t.Errorf("%s: draws %d of %d ports", slug, l.PortCount(), len(ty.Interfaces))
		}
	}
}

func TestEmbeddedFilesValid(t *testing.T) {
	h := LoadHints(faceplates.FS)
	if len(h.Errors) > 0 || h.Len() < 5 {
		t.Fatalf("hints: %d loaded, errors %v", h.Len(), h.Errors)
	}
	cat, err := catalog.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if cat.Len() < 10000 || cat.Source.Commit == "" {
		t.Fatalf("catalog: %d types, commit %q", cat.Len(), cat.Source.Commit)
	}
	// Every hint's model is in the catalog, and the port counts agree.
	files, _ := fs.Glob(faceplates.FS, "*/*.yaml")
	for _, f := range files {
		b, _ := fs.ReadFile(faceplates.FS, f)
		l, _ := ParseLayout(b)
		ty, _ := cat.Lookup(strings.Split(f, "/")[0], l.Model)
		if ty == nil && f == "ubiquiti/EF-Core.yaml" {
			// Only in the embedded UniFi catalog so far. Check the SKU there
			// and all 18 front sockets against the manufacturer's diagram.
			u, ok := cat.UniFiCode("UDMEA4B")
			if !ok || u.SKU != l.Model || l.PortCount() != 18 {
				t.Errorf("%s: expected 18 front ports for UniFi SKU %q", f, u.SKU)
			}
			continue
		}
		if ty == nil {
			t.Errorf("%s: model %q not in the catalog", f, l.Model)
			continue
		}
		if borrow(l, ty.Interfaces) == nil { // the same count, or without management-only ports (decision 0083)
			t.Errorf("%s: %d ports, catalog %s has %d", f, l.PortCount(), ty.Slug, len(ty.Interfaces))
		}
	}
	// Every rule matches each model it claims to be verified on.
	rb, _ := fs.ReadFile(faceplates.FS, "_rules.yaml")
	rules, err := ParseRules(rb)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range rules.Rules {
		for _, m := range x.VerifiedOn {
			ty, _ := cat.Lookup(x.Vendor, m)
			if ty == nil || rules.Find(ty) != x {
				t.Errorf("rule %s: verified_on %s doesn't resolve to this rule", x.ModelPattern, m)
			}
		}
	}
	if _, err := ParseRules([]byte("rules: [{vendor: a, model_pattern: x, verified_on: [one]}]")); err == nil {
		t.Error("a rule verified on one model must be refused")
	}
}

func TestExportRoundTrip(t *testing.T) {
	b, _ := fs.ReadFile(faceplates.FS, "mikrotik/CRS317-1G-16S+.yaml")
	l, err := ParseLayout(b)
	if err != nil {
		t.Fatal(err)
	}
	out := ExportYAML(l, "MikroTik", "test")
	back, err := ParseLayout(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if fmt.Sprint(back.Groups) != fmt.Sprint(l.Groups) || back.Model != l.Model {
		t.Errorf("round trip:\n%+v\n%+v", back.Groups, l.Groups)
	}
	if !strings.Contains(string(out), "faceplates/mikrotik/CRS317-1G-16S+.yaml") {
		t.Errorf("export names its path:\n%s", out)
	}
}

func TestLayoutValidation(t *testing.T) {
	for _, bad := range []string{
		"model: x\ngroups: []",
		"model: x\ngroups: [{type: usb, count: 1}]",
		"model: x\ngroups: [{type: rj45, count: 0}]",
		"model: x\ngroups: [{type: rj45, count: 4, order: zigzag}]",
		"groups: [{type: rj45, count: 4}]",
		"model: x\ngroups: [{type: rj45, count: 600}]",
	} {
		if _, err := ParseLayout([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestUniFiTableFrom(t *testing.T) {
	raw := `{"version":"v1","devices":[
	 {"sku":"USW-A","sysid":"ed01","shortnames":["USA","USW-A-EU"],"deviceType":"switch","product":{"name":"Switch A"},"unifi":{"network":{"model":"USA1"}}},
	 {"sku":"U-AP","sysid":"a123","shortnames":["X1"],"deviceType":"access-point","product":{"name":"AP"}},
	 {"sku":"USW-B","shortnames":["X1"],"deviceType":"switch","product":{"name":"B"}}]}`
	tbl, err := catalog.UniFiTableFrom([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if tbl.Models["USA"].SKU != "USW-A" || tbl.Models["USA1"].SKU != "USW-A" || tbl.Models["UAPA123"].SKU != "U-AP" {
		t.Errorf("codes: %+v", tbl.Models)
	}
	if _, ok := tbl.Models["X1"]; ok {
		t.Error("a code claimed by two SKUs must be dropped, not guessed")
	}
	if _, ok := tbl.Models["USW-A-EU"]; ok {
		t.Error("hyphenated region names are not codes")
	}
}

type memCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (c *memCache) CacheGet(_ context.Context, k string) ([]byte, time.Time, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.m[k]
	return b, time.Now(), ok, nil
}

func (c *memCache) CachePut(_ context.Context, k string, b []byte, _ time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = b
	return nil
}

func TestOnlineFetch(t *testing.T) {
	var hits sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := hits.LoadOrStore(r.URL.Path, new(int))
		*(n.(*int))++
		switch {
		case strings.HasPrefix(r.URL.Path, "/tree/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": []map[string]string{
				{"path": "device-types/Acme/Switch-9000-RM.yaml", "type": "blob"},
				{"path": "elevation-images/Acme/acme-switch-9000.front.png", "type": "blob"}}})
		case r.URL.Path == "/raw/main/device-types/Acme/Switch-9000-RM.yaml":
			_, _ = w.Write([]byte("manufacturer: Acme\nmodel: Switch 9000\nslug: acme-switch-9000\npart_number: SW9000\n" +
				"u_height: 1\ninterfaces:\n  - {name: ge1, type: 1000base-t}\n  - {name: ge2, type: 1000base-t}\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := NewFetcher("main", &memCache{m: map[string][]byte{}}, nil)
	f.Log = testLog(t)
	f.TreeURL, f.RawURL, f.Client = srv.URL+"/tree/", srv.URL+"/raw/", srv.Client()
	r := resolver(t)
	r.Online = f
	d := Device{Vendor: "Acme", Model: "Switch-9000"}
	if m := r.Match(context.Background(), d, "", false); m != nil {
		t.Fatalf("no fetch allowed, but matched %+v", m)
	}
	for range 3 {
		m := r.Match(context.Background(), d, "", true)
		if m == nil || m.By != "online" || m.PartNumber != "SW9000" || len(m.Type.Interfaces) != 2 {
			t.Fatalf("online: %+v", m)
		}
	}
	if n, _ := hits.Load("/raw/main/device-types/Acme/Switch-9000-RM.yaml"); *(n.(*int)) != 1 {
		t.Errorf("fetched %d times; results must be cached", *(n.(*int)))
	}
	// A model nobody has is looked up once, then remembered as missing.
	for range 2 {
		if m := r.Match(context.Background(), Device{Vendor: "Acme", Model: "Nope"}, "", true); m != nil {
			t.Fatalf("matched %+v", m)
		}
	}
	if n, _ := hits.Load("/tree/main"); *(n.(*int)) != 1 {
		t.Errorf("index fetched %d times", *(n.(*int)))
	}
}

func testLog(t *testing.T) *slog.Logger {
	return slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}

// Every listed look parses and names a catalog model (decision 0083).
func TestLooksFitTheCatalog(t *testing.T) {
	r, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	for slug := range r.Looks.models {
		if r.Catalog.BySlug(slug) == nil {
			t.Errorf("%s: a look for a model that isn't in the catalog", slug)
		}
	}
	if got := r.Looks.find("", "ubiquiti", false); got != "silver" {
		t.Errorf("maker's finish = %q", got)
	}
	if got := r.Looks.find("", "ubiquiti", true); got != "silver desk" {
		t.Errorf("maker's finish, small model = %q", got)
	}
	two := []catalog.Port{{Name: "Gig1"}, {Name: "Gig2"}}
	if desktopSize(&catalog.DeviceType{UHeight: 2, Interfaces: two}) || !desktopSize(&catalog.DeviceType{UHeight: 1, Interfaces: two}) {
		t.Error("a 2U server is a rack unit, a 1U box with two ports a desktop one")
	}
	if _, err := ParseLooks([]byte("looks:\n  - look: plaid\n    models: [x]\n")); err == nil {
		t.Error("an unknown finish was accepted")
	}
}

// UniFi reserves four indices per QSFP28 cage. A breakout lane or the
// rear management port must never displace a front-panel connection.
func TestEFCorePortIndices(t *testing.T) {
	r := resolver(t)
	for _, code := range []string{"EFCORE", "EFGCORE", "UDMEA4B", "EF-Core"} {
		want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 19, 23, 27}
		live := []model.Interface{}
		for _, idx := range append([]int{31, 16}, want...) {
			live = append(live, model.Interface{Name: fmt.Sprintf("Port %d", idx), PortIndex: idx, Kind: model.IfEthernet})
		}
		fp := r.Resolve(t.Context(), Device{Vendor: "Ubiquiti", ModelCode: code}, live, false)
		if fp.Source != SourceHint || fp.Look != "silver screen right" || !slices.Equal(fp.Extra, []string{"Port 16", "Port 31"}) {
			t.Fatalf("%s: source %q, look %q, extra %v", code, fp.Source, fp.Look, fp.Extra)
		}
		for i, idx := range want {
			name := fmt.Sprintf("Port %d", idx)
			s := slotOf(fp, name)
			kind := "rj45"
			if i >= 14 {
				kind = "qsfp28"
			} else if i >= 10 {
				kind = "sfp28"
			}
			if s == nil || s.Index != idx || s.Number != i+1 || s.Row != i%2 || s.MatchedBy != "port_index" || s.Kind != kind {
				t.Errorf("%s: %s on socket %d: %+v", code, name, i+1, s)
			}
		}
	}
}

func TestRejectInvalidPortIndices(t *testing.T) {
	for _, g := range []Group{
		{Type: Console, Count: 1, PortIndices: []int{2}},
		{Type: "sfp28", Count: 2, PortIndices: []int{3}},
		{Type: "qsfp28", Count: 2, PortIndices: []int{2, 2}},
		{Type: "rj45", Count: 1, PortIndices: []int{0}},
		{Type: "rj45", Count: 1, PortIndices: []int{1}}, // collides with the first group's default
	} {
		l := Layout{Model: "test", Groups: []Group{{Type: "rj45", Count: 1}, g}}
		if l.Validate() == nil {
			t.Errorf("accepted %+v", g)
		}
	}
}

func TestCatalogManagementPorts(t *testing.T) {
	r := resolver(t)
	const gen8 = "hpe-proliant-dl360p-gen8"
	mine := &Layout{Model: "custom", Groups: []Group{{Type: "rj45", Count: 5, Rows: 1}}}
	if err := mine.Validate(); err != nil {
		t.Fatal(err)
	}
	r.Overrides = fakeOverrides{
		"chosen": {DeviceID: "chosen", Model: gen8},
		"custom": {DeviceID: "custom", Model: gen8, Layout: mine},
	}
	var live []model.Interface
	for _, name := range []string{"eno1", "eno2", "eno3", "eno4"} {
		live = append(live, model.Interface{Name: name, Kind: model.IfEthernet})
	}
	for _, tc := range []struct {
		id, vendor, model string
		want              int
	}{
		{"auto", "HPE", "ProLiant DL360p Gen8", 1},
		{"chosen", "HPE", "ProLiant DL360p Gen8", 1},
		{"custom", "HPE", "ProLiant DL360p Gen8", 0}, // borrowed names do not prove a port's role
		{"dell", "Dell", "PowerEdge R730", 1},
		{"other", "Supermicro", "AS-1014S-WTRT", 1},
		{"two", "Supermicro", "AS-3015MR-H8TNR", 2},
	} {
		t.Run(tc.id, func(t *testing.T) {
			fp := r.Resolve(context.Background(), Device{ID: tc.id, Vendor: tc.vendor, Model: tc.model}, live, false)
			count := 0
			for _, group := range fp.Groups {
				for _, slot := range group.Ports {
					if slot.MgmtOnly {
						count++
						if slot.Socket != "" || slot.Interface != "" {
							t.Fatalf("invented a gear socket or live binding: %+v", slot)
						}
					}
				}
			}
			if count != tc.want || len(fp.Extra) != len(live) {
				t.Fatalf("got %d management ports and %v extra for %s (%s)", count, fp.Extra, tc.model, fp.Source)
			}
		})
	}
}
