package faceplate

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
		"Port 9": {1, 0, 0}, "Port 10": {2, 0, 0}, "Port 11": {2, 1, 0}}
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
	// Catalog, no rule: generic layout over catalog ports (2 rows above 12).
	live = append(ports("ether", 1, 24, model.IfRJ45), ports("sfp-sfpplus", 1, 2, model.IfSFPPlus)...)
	fp = r.Resolve(context.Background(), Device{Vendor: "MikroTik", Model: "CRS326-24G-2S+", OS: "RouterOS"}, live, false)
	if fp.Source != SourceCatalog || !fp.Approximate || fp.Groups[0].Rows != 2 || placed(fp) != 26 {
		t.Fatalf("catalog: %s rows %d placed %d extra %v", fp.Source, fp.Groups[0].Rows, placed(fp), fp.Extra)
	}
	// Unknown model: the collector's own ports, in natural order.
	live = []model.Interface{{Name: "eno10", Kind: model.IfEthernet}, {Name: "eno2", Kind: model.IfEthernet},
		{Name: "vmbr0", Kind: model.IfBridge}, {Name: "eno1", Kind: model.IfEthernet}}
	fp = r.Resolve(context.Background(), Device{Vendor: "Acme", Model: "Box"}, live, false)
	if fp.Source != SourceGeneric || fp.Match != nil || placed(fp) != 3 || fp.Groups[0].Ports[1].Interface != "eno2" {
		t.Fatalf("generic: %+v", fp.Groups)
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
		if ty == nil {
			t.Errorf("%s: model %q not in the catalog", f, l.Model)
			continue
		}
		if len(ty.Interfaces) != l.PortCount() {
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
