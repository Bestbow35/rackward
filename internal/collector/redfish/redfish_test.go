package redfish

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixture = "../../../testdata/redfish/synthetic-idrac9"

func check(t *testing.T, s *collector.Snapshot) {
	t.Helper()
	if len(s.Devices) != 1 || len(s.Power) != 1 {
		t.Fatalf("devices %d power %d", len(s.Devices), len(s.Power))
	}
	d, p := s.Devices[0], s.Power[0]
	if d.Kind != model.KindServer || d.Vendor != "Dell" || d.Model != "PowerEdge R740xd2" || d.Name != "nas-01" ||
		d.Status != model.StatusUp || len(d.MACs) != 2 || d.Serial != "" || s.SerialHints[d.Key] != "CNFAKE0000000001" {
		t.Errorf("device: %+v", d)
	}
	if *p.Watts != 312 || *p.TempC != 23 || p.Kind != model.PowerServer || p.Name != "System.Embedded.1" {
		t.Errorf("power: %+v", p)
	}
	got := map[string]model.HealthStatus{}
	for _, h := range s.Health {
		got[string(h.Kind)+"/"+h.Name] = h.Status
	}
	want := map[string]model.HealthStatus{
		"psu/PS1 Status": model.HealthOK, "psu/PS2 Status": model.HealthDegraded,
		"sensor/System Board Inlet Temp": model.HealthOK, "sensor/CPU1 Temp": model.HealthWarning,
		"sensor/System Board Fan1A": model.HealthOK, "sensor/System Board Fan2A": model.HealthDegraded,
	}
	if len(got) != len(want) {
		t.Errorf("health: %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s, want %s", k, got[k], v)
		}
	}
}

func TestOptionalSystemSerial(t *testing.T) {
	raw := collector.Raw{
		File("/redfish/v1"): []byte(`{"Systems":{"@odata.id":"/systems"}}`),
		File("/systems"):    []byte(`{"Members":[{"@odata.id":"/1"},{"@odata.id":"/2"}]}`),
		File("/1"):          []byte(`{"Id":"1","SerialNumber":" SN-FAKE-0001 "}`),
	}
	for _, other := range []string{`{}`, `{"SerialNumber":null}`, `{"SerialNumber":"  "}`, `{"SerialNumber":42}`} {
		raw[File("/2")] = []byte(other)
		s, err := Parse("r", raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Devices) != 2 || len(s.SerialHints) != 1 || s.SerialHints["system/1"] != "SN-FAKE-0001" {
			t.Errorf("second system %s: devices %d hints %v", other, len(s.Devices), s.SerialHints)
		}
	}
}

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw(fixture)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse("r", raw)
	if err != nil {
		t.Fatal(err)
	}
	check(t, s)
}

// A fake controller serving the fixture: only authenticated GETs under
// /redfish/v1 arrive, and the result matches the parse of the files.
func TestFetch(t *testing.T) {
	raw, _ := collector.ReadRaw(fixture)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); r.URL.Path != "/redfish/v1" && (!ok || u != "ro" || p != "pw") { // the root is open, like a real BMC
			w.WriteHeader(401)
			return
		}
		if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/redfish/v1") {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if b, ok := raw[File(r.URL.Path)]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c, err := New(config.Redfish{Common: config.Common{Name: "r", URL: srv.URL, Insecure: true}, Username: "ro", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	check(t, s)
	bad, _ := New(config.Redfish{Common: config.Common{Name: "r", URL: srv.URL, Insecure: true}, Username: "ro", Password: "no"}, nil)
	if _, err := bad.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("wrong password: %v", err)
	}
}

