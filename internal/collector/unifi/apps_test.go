package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// gwMAC is the gateway's in the fixtures, as /api/system writes it.
const gwMAC = "020000000056"

func apps(t *testing.T, raw collector.Raw) map[string]model.UpdateInfo {
	t.Helper()
	snap, err := Parse("unifi", raw)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]model.UpdateInfo{}
	firmware := 0
	for _, u := range snap.Updates {
		if !u.App {
			firmware++
			continue
		}
		if u.DeviceKey != "mac:02:00:00:00:00:56" {
			t.Errorf("%s is on %q", u.Product, u.DeviceKey)
		}
		out[u.Product] = u
	}
	if firmware != 7 {
		t.Errorf("%d firmware reports, want 7", firmware)
	}
	return out
}

// The answers a UDM Pro gave (discussion 96), and the cases around them.
func TestParseApps(t *testing.T) {
	raw := load(t)
	raw[FileSystem] = []byte(`{"mac":"` + gwMAC + `","apps":{"controllers":[
		{"name":"network","version":"11.2.51","isInstalled":true,"updateAvailable":null},
		{"name":"protect","version":"","isInstalled":true,"updateAvailable":"7.4.120"},
		{"name":"access","version":"4.4.18","isInstalled":true},
		{"name":"talk","version":"5.5.0","isInstalled":false,"updateAvailable":"5.6.0"},
		{"name":"connect","version":"","isInstalled":true,"updateAvailable":null},
		{"name":"something-internal","version":"1.0","updateAvailable":"2.0"}]}}`)
	got := apps(t, raw)
	if len(got) != 3 {
		t.Errorf("apps = %+v", got)
	}
	if u := got["UniFi Network"]; u.Current != "11.2.51" || u.Latest != "" || u.NotSaid {
		t.Errorf("up to date: %+v", u)
	}
	if u := got["UniFi Protect"]; u.Current != "" || u.Latest != "7.4.120" {
		t.Errorf("offered, installed version not said: %+v", u)
	}
	if u := got["UniFi Access"]; u.Current != "4.4.18" || !u.NotSaid {
		t.Errorf("no word about an update: %+v", u)
	}
}

func TestParseAppsWhere(t *testing.T) {
	const list = `"apps":{"controllers":[{"name":"network","version":"11.2.51","updateAvailable":null}]}}`
	for name, c := range map[string]struct {
		system string
		want   int
	}{
		"by model":                {`{"hardware":{"shortname":"UDMPROSE"},` + list, 1},
		"another console":         {`{"mac":"0200000000ff","hardware":{"shortname":"UCKP"},` + list, 0},
		"nothing to know it by":   {`{` + list, 0},
		"few rights, no apps":     {`{"mac":"` + gwMAC + `"}`, 0},
		"an API key's own answer": {`{"mac":"` + gwMAC + `"}`, 0},
	} {
		raw := load(t)
		raw[FileSystem] = []byte(c.system)
		if got := apps(t, raw); len(got) != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// An API key still gets the Network version, without a word about newer ones.
	raw := load(t)
	raw[FileSystem], raw[FileInfo] = []byte(`{"mac":"`+gwMAC+`"}`), []byte(`{"applicationVersion":"11.2.51"}`)
	if u := apps(t, raw)["UniFi Network"]; u.Current != "11.2.51" || !u.NotSaid {
		t.Errorf("API key: %+v", u)
	}
}

// What is saved holds no account or place; a busy console keeps the last
// answer, a refusal doesn't.
func TestFetchApps(t *testing.T) {
	raw := load(t)
	var status atomic.Int64
	status.Store(http.StatusOK)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login", "/api/auth/logout":
		case "/api/system":
			w.WriteHeader(int(status.Load()))
			_, _ = w.Write([]byte(`{"mac":"` + gwMAC + `","owner":{"email":"someone@example.com"},"location":{"lat":1},
				"apps":{"controllers":[{"name":"network","version":"11.2.51","updateAvailable":null,"port":8081}]}}`))
		case "/proxy/network/api/s/default/stat/device":
			_, _ = w.Write(raw[FileDevices])
		case "/proxy/network/api/s/default/stat/sta":
			_, _ = w.Write(raw[FileClients])
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, err := New(config.UniFi{Common: config.Common{Name: "u", URL: srv.URL, Insecure: true},
		Flavor: "unifi-os", Site: "default", Username: "rackward", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		status int
		kept   bool
	}{{200, true}, {503, true}, {403, false}, {503, false}, {200, true}} {
		status.Store(int64(step.status))
		got, err := c.Fetch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		b := string(got[FileSystem])
		if (b != "") != step.kept {
			t.Errorf("HTTP %d: kept %q", step.status, b)
		}
		if step.kept && (!strings.Contains(b, `"updateAvailable":null`) || strings.Contains(b, "example.com") || strings.Contains(b, "location")) {
			t.Errorf("saved %s", b)
		}
	}
}
