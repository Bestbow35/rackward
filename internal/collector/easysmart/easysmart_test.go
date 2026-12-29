package easysmart

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Pages in the exact layout of TP-Link's V3 firmware (format strings in
// TL-SG108Ev3_en_1.0.0_[20171214-rel70905]_up.bin), values invented.
const (
	systemPage = "<!DOCTYPE html>\n<script>\nvar info_ds = {\ndescriStr:[\n\"Ann's \"desk\", 1]\"\n],\nmacStr:[\n\"02:00:00:00:01:08\"\n],\nipStr:[\n\"10.0.0.8\"\n],\n" +
		"netmaskStr:[\n\"255.255.255.0\"\n],\ngatewayStr:[\n\"10.0.0.1\"\n],\nfirmwareStr:[\n\"1.0.0 Build 20171214 Rel.70905\"\n],\nhardwareStr:[\n\"TL-SG108E 3.0\"\n]\n};\nvar tip = \"\";\n</script>\n <head> </head>"
	// Port 1 gigabit, 2 100M, 3 no link, 4 switched off, 5+6 LAG1, 7 an unknown speed code, 8 10M. Two trailing zeros, as the firmware writes.
	portPage = "<!DOCTYPE html>\n<script>\nvar max_port_num = 8;\nvar port_middle_num  = 16;\nvar all_info = {\nstate:[1,1,1,0,1,1,1,1,0,0],\ntrunk_info:[0,0,0,0,1,1,0,0,0,0],\n" +
		"spd_cfg:[1,1,1,1,1,1,1,1,0,0],\nspd_act:[6,5,0,6,6,6,9,2,0,0],\nfc_cfg:[0,0,0,0,0,0,0,0,0,0],\nfc_act:[0,0,0,0,0,0,0,0,0,0]\n};\nvar tip = \"\";\n</script>\n"
	// VLAN 1 untagged on all but 2; VLAN 20 tagged on 1, 5, 6, untagged on 2; VLAN 30 tagged on 1.
	vlanPage = "<!DOCTYPE html>\n<script>\nvar qvlan_ds = {\nstate:1,\nportNum:8,\nvids:[\n1,20,30\n],\ncount:3,\nmaxVids:32,\nnames:[\n'Default','iot','guest'\n],\n" +
		"tagMbrs:[\n0x0,0x31,0x1\n],\nuntagMbrs:[\n0xFD,0x2,0x0\n],\nlagIds:[\n0,0,0,0,1,1,0,0\n],\nlagMbrs:[\n0,0x30\n]\n};\nvar tip = \"\";\n</script>\n"
	pvidPage  = "<!DOCTYPE html>\n<script>\nvar pvid_ds = {\nstate:1,\nportNum:8,\nvids:[\n1,20,30\n],\ncount:3,\npvids:[\n1,20,1,1,1,1,1,1\n],\nmbrs:[\n0xFD,0x33,0x1\n],\nlagIds:[\n0\n],\nlagMbrs:[\n0\n]\n};\n</script>\n"
	loginPage = "<script>\nvar logonInfo = new Array(\n%d,\n0,0);\nvar g_Lan = 1;\nvar g_year=2017;\n</script>\n <head></head>"
)

// fake is a switch: sessions are the client's address, no cookie.
type fake struct {
	mu       sync.Mutex
	password string // default s3cret
	e        bool   // refuse with 401, as the SG108E does; the SG108PE says 200
	forms    []string
	errType  int
	onLogin  func()
	pages    map[string]string
	loggedIn bool
	seen     []string
}

func newFake() *fake {
	return &fake{pages: map[string]string{"/SystemInfoRpm.htm": systemPage, "/PortSettingRpm.htm": portPage,
		"/Vlan8021QRpm.htm": vlanPage, "/Vlan8021QPvidRpm.htm": pvidPage}}
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, r.Method+" "+r.URL.RequestURI())
	switch p := r.URL.Path; {
	case p == "/logon.cgi" && r.Method == http.MethodPost:
		b, _ := io.ReadAll(r.Body)
		f.forms = append(f.forms, string(b))
		code := f.errType
		if code == 0 && string(b) != "username=admin&password="+cmp.Or(f.password, "s3cret")+"&cpassword=&logon=Login" {
			code = 1
		}
		f.loggedIn = code == 0
		if f.onLogin != nil {
			f.onLogin()
		}
		if f.e && code != 0 {
			w.WriteHeader(http.StatusUnauthorized)
		}
		_, _ = fmt.Fprintf(w, loginPage, code)
	case p == "/Logout.htm":
		f.loggedIn = false
		_, _ = fmt.Fprintf(w, loginPage, 0)
	case !f.loggedIn:
		if f.e {
			w.WriteHeader(http.StatusUnauthorized)
		}
		_, _ = fmt.Fprintf(w, loginPage, 5)
	case f.pages[p] != "":
		_, _ = w.Write([]byte(f.pages[p]))
	default:
		http.NotFound(w, r)
	}
}

