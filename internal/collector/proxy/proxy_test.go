package proxy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func load(t *testing.T, kind string) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/" + kind)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func routes(s *collector.Snapshot) map[string]model.Route {
	m := map[string]model.Route{}
	for _, r := range s.Routes {
		m[r.Host+r.Path] = r
	}
	return m
}

// What Caddy 2.6 and 2.11 make of forward_auth, "name:8444" and "http://name:8081".
func TestCaddyLoginAndPorts(t *testing.T) {
	s, err := ParseCaddy("c", collector.Raw{"http.json": []byte(`{"servers":{
	"a":{"listen":[":443"],"routes":[{"match":[{"host":["app.example.com"]}],"handle":[{"handler":"subroute","routes":[{"handle":[
		{"handler":"reverse_proxy","rewrite":{"method":"GET","uri":"/api/authz/forward-auth"},"handle_response":[{"match":{"status_code":[2]}}],"upstreams":[{"dial":"localhost:9091"}]},
		{"handler":"reverse_proxy","upstreams":[{"dial":"10.0.2.15:3000"}]}]}]}]}]},
	"b":{"listen":[":8444"],"routes":[{"match":[{"host":["odd.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"10.0.2.15:3001"}]}]}]},
	"c":{"listen":[":8081"],"automatic_https":{"skip":["plain.example.com"]},"routes":[{"match":[{"host":["plain.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"10.0.2.15:3002"}]}]}]},
	"d":{"listen":[":80"],"routes":[{"match":[{"host":["old.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"10.0.2.15:3003"}]}]}]}
	}}`)})
	if err != nil {
		t.Fatal(err)
	}
	r := routes(s)
	if len(s.Routes) != 4 || r["app.example.com"].Backend != "http://10.0.2.15:3000" {
		t.Errorf("routes %+v", s.Routes)
	}
	if !r["odd.example.com"].TLS || r["plain.example.com"].TLS || r["old.example.com"].TLS {
		t.Errorf("TLS: %+v", s.Routes)
	}
}

func TestParseCaddy(t *testing.T) {
	s, err := ParseCaddy("caddy-01", load(t, "caddy"))
	if err != nil {
		t.Fatal(err)
	}
	r := routes(s)
	if len(s.Routes) != 4 {
		t.Fatalf("routes %+v", s.Routes)
	}
	if g := r["grafana.lab.example.com"]; g.Backend != "http://10.0.2.15:3000" || !g.TLS || g.DeviceKey != deviceKey || g.Source != "caddy-01" {
		t.Errorf("grafana %+v", g)
	}
	if p := r["photos.lab.example.com/api/"]; p.Backend != "http://10.0.2.16:3001" {
		t.Errorf("path route %+v", p)
	}
	if p := r["photos.lab.example.com"]; p.Backend != "https://10.0.2.16:2283" {
		t.Errorf("TLS upstream %+v", p)
	}
	if w := r["wiki.home.arpa"]; w.Backend != "http://wiki-01:8000" || w.TLS {
		t.Errorf("plain HTTP server %+v", w)
	}
	if _, ok := r["files.lab.example.com"]; ok {
		t.Error("a file_server is not a route")
	}
	// The proxy's own device: observed, by its address.
	if len(s.Devices) != 1 || !s.Devices[0].Observed || s.Devices[0].MgmtIP != "10.0.2.30" {
		t.Fatalf("device %+v", s.Devices)
	}
	// Certificates: one item per TLS name read.
	if len(s.HealthRead) != 1 || len(s.Health) != 3 {
		t.Fatalf("health %+v", s.Health)
	}
	h := map[string]model.Health{}
	for _, x := range s.Health {
		h[x.Name] = x
	}
	if x := h["grafana.lab.example.com"]; x.Kind != model.HealthCert || x.Status != model.HealthOK || x.NotAfter == nil ||
		x.Detail["issuer"] != "Caddy Local Authority - ECC Intermediate" || x.Detail["trusted"] != false {
		t.Errorf("grafana cert %+v", x)
	}
	if x := h["files.lab.example.com"]; x.Status != model.HealthUnknown || x.NotAfter != nil {
		t.Errorf("failed handshake %+v", x)
	}
}

