package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/configs"
)

func TestRenderUCI(t *testing.T) {
	configs.SetMaskKey(nil)
	got, err := renderUCI("wireless", []byte(`{"values": {
		"radio0": {".anonymous": false, ".type": "wifi-device", ".name": "radio0", ".index": 0, "channel": "36", "htmode": "VHT80"},
		"cfg033579": {".anonymous": true, ".type": "wifi-iface", ".name": "cfg033579", ".index": 1, "ssid": "lab-wifi",
			"encryption": "psk2", "key": "correct-horse", "network": ["lan", "iot"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := `package wireless

config wifi-device 'radio0'
	option channel '36'
	option htmode 'VHT80'

config wifi-iface
	option encryption 'psk2'
	option key '[masked]'
	list network 'lan'
	list network 'iot'
	option ssid 'lab-wifi'
`
	if got != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestOPNsenseConfig(t *testing.T) {
	configs.SetMaskKey([]byte("k"))
	defer configs.SetMaskKey(nil)
	fx := newFakeREST(t, "opnsense/synthetic-26.1", opnEndpoints)
	fx.files["/api/core/backup/download/this"] = OpnConfig
	srv := httptest.NewServer(fx)
	defer srv.Close()
	c, _ := NewOPNsense(config.OPNsense{Common: config.Common{Name: "fw", URL: srv.URL}, APIKey: "key", APISecret: "secret"}, nil)
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	x := string(raw[OpnConfig])
	for _, bad := range []string{"$2y$11$fake", "FAKEAPIKEY", "$6$fakehash", "LS0tLS1CRUdJTiBQUklWQVRF"} {
		if strings.Contains(x, bad) {
			t.Errorf("config keeps %q", bad)
		}
	}
	if !strings.Contains(x, "<hostname>fw-01</hostname>") || !strings.Contains(x, "<crt>LS0tLS1CRUdJTiBDRVJU") ||
		strings.Count(x, "[masked ") != 4 {
		t.Errorf("config:\n%s", x)
	}
	snap, err := c.Parse(raw)
	if err != nil || len(snap.Configs) != 1 || snap.Configs[0].Name != ConfigOPNsense || snap.Configs[0].Masked != 4 ||
		snap.Configs[0].DeviceKey != deviceKey || snap.Configs[0].Format != "xml" {
		t.Fatalf("configs %+v %v", snap.Configs, err)
	}

	// Not given the privilege (the default): no config, and not listed as a part missing.
	fx.deny["/api/core/backup/download/this"] = true
	raw, err = c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := raw[OpnConfig]; ok || strings.Contains(string(raw[FileMissing]), "configuration") {
		t.Errorf("denied: %q", raw[FileMissing])
	}
	for _, r := range fx.reqs {
		if !strings.HasPrefix(r, http.MethodGet+" ") {
			t.Errorf("sent %s", r)
		}
	}
}
