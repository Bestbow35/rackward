package plug

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func load(t *testing.T, dir string) *collector.Snapshot {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/smartplug/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse("p", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Devices) != 1 || len(s.Power) != 1 {
		t.Fatalf("devices %d power %d", len(s.Devices), len(s.Power))
	}
	return s
}

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		dir, via, mac, name string
		watts, kwh          float64
	}{
		{"synthetic-shelly-gen1", "Shelly Gen1", "02:00:00:00:00:d1", "", 38.62, 85.2},
		{"synthetic-shelly-gen2", "Shelly Gen2", "02:00:00:00:00:d2", "nas-plug", 96.3, 184.52231},
		{"synthetic-tasmota", "Tasmota", "02:00:00:00:00:d3", "switch-plug", 21, 58.214},
	} {
		s := load(t, tc.dir)
		d, p := s.Devices[0], s.Power[0]
		if p.Via != tc.via || p.Kind != model.PowerPlug || p.Watts == nil || *p.Watts != tc.watts || p.On == nil || !*p.On {
			t.Errorf("%s: %+v", tc.dir, p)
		}
		if p.EnergyKWh == nil || *p.EnergyKWh < tc.kwh-0.001 || *p.EnergyKWh > tc.kwh+0.001 {
			t.Errorf("%s: energy %v want %v", tc.dir, p.EnergyKWh, tc.kwh)
		}
		if len(d.MACs) != 1 || d.MACs[0] != tc.mac || d.Name != tc.name || !strings.HasPrefix(d.MgmtIP, "10.0.0.4") {
			t.Errorf("%s: device %+v", tc.dir, d)
		}
	}
}

// A fake Tasmota: only GET /shelly (404) and the one Status 0 query arrive.
func TestFetchTasmotaOnlyReads(t *testing.T) {
	body, _ := os.ReadFile("../../../testdata/smartplug/synthetic-tasmota/tasmota/status0.json")
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		if r.URL.Path == "/cm" && r.URL.Query().Get("cmnd") == "Status 0" && r.URL.Query().Get("password") == "pw" {
			_, _ = w.Write(body)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c, err := New(config.SmartPlug{Common: config.Common{Name: "p", URL: srv.URL}, Type: "auto", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *s.Power[0].Watts != 21 {
		t.Errorf("watts %v", s.Power[0].Watts)
	}
	for _, l := range seen {
		if ok := l == "GET /shelly" || strings.HasPrefix(l, "GET /cm?cmnd=Status%200&"); !ok {
			t.Errorf("sent %q", l)
		}
	}
}
