package swos

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/swos/2.18"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The scrubber relies on Parse+Encode being lossless.
func TestBFormatRoundTrip(t *testing.T) {
	for f, b := range load(t) {
		parse, encode := ParseB, func(v *Value) []byte { return v.Encode() }
		if f == FileBackup {
			parse, encode = ParseBackup, EncodeBackup
		}
		v, err := parse(b)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if got := encode(&v); !bytes.Equal(got, bytes.TrimSpace(b)) {
			t.Errorf("%s: round trip differs\n got %.120s\nwant %.120s", f, got, b)
		}
	}
}

func TestBFormatValues(t *testing.T) {
	v, err := ParseB([]byte(`{ip:0x0e01000a,nm:['53465031','4d474d54'],mac:'020000000001',t:0xffffff80,n:[]}`))
	if err != nil {
		t.Fatal(err)
	}
	get := func(k string) *Value { x, _ := v.Get(k); return x }
	if got := get("ip").IPv4LE(); got != "10.0.1.14" {
		t.Errorf("ip = %s", got)
	}
	if got := get("nm").Items[1].Text(); got != "MGMT" {
		t.Errorf("nm[1] = %q", got)
	}
	if got := get("mac").MAC(); got != "02:00:00:00:00:01" {
		t.Errorf("mac = %s", got)
	}
	if got := get("t").Signed32(); got != -128 {
		t.Errorf("t = %d", got)
	}
	for _, bad := range []string{`{a:}`, `{a:'zz'}`, `{a:0x1`, `[1,]x`, `{'a':1}`} {
		if _, err := ParseB([]byte(bad)); err == nil {
			t.Errorf("ParseB(%q) accepted", bad)
		}
	}
}

func TestParse(t *testing.T) {
	snap, err := Parse("sw", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) != 1 {
		t.Fatalf("devices = %d", len(snap.Devices))
	}
	d := snap.Devices[0]
	if d.Model != "CRS317-1G-16S+" || d.OS != "SwOS" || d.OSVersion != "2.18" || d.Kind != model.KindSwitch {
		t.Errorf("device = %+v", d)
	}
	if d.MgmtIP != "10.0.1.103" || len(d.MACs) != 1 || d.MACs[0] != "02:00:00:00:00:42" || !strings.HasPrefix(d.Serial, "SN-FAKE-") {
		t.Errorf("identity = ip %s macs %v serial %s", d.MgmtIP, d.MACs, d.Serial)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.Name] = i
	}
	if len(ifs) != 19 { // 17 ports + LAG1 + LAG2
		t.Errorf("interfaces = %d", len(ifs))
	}
	p13 := ifs["Port13"]
	if p13.Kind != model.IfSFP || !p13.OperUp || p13.SpeedMbps != 10000 || p13.BondParent != "LAG2" ||
		p13.LACPPartner != "02:00:00:00:00:06" || p13.PortIndex != 13 {
		t.Errorf("Port13 = %+v", p13)
	}
	if p := ifs["Port17"]; p.Kind != model.IfRJ45 || p.OperUp || p.Label != "MGMT" {
		t.Errorf("Port17 = %+v", p)
	}
	if p := ifs["Port1"]; p.OperUp || p.SpeedMbps != 0 {
		t.Errorf("Port1 (no link) = %+v", p)
	}
	if l := ifs["LAG2"]; l.Kind != model.IfBond || !l.OperUp {
		t.Errorf("LAG2 = %+v", l)
	}
	if dom := ifs["Port10"].DOM; dom == nil || dom.Part != "UACC-CM-RJ45-MG" || dom.TempC != nil {
		t.Errorf("Port10 DOM = %+v", dom)
	}
	perPort := map[string]int{}
	for _, e := range snap.FDB {
		perPort[e.Port]++
	}
	if perPort["Port15"] != 1 || perPort["LAG1"] != 1 || perPort["LAG2"] == 0 || perPort["Port16"] < 40 {
		t.Errorf("FDB per port = %v", perPort)
	}
	if len(snap.Neighbors) != 0 {
		t.Errorf("SwitchOS has no LLDP, got %d neighbours", len(snap.Neighbors))
	}
}

