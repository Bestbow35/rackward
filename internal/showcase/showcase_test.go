package showcase

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func lab() []Device {
	return []Device{
		{ID: "b", Name: "core-sw.smith.example", Kind: "switch", Vendor: "MikroTik", Model: "CRS317", IP: "172.16.1.2", Status: "up", X: 400, Y: 0, Placed: true},
		{ID: "a", Name: "Jane's NAS", Kind: "nas", Model: "TS-464", IP: "172.16.1.20", Status: "down", X: 0, Y: 200, Placed: true},
		{ID: "c", Name: "pve", Kind: "server", IP: "172.16.7.5", Guests: 12, Running: 9, Status: "up"},
		{ID: "d", Name: "edge", Kind: "unmanaged", Status: "unknown", X: 100, Y: 0, Placed: true},
		{ID: "e", Name: "USW-Lite-8", Kind: "switch", Model: "USW-Lite-8", Status: "up", X: 0, Y: 0, Placed: true},
	}
}

func TestScrubberNamesAndAddresses(t *testing.T) {
	ds := lab()
	sc := NewScrubber(true, false, ds)
	// Switches by map position (top row, left to right), the unmanaged one too.
	for id, want := range map[string]string{"e": "switch-01", "d": "switch-02", "b": "switch-03", "a": "nas-01", "c": "server-01"} {
		d := find(ds, id)
		if got := sc.Name(d); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	// Same input, same names: the preview and the download agree.
	again := NewScrubber(true, false, []Device{ds[4], ds[2], ds[0], ds[3], ds[1]})
	for _, d := range ds {
		if sc.Name(&d) != again.Name(&d) || sc.IP(d.IP) != again.IP(d.IP) {
			t.Errorf("%s: names depend on order", d.ID)
		}
	}
	// One fake /24 per real one, host octet kept, never a real /24.
	sw, nas, pve := sc.IP("172.16.1.2"), sc.IP("172.16.1.20"), sc.IP("172.16.7.5")
	if !strings.HasSuffix(sw, ".2") || !strings.HasSuffix(nas, ".20") || sw[:strings.LastIndex(sw, ".")] != nas[:strings.LastIndex(nas, ".")] ||
		pve[:strings.LastIndex(pve, ".")] == sw[:strings.LastIndex(sw, ".")] || !strings.HasPrefix(sw, "10.") {
		t.Errorf("fake addresses %s %s %s", sw, nas, pve)
	}
	if sc.IP("fe80::1") != "" || sc.IP("10.9.9.9") != "" {
		t.Error("an address no device has, or IPv6, must not be drawn")
	}
	clash := NewScrubber(true, false, []Device{{ID: "x", Kind: "server", IP: "10.0.0.9"}, {ID: "y", Kind: "server", IP: "172.16.0.4"}})
	if f := clash.IP("172.16.0.4"); strings.HasPrefix(f, "10.0.0.") {
		t.Errorf("fake %s lands in a real subnet", f)
	}
	taken := NewScrubber(true, false, []Device{{ID: "x", Name: "nas-01", Kind: "server"}, {ID: "y", Name: "big box", Kind: "nas"}})
	if got := taken.Name(&Device{ID: "y", Kind: "nas"}); got != "nas-02" {
		t.Errorf("a fake name a device really has: %q", got)
	}
	hidden := NewScrubber(true, true, ds)
	if hidden.Name(&ds[0]) != "" {
		t.Error("hidden names")
	}
	off := NewScrubber(false, true, ds)
	if off.Name(&ds[1]) != "Jane's NAS" || off.IP("172.16.1.20") != "172.16.1.20" {
		t.Error("scrub off draws real values")
	}
	r := Rack{Index: 2, Name: "Smith rack"}
	if sc.RackName(&r) != "Rack 2" || off.RackName(&r) != "Smith rack" {
		t.Error("rack names")
	}
	if n, _ := sc.Item(&RackItem{Kind: "patch", Label: "Johns panel"}); n != "Patch panel" {
		t.Errorf("unlinked item %q", n)
	}
	if n, d := sc.Item(&RackItem{Kind: "server", Label: "pve box", DeviceID: "c"}); n != "server-01" || d == nil {
		t.Errorf("linked item %q", n)
	}
}

func find(ds []Device, id string) *Device {
	for i := range ds {
		if ds[i].ID == id {
			return &ds[i]
		}
	}
	return nil
}

func guardFor(ds []Device, sc *Scrubber) *Guard {
	sec := Secrets{Domains: []string{"*.lab.smith-family.co.uk", "media.home.arpa"}, Serials: []string{"S3Z9NB0K123456"},
		MACs: []string{"aa:bb:cc:dd:ee:01"}, IPs: []string{"172.16.1.2", "172.16.1.20", "172.16.7.5", "2001:db8::5"}}
	for _, d := range ds {
		sec.Words = append(sec.Words, d.Name)
	}
	return NewGuard(sec, Allowed(ds), sc.FakeIPs())
}

func TestGuard(t *testing.T) {
	ds := lab()
	sc := NewScrubber(true, false, ds)
	g := guardFor(ds, sc)
	o := Options{Scrub: true, Models: true, Addresses: true, Title: "Basement lab"}
	clean := [][]byte{MapSVG(Map{Devices: ds}, sc, o), CardSVG(Stats{Devices: 5}, o),
		RackSVG(Rack{Index: 1, Name: "x", Units: 4, Width: 19, Items: []RackItem{{Kind: "switch", DeviceID: "b", Position: 1, Height: 1}}}, sc, o)}
	for i, b := range clean {
		if leaks := g.Check(b); len(leaks) > 0 {
			t.Errorf("image %d: %v", i, leaks)
		}
	}
	for _, c := range []struct{ text, want string }{
		{"Jane&#39;s NAS", "a name"},                 // escaped in the SVG
		{"Jane's NAS", "a name"},                     // a name with a space
		{"core-sw.smith.example", "a name"},          // a hostname
		{"visit smith-family.co.uk", "a domain"},     // the registrable part of a wildcard
		{"lab.smith-family.co.uk", "a domain"},       // the wildcard's own name
		{"core-sw uplink", "a name"},                 // a device hostname's first label
		{"media.home.arpa", "a domain"},              // a local domain, whole
		{"<text>pve</text>", "a name"},               // a short name, as a word
		{"S3Z9NB0K123456", "a serial"},               // a serial
		{"AA-BB-CC-DD-EE-01", "a MAC"},               // a known MAC, any spelling
		{"aabb.ccdd.ee01", "a MAC"},                  // Cisco spelling
		{"02:00:00:00:00:99", "a MAC"},               // any MAC at all
		{"172.16.1.2", "an IP address (172.16.1.2)"}, // a real address
		{"10.77.1.1", "an IP address (10.77.1.1)"},   // an address the scrubber didn't hand out
		{"2001:db8::5", "an IP address"},             // a real IPv6 address
		{hexOf("jane's nas"), "a name (hex)"},
	} {
		leaks := g.Check([]byte(c.text))
		if len(leaks) == 0 || !strings.Contains(strings.Join(leaks, "|"), c.want) {
			t.Errorf("%q: %v, want %s", c.text, leaks, c.want)
		}
	}
	for _, ok := range []string{
		"USW-Lite-8",                  // a device named after its model: no secret
		"switch-01 · nas-01 · Rack 1", // the fakes
		"suppressed",                  // "pve" inside another word
		sc.IP("172.16.7.5"),           // a fake address
		"Made with Rackward · 14 devices · 99.9 % · 180 W",
	} {
		if leaks := g.Check([]byte(ok)); len(leaks) > 0 {
			t.Errorf("%q: false alarm %v", ok, leaks)
		}
	}
}

func hexOf(s string) string {
	const h = "0123456789abcdef"
	var b strings.Builder
	for i := range len(s) {
		b.WriteByte(h[s[i]>>4])
		b.WriteByte(h[s[i]&15])
	}
	return b.String()
}

func TestMapSVG(t *testing.T) {
	ds := lab()
	sc := NewScrubber(true, false, ds)
	links := []Link{
		{A: "b", B: "a", SpeedMbps: 10000, Source: "lacp"}, {A: "a", B: "b", SpeedMbps: 10000, Source: "lacp"}, // a bond: one line
		{A: "b", B: "c", SpeedMbps: 1000, Source: "lldp", Down: true},
		{A: "b", B: "zz", SpeedMbps: 1000, Source: "lldp"}, // to a device not on the map: dropped
	}
	svg := string(MapSVG(Map{Devices: ds, Links: links}, sc, Options{Scrub: true, Models: true}))
	if n := strings.Count(svg, "<line"); n != 2 {
		t.Errorf("%d lines, want 2", n)
	}
	for _, want := range []string{"×2 20G", "switch-03", "CRS317", "12 guests, 9 running", "5 devices · 2 connections", light.down} {
		if !strings.Contains(svg, want) {
			t.Errorf("map lacks %q", want)
		}
	}
	if strings.Contains(svg, "172.16.") || strings.Contains(svg, "10.0.") {
		t.Error("addresses drawn without being asked for")
	}
	if !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg" width=`) || strings.Contains(svg, "style=") {
		t.Error("an SVG with its size and no style attributes")
	}
	noModels := string(MapSVG(Map{Devices: ds}, sc, Options{Scrub: true}))
	if strings.Contains(noModels, "CRS317") {
		t.Error("models off")
	}
	if n, fast := Cables(Map{Devices: ds, Links: links}); n != 2 || fast != 1 {
		t.Errorf("cables %d, fast %d", n, fast)
	}
	if empty := string(MapSVG(Map{}, sc, Options{})); !strings.Contains(empty, "0 devices") {
		t.Error("an empty map still draws")
	}
}

