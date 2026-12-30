package ilo

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixture = "../../../testdata/ilo/synthetic-dl360-g7"

func items(s *collector.Snapshot) map[string]model.Health {
	m := map[string]model.Health{}
	for _, h := range s.Health {
		m[h.Key()] = h
	}
	return m
}

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw(fixture)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse("ilo-01", raw)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Devices[0]
	if d.Name != "srv-01" || d.Model != "ProLiant DL360 G7" || d.Status != model.StatusUp || !slices.Equal(d.MACs, []string{"02:00:00:00:07:01", "02:00:00:00:07:02"}) {
		t.Errorf("device %+v", d)
	}
	if s.SerialHints[devKey] != "SYNTH00001" || len(s.Warnings) != 0 {
		t.Errorf("serial %v, warnings %v", s.SerialHints, s.Warnings)
	}
	if len(s.Power) != 1 || *s.Power[0].Watts != 168 || *s.Power[0].TempC != 22 {
		t.Errorf("power %+v", s.Power)
	}
	h := items(s)
	for key, want := range map[string]model.HealthStatus{
		"sensor/Fan Block 1": model.HealthOK, "sensor/Temp 1": model.HealthOK, "sensor/Temp 4": model.HealthWarning, "psu/Power Supply 1": model.HealthOK,
		"psu/Power Supply 2": model.HealthWarning, "sensor/Proc 1": model.HealthOK, "sensor/CPU 1 DIMM 1": model.HealthOK, "sensor/CPU 2 DIMM 1": model.HealthDegraded,
		"disk/Bay 1": model.HealthOK, "disk/Bay 2": model.HealthDegraded, "sensor/BIOS and board": model.HealthOK,
	} {
		if h[key].Status != want {
			t.Errorf("%s = %+v, want %s", key, h[key], want)
		}
	}
	if len(h) != 16 { // 4 fans, 3 temperatures, 2 supplies, a processor, 3 DIMMs, 2 drives and the board
		t.Errorf("%d items: %v", len(h), h)
	}
	if r := h["psu/Power Supply 2"].Reasons; !slices.Equal(r, []string{"no input power"}) {
		t.Errorf("reasons %q", r)
	}
}

// What real firmware writes that isn't XML.
func TestBrokenXML(t *testing.T) {
	raw, _ := collector.ReadRaw(fixture)
	flat := `<GET_EMBEDDED_HEALTH_DATA><DRIVES><Backplane firmware version="1.16own", enclosure addr="224"/>
<Drive Bay: "1"; status: "Ok"; uid led: "Off">
<Drive Bay: "2"; status: "Predictive Failure"; uid led: "Off">
<Drive Bay: "3"; status: "Not Installed"; uid led: "Off">
</DRIVES></GET_EMBEDDED_HEALTH_DATA>`
	third := `<GET_EMBEDDED_HEALTH_DATA><DRIVES><BACKPLANE><FIRMWARE VERSION="1.16"/><ENCLOSURE ADDR="224"/>
<DRIVE BAY="1"/><PRODUCT ID="EG0300FCVBF"/><DRIVE_STATUS VALUE="Ok"/><UID LED="Off"/>
<DRIVE BAY="2"/><PRODUCT ID="N/A"/><DRIVE_STATUS VALUE="Failed"/><UID LED="Off"/></BACKPLANE></DRIVES></GET_EMBEDDED_HEALTH_DATA>`
	for name, body := range map[string]string{"flat": flat, "third": third} {
		raw[FileHealth] = []byte("<?xml version=\"1.0\"?>\n<RIBCL VERSION=\"2.22\"/>\n" + body)
		s, err := Parse("x", raw)
		if err != nil {
			t.Fatal(err)
		}
		h := items(s)
		if len(h) != 2 || h["disk/Bay 1"].Status != model.HealthOK || h["disk/Bay 2"].Status != model.HealthDegraded {
			t.Errorf("%s: %+v", name, h)
		}
	}
}