// An iLO 5 knows its pages with a slash at the end only, and redirects the rest (issue 36). The account never goes along to
// another address: the redirect itself isn't followed.
func TestFetchSlashOnly(t *testing.T) {
	raw, _ := collector.ReadRaw(fixture)
	links := regexp.MustCompile(`("@odata\.id"\s*:\s*"[^"]*[^/"])"`)
	redirected := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/") {
			redirected++
			w.Header().Set("Location", "https://elsewhere.example.com"+r.URL.Path+"/")
			w.WriteHeader(http.StatusPermanentRedirect)
			return
		}
		if b, ok := raw[File(r.URL.Path)]; ok {
			_, _ = w.Write(links.ReplaceAll(b, []byte(`$1/"`)))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c, err := New(config.Redfish{Common: config.Common{Name: "r", URL: srv.URL + "/redfish/v1/", Insecure: true}, Username: "ro", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	check(t, s)
	if redirected != 1 {
		t.Errorf("%d pages asked without their slash, want only the first", redirected)
	}
}

// An iLO 4 names every power supply the same, and says 0 °C for a limit it doesn't have (issue 41).
func TestILO4(t *testing.T) {
	const mixed = `"PowerControl":[{"PowerConsumedWatts":149}],"PowerSupplies":[
		{"Name":"HpServerPowerSupply","LastPowerOutputWatts":88,"Status":{"Health":"OK"}%s},
		{"Name":"HpServerPowerSupply","LastPowerOutputWatts":61,"Status":{"Health":"Warning"}%s}]`
	thermal := `{"Temperatures":[
		{"Name":"01-Inlet Ambient","ReadingCelsius":21,"UpperThresholdCritical":42,"UpperThresholdFatal":46,"Status":{"Health":"OK"}},
		{"Name":"02-CPU 1","ReadingCelsius":71,"UpperThresholdCritical":70,"UpperThresholdFatal":0,"Status":{"Health":"OK"}},
		{"Name":"15-P/S 1 Inlet","ReadingCelsius":21,"UpperThresholdCritical":0,"UpperThresholdFatal":0,"Status":{"Health":"OK"}},
		{"Name":"17-P/S 2 Inlet","ReadingCelsius":22,"UpperThresholdNonCritical":0,"UpperThresholdCritical":0,"Status":{"Health":"Critical"}}]}`
	read := func(a, b string) map[string]model.Health {
		t.Helper()
		snap := collector.NewSnapshot("r", Kind)
		raw := collector.Raw{File("/p"): []byte("{" + fmt.Sprintf(mixed, a, b) + "}"), File("/t"): []byte(thermal)}
		chassisReadings(snap, raw, "k", "1", Chassis{Power: odata{ID: "/p"}, Thermal: odata{ID: "/t"}})
		out := map[string]model.Health{}
		for _, h := range snap.Health {
			if _, twice := out[h.Key()]; twice {
				t.Errorf("%s twice", h.Key())
			}
			out[h.Key()] = h
		}
		return out
	}
	for _, c := range []struct{ a, b, first, second string }{
		{"", "", "1", "2"},
		{`,"Oem":{"Hp":{"BayNumber":2}}`, `,"Oem":{"Hp":{"BayNumber":1}}`, "2", "1"},
		{`,"Oem":{"Hpe":{"BayNumber":3}}`, `,"Oem":{"Hpe":{"BayNumber":4}}`, "3", "4"},
		{`,"Oem":{"Hp":{"BayNumber":2}}`, "", "1", "2"},                              // only one says its bay
		{`,"Oem":{"Hp":{"BayNumber":1}}`, `,"Oem":{"Hp":{"BayNumber":1}}`, "1", "2"}, // both the same
		{`,"Oem":[]`, `,"Oem":{"Hp":{"BayNumber":"left"}}`, "1", "2"},
		{`,"Oem":{"Hp":{}},"MemberId":"0"`, `,"Oem":{"Hp":{}},"MemberId":"1"`, "1", "2"},
	} {
		h := read(c.a, c.b)
		one, two := h["psu/HpServerPowerSupply "+c.first], h["psu/HpServerPowerSupply "+c.second]
		if one.Status != model.HealthOK || two.Status != model.HealthWarning || one.Detail["output_w"] != 88.0 || two.Detail["output_w"] != 61.0 {
			t.Errorf("%s %s: %+v", c.a, c.b, h)
		}
	}
	h := read("", "")
	for name, want := range map[string]model.HealthStatus{
		"01-Inlet Ambient": model.HealthOK, "02-CPU 1": model.HealthDegraded, "15-P/S 1 Inlet": model.HealthOK, "17-P/S 2 Inlet": model.HealthDegraded,
	} {
		got := h["sensor/"+name]
		_, says := got.Detail["critical_c"]
		if got.Status != want || got.TempC == nil || says != !strings.Contains(name, "P/S") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