func TestRackSVG(t *testing.T) {
	ds := lab()
	sc := NewScrubber(true, false, ds)
	r := Rack{Index: 1, Name: "Smith", Units: 6, Width: 10, Items: []RackItem{
		{Kind: "switch", DeviceID: "b", Position: 6, Height: 1},
		{Kind: "ups", Label: "Garage UPS", Model: "SMT1500", Position: 1, Height: 2},
		{Kind: "blank", Position: 3, Height: 1},
		{Kind: "server", Position: 6, Height: 3}, // out of the rack: not drawn
	}}
	svg := string(RackSVG(r, sc, Options{Scrub: true, Models: true}))
	for _, want := range []string{"Rack 1", "switch-03", "CRS317", "UPS", "SMT1500", "4 of 6U used", `6U · 10&#34;`} {
		if !strings.Contains(svg, want) {
			t.Errorf("rack lacks %q", want)
		}
	}
	if strings.Contains(svg, "Garage") || strings.Contains(svg, "Smith") {
		t.Error("labels drawn while scrubbed")
	}
}

func TestCardAndFormats(t *testing.T) {
	up, w := 99.912, 180.4
	st := Stats{Devices: 14, Guests: 30, Services: 52, Links: 20, FastLinks: 3, Uptime: &up, Watts: &w}
	if got := Summary(st); got != "14 devices · 30 guests · 52 services · 99.91 % · 180 W" {
		t.Errorf("summary %q", got)
	}
	if got := Summary(Stats{Devices: 1, Services: 1}); got != "1 device · 1 service" {
		t.Errorf("summary %q", got)
	}
	svg := string(CardSVG(st, Options{Title: "Basement <lab>"}))
	for _, want := range []string{"Basement &lt;lab&gt;", "3 at 10G or faster", "180 W", "power draw"} {
		if !strings.Contains(svg, want) {
			t.Errorf("card lacks %q", want)
		}
	}
	if !strings.Contains(string(CardSVG(Stats{}, Options{})), DefaultTitle) {
		t.Error("default title")
	}
	for p, want := range map[float64]string{100: "100 %", 99.999: "100 %", 99.95: "99.95 %", 97.27: "97.2 %"} {
		if got := Percent(p); got != want {
			t.Errorf("Percent(%v) = %q", p, got)
		}
	}
	for m, want := range map[int]string{0: "", 100: "100M", 1000: "1G", 2500: "2.5G", 20000: "20G"} {
		if got := Speed(m); got != want {
			t.Errorf("Speed(%d) = %q", m, got)
		}
	}
}