func start(t *testing.T, f *fake, password string) *Collector {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(config.EasySmart{Common: config.Common{Name: "desk", URL: srv.URL + "/"}, Username: "admin", Password: password}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCollect(t *testing.T) {
	f := newFake()
	s, err := start(t, f, "s3cret").Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// These switches change settings with GET, so every request is checked.
	want := []string{"POST /logon.cgi", "GET /SystemInfoRpm.htm", "GET /PortSettingRpm.htm", "GET /Vlan8021QRpm.htm", "GET /Vlan8021QPvidRpm.htm", "GET /Logout.htm"}
	if !slices.Equal(f.seen, want) {
		t.Errorf("requests = %q", f.seen)
	}
	d := s.Devices[0]
	if d.Name != `Ann's "desk", 1]` || d.Vendor != "TP-Link" || d.Model != "TL-SG108E" || d.OSVersion != "1.0.0 Build 20171214 Rel.70905" ||
		d.MgmtIP != "10.0.0.8" || !slices.Equal(d.MACs, []string{"02:00:00:00:01:08"}) || d.Kind != model.KindSwitch {
		t.Errorf("device = %+v", d)
	}
	var got []string
	for _, i := range s.Interfaces {
		got = append(got, fmt.Sprintf("%s up=%v %d bond=%s vlan=%d%v", i.Name, i.OperUp, i.SpeedMbps, i.BondParent, i.NativeVLAN, i.TaggedVLANs))
	}
	slices.Sort(got)
	ports := []string{
		"LAG1 up=true 0 bond= vlan=1[20]",
		"Port1 up=true 1000 bond= vlan=1[20 30]", "Port2 up=true 100 bond= vlan=20[]", "Port3 up=false 0 bond= vlan=1[]", "Port4 up=false 0 bond= vlan=1[]",
		"Port5 up=true 1000 bond=LAG1 vlan=1[20]", "Port6 up=true 1000 bond=LAG1 vlan=1[20]", "Port7 up=true 0 bond= vlan=1[]", "Port8 up=true 10 bond= vlan=1[]",
	}
	if !slices.Equal(got, ports) {
		t.Errorf("ports:\n got %q\nwant %q", got, ports)
	}
	if len(s.FDB) != 0 || !slices.ContainsFunc(s.Warnings, func(w string) bool { return strings.Contains(w, "MAC table") }) {
		t.Errorf("fdb %v, warnings %q", s.FDB, s.Warnings)
	}
}

func TestLoginRefused(t *testing.T) {
	for code, want := range map[int]string{1: "refused the user name or password", 2: "not allowed", 3: "too many", 4: "too many", 6: "new password", 9: "9"} {
		for _, e := range []bool{false, true} {
			f := newFake()
			f.errType, f.e = code, e
			_, err := start(t, f, "s3cret").Fetch(context.Background())
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "s3cret") {
				t.Errorf("errType %d, 401 %v: %v", code, e, err)
			}
			if len(f.seen) != 1 {
				t.Errorf("errType %d: went on with %q", code, f.seen)
			}
		}
	}
}

// The sign-in page takes 16 characters, so a browser sends no more of a longer password.
func TestLongPassword(t *testing.T) {
	for stored, tries := range map[string]int{"0123456789abcdef": 2, "0123456789abcdefXYZ": 1} { // cut off by the switch, or kept whole
		f := newFake()
		f.password = stored
		if _, err := start(t, f, "0123456789abcdefXYZ").Fetch(context.Background()); err != nil || len(f.forms) != tries {
			t.Errorf("%s: %v after %d tries", stored, err, len(f.forms))
		}
	}
}

// Whatever goes wrong after signing in, the session isn't left open.
func TestLogsOutAfterAnError(t *testing.T) {
	f := newFake()
	f.pages["/PortSettingRpm.htm"] = "<html>something else</html>"
	if _, err := start(t, f, "s3cret").Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "PortSettingRpm.htm") {
		t.Errorf("err = %v", err)
	}
	if f.loggedIn {
		t.Error("still logged in")
	}
	f = newFake()
	f.pages["/PortSettingRpm.htm"] = fmt.Sprintf(loginPage, 5) // someone else logged this address out
	f.e = true
	if _, err := start(t, f, "s3cret").Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "signed Rackward out") {
		t.Errorf("err = %v", err)
	}
}

// The switch took the sign-in, but its answer got lost: sign out all the same.
func TestLogsOutWhenTheAnswerIsLost(t *testing.T) {
	f := newFake()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.onLogin = func() { cancel(); panic(http.ErrAbortHandler) }
	if _, err := start(t, f, "s3cret").Fetch(ctx); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("err = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if want := []string{"POST /logon.cgi", "GET /Logout.htm"}; !slices.Equal(f.seen, want) || f.loggedIn {
		t.Errorf("asked for %q, signed in: %v", f.seen, f.loggedIn)
	}
}

