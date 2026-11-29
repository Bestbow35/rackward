package scrub

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/swos"
)

// Inputs use "real-looking" values that are themselves documentation ranges
// or locally-administered MACs; nothing here is from a real network.

func TestMACAllEncodings(t *testing.T) {
	m := NewMap()
	in := `a 0A:00:27:12:34:56 b 0a-00-27-12-34-56 c 0a0027123456 d enx0a0027123456 e 0A0027123456`
	m.CollectText(in)
	out := m.Text(in)
	if strings.Contains(strings.ToLower(out), "0a0027123456") || strings.Contains(strings.ToLower(out), "0a:00:27") ||
		strings.Contains(strings.ToLower(out), "0a-00-27") {
		t.Errorf("real MAC survived: %s", out)
	}
	if !strings.Contains(out, "02:00:00:00:00:01") || !strings.Contains(out, "enx020000000001") ||
		!strings.Contains(out, "02-00-00-00-00-01") || !strings.Contains(out, "020000000001") {
		t.Errorf("fakes not applied consistently: %s", out)
	}
	if m.MAC("0a:00:27:12:34:56") != "02:00:00:00:00:01" {
		t.Error("mapping not stable")
	}
}

func TestIPMapping(t *testing.T) {
	m := NewMap()
	a, b := m.IP("192.168.77.3"), m.IP("192.168.77.200")
	if !strings.HasPrefix(a, "10.") || a[:strings.LastIndex(a, ".")] != b[:strings.LastIndex(b, ".")] || a == b {
		t.Errorf("private /24 not preserved: %s %s", a, b)
	}
	if strings.HasSuffix(a, ".3") || strings.HasSuffix(b, ".200") {
		t.Errorf("the real last number shows: %s %s", a, b)
	}
	if m.IP("192.168.77.3") != a {
		t.Error("mapping not stable")
	}
	if gw := m.IP("192.168.77.1"); !strings.HasSuffix(gw, ".1") || gw[:strings.LastIndex(gw, ".")] != a[:strings.LastIndex(a, ".")] {
		t.Errorf("a gateway keeps .1: %s", gw)
	}
	// Even when .10 is the real number, it isn't handed back.
	if x := NewMap().IP("192.168.78.10"); strings.HasSuffix(x, ".10") {
		t.Errorf("real .10 → %s", x)
	}
	if p := m.IP("198.51.100.7"); !strings.HasPrefix(p, "10.250.") {
		t.Errorf("public → %s", p)
	}
	if m.IP("255.255.255.0") != "255.255.255.0" || m.IP("127.0.0.1") != "127.0.0.1" {
		t.Error("netmask / loopback must be kept")
	}
	if v6 := m.IP("fe80::800:27ff:fe12:3456"); v6 != "fe80::1" {
		t.Errorf("EUI-64 link-local → %s", v6)
	}
	// Text maps whole addresses, never a prefix of a longer one.
	m.IP("10.9.9.1")
	if out := m.Text("x 10.9.9.15 y"); out != "x "+m.IPv4["10.9.9.15"]+" y" {
		t.Errorf("Text = %q", out)
	}
}

func TestStructTags(t *testing.T) {
	type inner struct {
		Name  string `scrub:"name"`
		Label string `scrub:"label"`
	}
	v := struct {
		Serial string `scrub:"serial"`
		Items  []inner
		Groups map[string][]inner
		Keep   string
	}{
		Serial: "ABC123", Items: []inner{{"office-switch", "Uplink to closet"}, {"x", "SFP+ 1"}},
		Groups: map[string][]inner{"g": {{Name: "office-switch"}}}, Keep: "CRS317-1G-16S+",
	}
	m := NewMap()
	m.Struct(&v)
	if v.Serial != "SN-FAKE-0001" || v.Items[0].Name != "dev-01" || v.Groups["g"][0].Name != "dev-01" ||
		v.Items[0].Label != "label-01" || v.Items[1].Label != "SFP+ 1" || v.Keep != "CRS317-1G-16S+" {
		t.Errorf("got %+v", v)
	}
}

func TestSwOSAndLeakCheck(t *testing.T) {
	// identity "office-sw", serial "ABC123", MAC 0a:00:27:00:00:01, cip 192.0.2.10 (LE).
	sys := `{cip:0x0a0200c0,mac:'0a0027000001',brd:'4352533331372d31472d3136532b',sid:'414243313233',id:'6f66666963652d7377'}`
	m := NewMap()
	out, skipped, err := m.Files(swos.Kind, collector.Raw{"sys.b": []byte(sys), "_missing.txt": []byte("x")})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 {
		t.Errorf("non-.b file must be skipped: %v", skipped)
	}
	if leaks := m.Leaks(out); len(leaks) != 0 {
		t.Errorf("leaks after scrub: %v\n%s", leaks, out["sys.b"])
	}
	v, err := swos.ParseB(out["sys.b"])
	if err != nil {
		t.Fatal(err)
	}
	f := func(k string) *swos.Value { x, _ := v.Get(k); return x }
	if f("brd").Text() != "CRS317-1G-16S+" || f("id").Text() != "dev-01" || f("sid").Text() != "SN-FAKE-0001" ||
		f("mac").MAC() != "02:00:00:00:00:01" || !strings.HasPrefix(f("cip").IPv4LE(), "10.250.") {
		t.Errorf("scrubbed sys.b: %s", out["sys.b"])
	}
	// The unscrubbed input must be caught in every encoding.
	leaks := m.Leaks(collector.Raw{"sys.b": []byte(sys)})
	for _, want := range []string{"MAC", "IPv4", "serial", "name office-sw (hex-encoded)"} {
		if !strings.Contains(strings.Join(leaks, "\n"), want) {
			t.Errorf("leak check missed %s: %v", want, leaks)
		}
	}
}

func TestUnknownJSONFilesDropped(t *testing.T) {
	m := NewMap()
	out, skipped, err := m.Files("unifi", collector.Raw{
		"stat/device.json": []byte(`{"meta":{"rc":"ok"},"data":[{"mac":"0a:00:27:00:00:09","name":"office","geo_info":{"city":"X"},"state":1}]}`),
		"stat/admin.json":  []byte(`{"data":[{"email":"someone@example.com"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 || skipped[0] != "stat/admin.json" {
		t.Errorf("skipped = %v", skipped)
	}
	s := string(out["stat/device.json"])
	if strings.Contains(s, "geo_info") || strings.Contains(s, "office") || !strings.Contains(s, "dev-01") {
		t.Errorf("not pruned/scrubbed: %s", s)
	}
}

func TestRecordIDsReplaced(t *testing.T) {
	m := NewMap()
	in := `{"a":"3b1c9a52-7d4e-4f0a-9c11-2ab3cd45ef67","b":"keyid:1a2b3c4d5e6f7a8b","c":"5f1e2d3c4b5a69788796a5b4","d":"3B1C9A52-7D4E-4F0A-9C11-2AB3CD45EF67"}`
	m.CollectText(in)
	out := m.Text(in)
	for _, real := range []string{"3b1c9a52", "3B1C9A52", "1a2b3c4d5e6f7a8b", "5f1e2d3c4b5a"} {
		if strings.Contains(out, real) {
			t.Errorf("real ID survived (%s): %s", real, out)
		}
	}
	if len(m.IDs) != 3 || m.Text(out) != out {
		t.Errorf("one fake per ID, and fakes stay as they are: %v\n%s", m.IDs, out)
	}
	if leaks := m.Leaks(collector.Raw{"x.json": []byte(in)}); len(leaks) == 0 {
		t.Error("leak check missed the real IDs")
	}
}
