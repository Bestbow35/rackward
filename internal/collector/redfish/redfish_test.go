package redfish

import (
	"context"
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
		d.Status != model.StatusUp || len(d.MACs) != 2 || d.Serial != "" {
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
