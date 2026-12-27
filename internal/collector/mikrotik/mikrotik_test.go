package mikrotik

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// SYNTHETIC fixtures (see testdata/mikrotik/synthetic-7/README.md): the lab
// switch ran SwitchOS during M1. Replace with a scrubbed recording.
const fixtures = "../../../testdata/mikrotik/synthetic-7"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParse(t *testing.T) {
	snap, err := Parse("rt", "10.0.1.103", load(t))
	if err != nil {
		t.Fatal(err)
	}
	d := snap.Devices[slices.IndexFunc(snap.Devices, func(d model.Device) bool { return d.Key == "self" })]
	if d.Kind != model.KindSwitch || d.Model != "CRS317-1G-16S+" || d.OS != "RouterOS" || d.OSVersion != "7.20.4" ||
		d.MgmtIP != "10.0.1.103" || d.Serial != "SN-FAKE-0007" || len(d.MACs) != 1 {
		t.Errorf("device = %+v", d)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.Name] = i
	}
	if p := ifs["ether1"]; p.PortIndex != 1 || p.Kind != model.IfRJ45 {
		t.Errorf("ether1 = %+v", p)
	}
	if p := ifs["sfp-sfpplus16"]; p.PortIndex != 17 || p.Kind != model.IfSFPPlus || !p.OperUp {
		t.Errorf("sfp-sfpplus16 = %+v", p)
	}
	if p := ifs["sfp-sfpplus13"]; p.BondParent != "bond-srv1" || p.LACPPartner != "02:00:00:00:00:06" || p.LACPPartnerPort != 2 {
		t.Errorf("sfp-sfpplus13 = %+v", p)
	}
	if p := ifs["sfp-sfpplus15"]; p.Label != "label-01" {
		t.Errorf("comment should be the label: %+v", p)
	}
	if ifs["bond-srv1"].Kind != model.IfBond || ifs["bridge"].Kind != model.IfBridge {
		t.Error("bond / bridge kinds")
	}
	for _, e := range snap.FDB {
		if e.MAC == "02:00:00:00:00:42" || strings.HasPrefix(e.MAC, "02:00:00:aa:01:") {
			t.Errorf("own (local) MAC in FDB: %+v", e)
		}
	}
	// ip/neighbor "interface" lists member, bond and bridge: the member wins.
	got := map[string]string{}
	for _, n := range snap.Neighbors {
		got[n.LocalPort] = n.PortID
	}
	if got["sfp-sfpplus13"] != "eno6" || got["sfp-sfpplus14"] != "eno5" || got["sfp-sfpplus16"] != "Port 25" {
		t.Errorf("neighbours = %v", got)
	}
}

func TestNaturalOrder(t *testing.T) {
	in := []string{"sfp-sfpplus10", "sfp-sfpplus2", "ether2", "sfp-sfpplus1", "ether10", "ether1", "qsfpplus1-1"}
	sort.Slice(in, func(i, j int) bool { return naturalLess(in[i], in[j]) })
	want := "ether1 ether2 ether10 qsfpplus1-1 sfp-sfpplus1 sfp-sfpplus2 sfp-sfpplus10"
	if got := strings.Join(in, " "); got != want {
		t.Errorf("got %s", got)
	}
}

// End to end: basic auth, GETs, and the one allow-listed read-only command.
func TestCollect(t *testing.T) {
	raw := load(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "rackward" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/rest/")
		if r.Method == http.MethodPost {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if p != "interface/bonding/monitor-slaves" {
				t.Errorf("unexpected POST %s", r.URL.Path)
			}
			_, _ = w.Write(raw[MonitorFile(body["bond"])])
			return
		}
		b, ok := raw[p+".json"]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c, err := New(config.MikroTik{Common: config.Common{Name: "rt", URL: srv.URL, Insecure: true}, Username: "rackward", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	partners := 0
	for _, i := range snap.Interfaces {
		if i.LACPPartner != "" {
			partners++
		}
	}
	if partners != 4 || len(snap.Warnings) != 0 {
		t.Errorf("LACP partners %d, warnings %v", partners, snap.Warnings)
	}
}

// M16: bridge VLAN filtering (synthetic fixtures).
func TestBridgeVLANs(t *testing.T) {
	snap, err := Parse("rt", "10.0.1.103", load(t))
	if err != nil {
		t.Fatal(err)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.Name] = i
	}
	for _, c := range []struct {
		name   string
		native int
		tagged []int
	}{
		{"ether1", 60, nil},
		{"bond-srv1", 1, []int{10, 40}},
		{"sfp-sfpplus13", 1, []int{10, 40}}, // a member of bond-srv1
		{"sfp-sfpplus15", 1, nil},
		{"sfp-sfpplus16", 0, []int{10, 40, 50, 51, 60}},
		{"sfp-sfpplus1", 0, nil}, // not on the bridge
	} {
		i := ifs[c.name]
		if i.NativeVLAN != c.native || !slices.Equal(i.TaggedVLANs, c.tagged) || i.VLANAll {
			t.Errorf("%s: native %d tagged %v all %v", c.name, i.NativeVLAN, i.TaggedVLANs, i.VLANAll)
		}
	}
	got := portVLANs([]Bridge{{Name: "br", VLANFiltering: "false"}}, []BridgePort{{Interface: "ether2", Bridge: "br"}}, nil)
	if v := got["ether2"]; !v.all || v.native != 1 {
		t.Errorf("a bridge without VLAN filtering passes every tag: %+v", v)
	}
	if ids := vlanIDs("10, 20-22,x,5000"); !slices.Equal(ids, []int{10, 20, 21, 22}) {
		t.Errorf("vlanIDs %v", ids)
	}
}