func TestParseNPM(t *testing.T) {
	s, err := ParseNPM("npm-01", load(t, "npm"))
	if err != nil {
		t.Fatal(err)
	}
	r := routes(s)
	if len(s.Routes) != 5 {
		t.Fatalf("routes %+v", s.Routes)
	}
	if h := r["home.lab.example.com"]; h.Backend != "http://10.0.2.20:3000" || !h.TLS || !h.Enabled {
		t.Errorf("home %+v", h)
	}
	if a := r["home.lab.example.com/api"]; a.Backend != "http://10.0.2.21:8080" {
		t.Errorf("location %+v", a)
	}
	if x := r["trace.lab.example.com"]; x.TLS || !x.Enabled {
		t.Errorf("lower-cased, no certificate %+v", x)
	}
	if o := r["old.lab.example.com"]; o.Enabled || o.Backend != "https://10.0.2.23:443" {
		t.Errorf("disabled host %+v", o)
	}
	// The handshake failed: NPM's own expiry is used.
	if len(s.Health) != 1 || s.Health[0].NotAfter == nil || s.Health[0].NotAfter.Year() != 2027 || s.Health[0].Status != model.HealthOK {
		t.Errorf("health %+v", s.Health)
	}
}

func TestParseTraefik(t *testing.T) {
	s, err := ParseTraefik("traefik-01", load(t, "traefik"))
	if err != nil {
		t.Fatal(err)
	}
	r := routes(s)
	if len(s.Routes) != 7 {
		t.Fatalf("routes %+v", s.Routes)
	}
	if g := r["grafana.lab.example.com"]; g.Backend != "http://10.0.2.15:3000" || !g.TLS || g.Name != "grafana@file" {
		t.Errorf("grafana (service without @provider) %+v", g)
	}
	if m := r["media.lab.example.com/web"]; !m.TLS {
		t.Errorf("tls: {} is TLS %+v", m)
	}
	if w := r["docs.home.arpa"]; w.Enabled || w.TLS {
		t.Errorf("disabled plain router %+v", w)
	}
	if len(s.Devices) != 1 || s.Devices[0].MgmtIP != "10.0.2.32" || len(s.Health) != 0 {
		t.Errorf("device %+v health %+v", s.Devices, s.Health)
	}
}

func TestParseCloudflare(t *testing.T) {
	s, err := ParseCloudflare("cf", load(t, "cloudflare"))
	if err != nil {
		t.Fatal(err)
	}
	r := routes(s)
	if len(s.Routes) != 3 || len(s.Devices) != 0 {
		t.Fatalf("routes %+v devices %+v", s.Routes, s.Devices)
	}
	if p := r["photos.example.com"]; p.Backend != "http://10.0.2.16:2283" || !p.TLS || p.Name != "home" || p.DeviceKey != "" {
		t.Errorf("photos %+v", p)
	}
	if a := r["home.example.com/api/"]; a.Backend != "https://10.0.2.20:3000" {
		t.Errorf("path route %+v", r)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "legacy") {
		t.Errorf("warnings %v", s.Warnings)
	}
}

// A TLS server with a certificate for one name, valid for the given window.
func tlsServer(t *testing.T, name string, nb, na time.Time) (host string, port int) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		Issuer: pkix.Name{CommonName: "Test CA"}, DNSNames: []string{name}, NotBefore: nb, NotAfter: na}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	h, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	n, _ := strconv.Atoi(p)
	return h, n
}