func TestParseErrorsNameFileAndVersion(t *testing.T) {
	raw := load(t)
	raw["link.b"] = []byte(`{spd:[0x03,`)
	_, err := Parse("sw", raw)
	if err == nil || !strings.Contains(err.Error(), "2.18") || !strings.Contains(err.Error(), "link.b") {
		t.Errorf("err = %v", err)
	}
	raw = load(t)
	delete(raw, "lacp.b")
	snap, err := Parse("sw", raw)
	if err != nil || len(snap.Warnings) == 0 {
		t.Errorf("missing lacp.b should only warn: %v %v", err, snap)
	}
}

// End to end against a fake switch: digest auth, GET only, "!dhost.b" path.
func TestCollect(t *testing.T) {
	files := map[string][]byte{}
	for _, f := range []string{"sys.b", "link.b", "dhost.b", "lacp.b", "sfp.b"} {
		b, err := os.ReadFile(filepath.Join(fixtures, f))
		if err != nil {
			t.Fatal(err)
		}
		if f == "dhost.b" {
			f = "!dhost.b"
		}
		files["/"+f] = b
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("SwitchOS must only ever see GET, got %s %s", r.Method, r.URL.Path)
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Digest ") {
			w.Header().Set("WWW-Authenticate", `Digest realm="CRS317", qop="auth", nonce="n0nce"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, ok := files[r.URL.Path]
		if !ok {
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c, err := New(config.SwOS{Common: config.Common{Name: "sw", URL: srv.URL}, Username: "admin", Password: "x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.FDB) == 0 || len(snap.Interfaces) != 19 {
		t.Errorf("fdb %d interfaces %d", len(snap.FDB), len(snap.Interfaces))
	}
}

// M16: port VLANs from fwd.b + vlan.b. The lab's table is empty (every port
// optional, PVID 1); a synthetic table covers members, modes and filters.
func TestVLANs(t *testing.T) {
	snap, err := Parse("sw", load(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range snap.Interfaces {
		if i.NativeVLAN != 1 || len(i.TaggedVLANs) != 0 || !i.VLANAll {
			t.Errorf("lab %s: native %d tagged %v all %v", i.Name, i.NativeVLAN, i.TaggedVLANs, i.VLANAll)
		}
	}

	raw := load(t)
	// Port1 enabled PVID 10, member of 10 + 20; Port2 strict, only tagged, member of 20 + 30;
	// Port3 optional, only untagged; Port4 disabled.
	raw["fwd.b"] = []byte(`{vlan:[0x02,0x03,0x01,0x00],vlni:[0x00,0x01,0x02,0x00],dvid:[0x000a,0x0001,0x0014,0x0001]}`)
	raw["vlan.b"] = []byte(`[{vid:0x000a,mbr:0x00000001},{vid:0x0014,mbr:0x00000007},{vid:0x001e,mbr:0x00000002}]`)
	snap, err = Parse("sw", raw)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		got[i.Name] = i
	}
	for _, c := range []struct {
		port   string
		native int
		tagged []int
		all    bool
	}{
		{"Port1", 10, []int{20}, false},
		{"Port2", 0, []int{20, 30}, false},
		{"Port3", 20, nil, false},
		{"Port4", 1, nil, true},
	} {
		i := got[c.port]
		if i.NativeVLAN != c.native || !slices.Equal(i.TaggedVLANs, c.tagged) || i.VLANAll != c.all {
			t.Errorf("%s: native %d tagged %v all %v", c.port, i.NativeVLAN, i.TaggedVLANs, i.VLANAll)
		}
	}
	if i := got["Port5"]; i.NativeVLAN != 0 || i.VLANAll {
		t.Errorf("a port fwd.b doesn't list has no VLANs: %+v", i)
	}
}
