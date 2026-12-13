package home

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var png = []byte("\x89PNG\r\n\x1a\n0000IHDR")

func TestReadFollowsRedirectsOnTheSameHost(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/login?returnUrl=%2F", http.StatusFound)
		case "/login":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>Login - Radarr</title>
				<link rel="apple-touch-icon" href="/touch.png"><link rel="icon" href="/big.png"></head></html>`))
		case "/touch.png":
			w.Header().Set("Content-Type", "text/html") // the type comes from the bytes, not the header
			_, _ = w.Write(png)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p, icon, err := NewHTTPReader(time.Second).Read(context.Background(), srv.URL+"/", false)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Login - Radarr" || !strings.HasSuffix(p.URL, "/login?returnUrl=%2F") || slug(Identify(p)) != "radarr" {
		t.Errorf("page %+v", p)
	}
	if icon == nil || icon.Type != "image/png" {
		t.Errorf("icon %+v", icon)
	}
}

func TestReadStaysOnItsHost(t *testing.T) {
	var other atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		other.Add(1)
		_, _ = w.Write(png)
	}))
	defer elsewhere.Close()
	// Same IP, other port: the test servers are both on 127.0.0.1, so point
	// the far links at a different host name for the same address.
	far := strings.Replace(elsewhere.URL, "127.0.0.1", "localhost", 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, far+"/sso", http.StatusFound)
		case "/page":
			_, _ = w.Write([]byte(`<html><head><title>Grafana</title><link rel="icon" href="` + far + `/x.png"></head></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	r := NewHTTPReader(time.Second)
	p, _, err := r.Read(context.Background(), srv.URL+"/", false)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != http.StatusFound {
		t.Errorf("followed an off-host redirect: %+v", p)
	}
	p, icon, err := r.Read(context.Background(), srv.URL+"/page", false)
	if err != nil || p.Title != "Grafana" {
		t.Fatal(p, err)
	}
	if icon != nil || other.Load() != 0 {
		t.Errorf("fetched an icon from another host (%d requests)", other.Load())
	}
}

func TestReadIconLimits(t *testing.T) {
	big := append(append([]byte{}, png...), make([]byte, maxIcon)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(`<!doctype html><title>Grafana</title><link rel="apple-touch-icon" href="/big.png"><link rel="icon" href="/script.svg.html">`))
		case "/big.png":
			_, _ = w.Write(big)
		case "/script.svg.html":
			_, _ = w.Write([]byte(`<!doctype html><script>alert(1)</script>`))
		case "/favicon.ico":
			_, _ = w.Write([]byte("\x00\x00\x01\x00ico"))
		}
	}))
	defer srv.Close()
	_, icon, err := NewHTTPReader(time.Second).Read(context.Background(), srv.URL+"/", false)
	if err != nil {
		t.Fatal(err)
	}
	if icon == nil || icon.Type != "image/x-icon" {
		t.Errorf("want the /favicon.ico fallback, got %+v", icon)
	}
}

func TestReadTimesOut(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	start := time.Now()
	_, _, err := NewHTTPReader(200*time.Millisecond).Read(context.Background(), srv.URL+"/", false)
	if err == nil || time.Since(start) > 2*time.Second {
		t.Errorf("err %v after %s", err, time.Since(start))
	}
}

func TestReadRefusesOtherSchemes(t *testing.T) {
	for _, u := range []string{"ftp://10.0.0.1/", "10.0.0.1:80", "javascript:alert(1)"} {
		if _, _, err := NewHTTPReader(time.Second).Read(context.Background(), u, false); err == nil {
			t.Errorf("%s: read", u)
		}
	}
}

// A local reader reads a local page, and refuses the internet without connecting (by address or by a name that
// resolves there).
func TestLocalReaderStaysLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>Home Assistant</title>"))
	}))
	defer srv.Close()
	r := NewLocalReader(time.Second)
	p, _, err := r.Read(context.Background(), srv.URL, false)
	if err != nil || p.Title != "Home Assistant" {
		t.Fatalf("local page: %v %+v", err, p)
	}
	for _, u := range []string{"http://203.0.113.7/", "https://198.51.100.9:8443/", "http://[2001:db8::1]/"} {
		if _, _, err := r.Read(context.Background(), u, false); err == nil || !strings.Contains(err.Error(), "not a local address") {
			t.Errorf("%s: %v", u, err)
		}
	}
}

func TestLocalAddr(t *testing.T) {
	for a, want := range map[string]bool{
		"10.0.0.5": true, "192.168.1.2": true, "172.16.0.1": true, "127.0.0.1": true, "169.254.1.1": true,
		"100.64.0.1": true, "fd00::1": true, "::1": true, "fe80::1": true, "::ffff:10.0.0.5": true,
		"203.0.113.7": false, "198.51.100.20": false, "100.128.0.1": false, "2001:db8::1": false,
	} {
		if got := LocalAddr(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s: got %v", a, got)
		}
	}
}