func TestVLANs(t *testing.T) {
	// 802.1Q off: whatever the pages still hold says nothing.
	f := newFake()
	f.pages["/Vlan8021QRpm.htm"] = strings.Replace(vlanPage, "state:1", "state:0", 1)
	s, err := start(t, f, "s3cret").Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range s.Interfaces {
		if i.NativeVLAN != 0 || len(i.TaggedVLANs) != 0 {
			t.Errorf("%+v", i)
		}
	}
	// A VLAN page that can't be read costs the VLANs, not the switch.
	f = newFake()
	delete(f.pages, "/Vlan8021QPvidRpm.htm")
	s, err = start(t, f, "s3cret").Collect(context.Background())
	if err != nil || len(s.Interfaces) != 9 {
		t.Fatalf("%v, %+v", err, s)
	}
	if !slices.ContainsFunc(s.Warnings, func(w string) bool { return strings.Contains(w, "Vlan8021QPvidRpm.htm") }) {
		t.Errorf("warnings = %q", s.Warnings)
	}
}

func TestBadPages(t *testing.T) {
	for _, page := range []string{"var all_info = {", "var all_info = {a:[1,", "var all_info = {a:[1}", `var all_info = {a:"x`, "var all_info = {:1}", "var all_info = {a:0xZZ}", "all_info",
		"var all_info = " + strings.Repeat("[", 30<<20), "var all_info = " + strings.Repeat("{a:", 10<<20)} {
		if v, err := jsVar(page, "all_info"); err == nil {
			t.Errorf("%.40q = %v", page, v)
		}
	}
	if v, err := jsVar("var n = {a:[\n'x',\n\"y\",\n\"it's\"\n],b:-1};", "n"); err != nil || fmt.Sprint(v) != "map[a:[x y it's] b:-1]" {
		t.Errorf("one item a line: %v, %v", v, err)
	}
	// Fewer values than ports: an error, not a crash or a made-up port.
	f := newFake()
	f.pages["/PortSettingRpm.htm"] = strings.Replace(portPage, "max_port_num = 8", "max_port_num = 48", 1)
	if _, err := start(t, f, "s3cret").Collect(context.Background()); err == nil {
		t.Error("48 ports from 10 values")
	}
}

func fixture(t *testing.T, dir string) *collector.Snapshot {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/easysmart/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse("desk", raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A real TL-SG108PE V3 (scrubbed), 2026-12-28.
func TestRecordedSG108PE(t *testing.T) {
	s := fixture(t, "sg108pe-v3")
	if d := s.Devices[0]; d.Model != "TL-SG108PE" || d.OSVersion != "1.0.0 Build 20200415 Rel.54962" || len(d.MACs) != 1 || d.MgmtIP == "" || !s.NoMACTable || s.Gateway != "10.0.1.1" {
		t.Errorf("device = %+v", d)
	}
	var got []string
	for _, i := range s.Interfaces {
		got = append(got, fmt.Sprintf("%s %v %d %d%v", i.Name, i.OperUp, i.SpeedMbps, i.NativeVLAN, i.TaggedVLANs))
	}
	want := []string{"Port1 true 1000 1[30 40 50 100]", "Port2 true 100 1[30]", "Port3 false 0 1[]", "Port4 true 1000 1[30 40 100]",
		"Port5 false 0 30[40 100]", "Port6 false 0 30[]", "Port7 false 0 30[]", "Port8 true 1000 1[30 40 50 100]"}
	if !slices.Equal(got, want) {
		t.Errorf("ports:\n got %q\nwant %q", got, want)
	}
}

// A real TL-SG108E V3 (scrubbed), December 2026.
func TestRecordedSG108E(t *testing.T) {
	s := fixture(t, "sg108e-v3")
	if d := s.Devices[0]; d.Model != "TL-SG108E" || d.OSVersion != "1.0.0 Build 20171214 Rel.70905" || len(d.MACs) != 1 || d.MgmtIP == "" {
		t.Errorf("device = %+v", d)
	}
	var got []string
	for _, i := range s.Interfaces {
		got = append(got, fmt.Sprintf("%v %d %d%v", i.OperUp, i.SpeedMbps, i.NativeVLAN, i.TaggedVLANs))
	}
	want := []string{"true 1000 1[30 40 50 100]", "true 1000 100[]", "true 1000 100[]", "false 0 100[]", "false 0 100[]", "false 0 1[]", "false 0 1[]", "false 0 30[]"}
	if !slices.Equal(got, want) {
		t.Errorf("ports:\n got %q\nwant %q", got, want)
	}
}

func TestSyntheticSG108E(t *testing.T) {
	if s := fixture(t, "synthetic-sg108e-v3"); s.Devices[0].Model != "TL-SG108E" || len(s.Interfaces) != 9 {
		t.Errorf("%+v", s)
	}
}