func TestArrays(t *testing.T) {
	raw, _ := collector.ReadRaw(fixture)
	raw[FileHealth] = []byte(`<GET_EMBEDDED_HEALTH_DATA><STORAGE><CONTROLLER><LABEL VALUE="Controller on System Board"/><STATUS VALUE="OK"/><CONTROLLER_STATUS VALUE="OK"/>
<DRIVE_ENCLOSURE><LABEL VALUE="Port 1I Box 1"/><STATUS VALUE="OK"/><DRIVE_BAY VALUE="04"/></DRIVE_ENCLOSURE>
<LOGICAL_DRIVE><LABEL VALUE="01"/><STATUS VALUE="Degraded (Rebuilding)"/><CAPACITY VALUE="68 GB"/><FAULT_TOLERANCE VALUE="RAID 1"/>
<PHYSICAL_DRIVE><LABEL VALUE="Port 1I Box 1 Bay 3"/><STATUS VALUE="OK"/><CAPACITY VALUE="68 GB"/><MODEL VALUE="EH0072FAWJA"/></PHYSICAL_DRIVE></LOGICAL_DRIVE>
</CONTROLLER></STORAGE></GET_EMBEDDED_HEALTH_DATA>`)
	s, err := Parse("x", raw)
	if err != nil {
		t.Fatal(err)
	}
	h := items(s)
	d := h["disk/Port 1I Box 1 Bay 3"]
	if len(h) != 3 || h["pool/Array 01"].Status != model.HealthDegraded || d.Detail["pool"] != "Array 01" || d.Detail["size"] != int64(68e9) {
		t.Errorf("%+v", h)
	}
}

// An iLO with only TLS 1.0 and a cipher of its time is read, with the two
// fixed requests and nothing else.
func TestFetchOldTLS(t *testing.T) {
	server, _ := os.ReadFile(fixture + "/" + FileServer)
	health, _ := os.ReadFile(fixture + "/" + FileHealth)
	var asked []string
	fake := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/ribcl" || strings.Count(string(b), "MODE=") != strings.Count(string(b), `MODE="read"`) {
			t.Errorf("%s %s %s", r.Method, r.URL.Path, b)
		}
		asked = append(asked, string(b))
		switch {
		case !strings.Contains(string(b), `USER_LOGIN="rack&amp;ward" PASSWORD="p&#34;w"`):
			_, _ = w.Write([]byte("<?xml version=\"1.0\"?>\r\n<RIBCL VERSION=\"2.22\"><RESPONSE STATUS=\"0x005F\" MESSAGE='Login credentials rejected.'/></RIBCL>"))
		case strings.Contains(string(b), "GET_EMBEDDED_HEALTH"):
			_, _ = w.Write(health)
		default:
			_, _ = w.Write(server)
		}
	}))
	fake.TLS = &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS10, CipherSuites: []uint16{tls.TLS_RSA_WITH_3DES_EDE_CBC_SHA}} //nolint:gosec // an old device
	fake.StartTLS()
	defer fake.Close()
	cfg := config.ILO{Common: config.Common{Name: "ilo-01", Enabled: true, URL: fake.URL, Insecure: true}, Username: "rack&ward", Password: `p"w`}
	c, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Collect(context.Background())
	if err != nil || len(asked) != 1 || len(s.Health) != 0 || s.Devices[0].Name != "srv-01" {
		t.Fatalf("%v, asked %d, %+v", err, len(asked), s)
	}
	s, err = c.Collect(collector.WithHealth(context.Background(), func(string) bool { return true }))
	if err != nil || len(s.Health) == 0 {
		t.Fatalf("with health: %v %+v", err, s)
	}
	// Anything else never leaves: the same address also powers a server off.
	if _, err := c.post(context.Background(), strings.Replace(c.server, "GET_SERVER_NAME", "RESET_SERVER", 1)); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Errorf("a write went through: %v", err)
	}
	cfg.Password = "wrong"
	c, _ = New(cfg, nil)
	if _, err := c.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "account was refused") {
		t.Errorf("wrong password: %v", err)
	}
}