func TestPage(t *testing.T) {
	page := string(Page("Lab <b>", []Part{{Name: "card", Title: "Stats", SVG: "<svg></svg>"}}, testTime, "/share/tok"))
	if !strings.Contains(page, "Lab &lt;b&gt;") || !strings.Contains(page, `href="/share/tok/1.svg"`) || strings.Contains(page, "<script") {
		t.Errorf("page %s", page)
	}
	csp := PageCSP()
	if !strings.HasPrefix(csp, "default-src 'none'; style-src 'sha256-") || strings.Contains(csp, "unsafe") {
		t.Errorf("csp %s", csp)
	}
}

var testTime = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

// A device may be named like something every picture writes itself: the
// product ("rackward" is the Proxmox helper's default container name), a label
// or a word of the markup. That isn't the name showing.
func TestGuardIgnoresTheImagesOwnWords(t *testing.T) {
	// A lab whose pictures hold no words of its own: no models, no title, fake names.
	ds := []Device{
		{ID: "a", Kind: "switch", IP: "172.16.1.2", Status: "up", X: 0, Y: 0, Placed: true},
		{ID: "b", Kind: "server", IP: "172.16.1.20", Status: "down", Guests: 3, Running: 2, X: 300, Y: 200, Placed: true},
	}
	sc := NewScrubber(true, false, ds)
	up, watts := 99.95, 180.0
	var images []byte
	for _, o := range []Options{{Scrub: true, Addresses: true}, {Scrub: true, Dark: true}} {
		images = append(images, MapSVG(Map{Devices: ds, Links: []Link{{A: "a", B: "b", Source: "fdb", SpeedMbps: 10000},
			{A: "a", B: "b", Source: "manual", Down: true}}}, sc, o)...)
		images = append(images, CardSVG(Stats{Devices: 2, Guests: 3, Services: 4, Links: 2, FastLinks: 1, Uptime: &up, Watts: &watts}, o)...)
		images = append(images, RackSVG(Rack{Index: 1, Units: 6, Width: 19, Items: []RackItem{
			{Kind: "switch", DeviceID: "a", Position: 1, Height: 1}, {Kind: "patch", Position: 2, Height: 1}}}, sc, o)...)
	}
	said := regexp.MustCompile(`[a-z]+…`).ReplaceAllString(strings.ToLower(string(images)), "") // cut-off words aren't words
	words := regexp.MustCompile(`[a-z]{3,}(?:-[a-z]{2,})*`).FindAllString(said, -1)
	slices.Sort(words)
	if words = slices.Compact(words); len(words) < 30 || !slices.Contains(words, "rackward") {
		t.Fatalf("the images say too little to prove anything: %v", words)
	}
	for _, name := range append(words, "Rackward") {
		g := NewGuard(Secrets{Words: []string{name}}, Allowed(ds), sc.FakeIPs())
		if leaks := g.Check(images); len(leaks) > 0 {
			t.Errorf("a device named %q blocks the pictures: %v", name, leaks)
		}
	}
	// Names that only contain such a word, or are part of one, are still found.
	for name, shown := range map[string]string{
		"rackward-jane":  "<text>rackward-jane</text>",
		"janes-network":  "<text>janes-network</text>",
		"connect":        "<text>connect</text>", // part of "connections"
		"jane.rackward":  "<title>jane.rackward</title>",
		"Jane's uptime":  "<text>Jane&#39;s uptime</text>",
		"my power draws": "<text>my power draws</text>",
	} {
		g := NewGuard(Secrets{Words: []string{name}}, nil, nil)
		if leaks := g.Check([]byte(shown)); len(leaks) == 0 {
			t.Errorf("%q shown but not found", name)
		}
	}
}