func TestReadCerts(t *testing.T) {
	nb := time.Now().Add(-time.Hour).Truncate(time.Second)
	na := nb.Add(48 * time.Hour)
	host, port := tlsServer(t, "app.lab.example.com", nb, na)
	certs := ReadCerts(context.Background(), host, port, []string{"app.lab.example.com"})
	if len(certs) != 1 || certs[0].Error != "" || !certs[0].NotAfter.Equal(na.UTC()) || certs[0].Trusted {
		t.Fatalf("%+v", certs)
	}
	// Nothing listening: an error, quickly.
	start := time.Now()
	bad := ReadCerts(context.Background(), "127.0.0.1", 1, []string{"x.example.com"})
	if bad[0].Error == "" || time.Since(start) > 6*time.Second {
		t.Errorf("%+v", bad)
	}
}

// The Caddy collector end to end: config through the read-only window (basic
// auth), certificates read only when health is due.
func TestCaddyCollect(t *testing.T) {
	cfgBody := []byte(`{"servers":{"s":{"listen":[":443"],"routes":[{"match":[{"host":["app.lab.example.com"]}],
		"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"10.0.2.15:3000"}]}]}]}}}`)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "rackward" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/config/apps/http" { // the rest of the config holds secrets
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write(cfgBody)
	}))
	defer api.Close()
	nb := time.Now().Add(-80 * 24 * time.Hour)
	_, tlsPort := tlsServer(t, "app.lab.example.com", nb, nb.Add(90*24*time.Hour))
	c, err := NewCaddy(config.Caddy{Common: config.Common{Name: "caddy-01", URL: api.URL}, Username: "rackward",
		Password: "pw", TLSPort: tlsPort}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil || len(snap.Routes) != 1 || len(snap.Health) != 0 {
		t.Fatalf("no health due: %+v %v", snap, err)
	}
	snap, err = c.Collect(collector.WithHealth(context.Background(), nil))
	if err != nil || len(snap.Health) != 1 || snap.Health[0].NotAfter == nil {
		t.Fatalf("health due: %+v %v", snap, err)
	}
	b, _ := json.Marshal(snap.Health[0])
	if !strings.Contains(string(b), "app.lab.example.com") {
		t.Errorf("%s", b)
	}
}

// NPM: the only non-GET is its login.
func TestNPMCollect(t *testing.T) {
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/tokens":
			posts = append(posts, r.URL.Path)
			_, _ = w.Write([]byte(`{"token":"tok","expires":"2026-11-24T00:00:00Z"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/nginx/proxy-hosts" && r.Header.Get("Authorization") == "Bearer tok":
			_, _ = w.Write([]byte(`[{"id":1,"domain_names":["a.lab.example.com"],"forward_scheme":"http","forward_host":"10.0.2.20","forward_port":3000,"certificate_id":0,"enabled":1}]`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	c, err := NewNPM(config.NPM{Common: config.Common{Name: "npm-01", URL: srv.URL}, Email: "p@example.com", Password: "pw", TLSPort: 443}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil || len(snap.Routes) != 1 || len(posts) != 1 {
		t.Fatalf("%+v %v %v", snap, err, posts)
	}
}

// TestNPMplusCollect: NPMplus answers the login with a cookie, not a token.
func TestNPMplusCollect(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/tokens":
			http.SetCookie(w, &http.Cookie{Name: "__Host-Http-token", Value: "s%3Atok.sig", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
			_, _ = w.Write([]byte(`{"expires":"2030-01-01T00:00:00Z"}`))
		case "GET /api/nginx/proxy-hosts":
			if c, err := r.Cookie("__Host-Http-token"); err != nil || c.Value != "s%3Atok.sig" || r.Header.Get("Authorization") != "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`[{"id":1,"domain_names":["a.lab.example.com"],"forward_scheme":"http","forward_host":"10.0.2.20","forward_port":3000,"certificate_id":0,"enabled":true}]`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	c, err := NewNPM(config.NPM{Common: config.Common{Name: "npm-01", URL: srv.URL, Insecure: true}, Email: "p@example.com", Password: "pw", TLSPort: 443}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if snap, err := c.Collect(context.Background()); err != nil || len(snap.Routes) != 1 {
		t.Fatalf("%+v %v", snap, err)
	}
}
