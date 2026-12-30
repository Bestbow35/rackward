package kubernetes

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/proxy"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const gateways = `{"items":[{"metadata":{"name":"edge","namespace":"infra"},"spec":{"listeners":[
 {"name":"web","port":80,"protocol":"HTTP"},{"name":"secure","port":443,"protocol":"HTTPS","hostname":"*.example.internal"}]},
 "status":{"addresses":[{"type":"IPAddress","value":"10.0.0.200"}]}}]}`

const listenerSets = `{"items":[{"metadata":{"name":"home","namespace":"apps"},"spec":{"parentRef":{"name":"edge","namespace":"infra"},
 "listeners":[{"name":"https","port":443,"protocol":"HTTPS","hostname":"home.example.internal","tls":{"mode":"Terminate"}}]}}]}`

const httpRoutes = `{"items":[
 {"metadata":{"name":"shop","namespace":"apps"},"spec":{"parentRefs":[{"name":"edge","namespace":"infra"}],"hostnames":["Store.example.internal"],
  "rules":[{"matches":[{"path":{"type":"PathPrefix","value":"/api/"},"headers":[{"name":"x-key","value":"hunter2"}]}],
  "backendRefs":[{"name":"shop","port":8080},{"name":"old","port":8080,"weight":0}]}]}},
 {"metadata":{"name":"redirect","namespace":"apps"},"spec":{"parentRefs":[{"name":"edge","namespace":"infra","sectionName":"web"}],
  "hostnames":["store.example.internal"],"rules":[{"filters":[{"type":"RequestRedirect"}]}]}},
 {"metadata":{"name":"home","namespace":"apps"},"spec":{"parentRefs":[{"kind":"ListenerSet","name":"home","sectionName":"https"}],
  "rules":[{"backendRefs":[{"group":"","kind":"Service","name":"shop","port":3000,"weight":1}]}]}},
 {"metadata":{"name":"mesh","namespace":"apps"},"spec":{"parentRefs":[{"kind":"Service","name":"shop"}],"rules":[{"backendRefs":[{"name":"shop"}]}]}},
 {"metadata":{"name":"no","namespace":"apps"},"spec":{"parentRefs":[{"name":"edge","namespace":"infra"}],"hostnames":["no.example.internal"],
  "rules":[{"backendRefs":[{"name":"shop"}]}]},"status":{"parents":[{"parentRef":{"name":"edge","namespace":"infra"},
  "conditions":[{"type":"Accepted","status":"False"}]}]}}]}`

func withGateway(t *testing.T) collector.Raw {
	t.Helper()
	raw := fixtures(t)
	for file, body := range map[string]string{FileGateways: gateways, FileListenerSets: listenerSets, FileHTTPRoutes: httpRoutes} {
		b, err := reencode([]byte(body), file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "hunter2") {
			t.Fatalf("a header's value is kept: %s", b)
		}
		raw[file] = b
	}
	return raw
}

func TestGatewayRoutes(t *testing.T) {
	snap, err := Parse("k3s-lab", withGateway(t))
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, r := range snap.Routes {
		if r.Host == "store.example.internal" || r.Host == "no.example.internal" || r.Name == "apps/mesh" || r.Name == "apps/home" {
			routes = append(routes, r.Proxy+" "+r.Name+" "+r.Host+r.Path+" "+r.Backend+" "+strconv.FormatBool(r.TLS))
		}
	}
	if want := []string{"gateway:infra/edge apps/home home.example.internal shop.apps.svc:3000 true",
		"gateway:infra/edge apps/shop store.example.internal/api shop.apps.svc:8080 true"}; !slices.Equal(routes, want) {
		t.Errorf("routes: %q", routes)
	}
	linked := false
	for _, l := range snap.Clusters[0].Links {
		linked = linked || l.Host == "store.example.internal" && l.To == "apps/shop" && l.TLS
	}
	if !linked {
		t.Errorf("no link: %+v", snap.Clusters[0].Links)
	}
	if want := []string{"10.0.0.11", "10.0.0.12", "10.0.0.200"}; !slices.Equal(snap.Clusters[0].Entrances, want) {
		t.Errorf("entrances %v", snap.Clusters[0].Entrances)
	}
	at, err := gatewayAddresses(withGateway(t))
	if err != nil || !slices.Equal(at["home.example.internal"], []string{"10.0.0.200"}) || !slices.Equal(at["store.example.internal"], []string{"10.0.0.200"}) {
		t.Errorf("asked at %v, %v", at, err)
	}
}

// A refusal is a warning only when the cluster has the list: it says the same of one it doesn't have.
func TestGatewayRefused(t *testing.T) {
	for _, has := range []bool{true, false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == gatewayAPI+"/v1" && has:
				_, _ = w.Write([]byte(`{"resources":[{"name":"gateways"},{"name":"httproutes"}]}`))
			case r.URL.Path == gatewayAPI+"/v1":
				http.NotFound(w, r)
			case strings.HasPrefix(r.URL.Path, gatewayAPI):
				http.Error(w, "forbidden", http.StatusForbidden)
			default:
				_, _ = w.Write([]byte(`{"items":[]}`))
			}
		}))
		c, err := New(config.Kubernetes{Common: config.Common{Name: "k", Enabled: true, URL: srv.URL}},
			slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := c.Fetch(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := string(raw[FileMissing]); strings.Contains(got, "Gateways") != has || strings.Contains(got, "HTTPRoutes") != has || strings.Contains(got, "ListenerSets") {
			t.Errorf("with the group %v: %q", has, got)
		}
	}
}

// A name that two Gateways answer for the same place is one route that names both.
func TestTwoGateways(t *testing.T) {
	got := oneByName([]model.Route{{Proxy: "gateway:network/internal", Host: "a.example.internal", Backend: "a.apps.svc:80"},
		{Proxy: "gateway:network/external", Host: "a.example.internal", Backend: "a.apps.svc:80", TLS: true}})
	if len(got) != 1 || got[0].Proxy != "gateway:network/external,network/internal" || !got[0].TLS || !got[0].OfCluster() {
		t.Errorf("%+v", got)
	}
}

// With one Gateway silent its names' certificates aren't gone: only a reading of every name replaces the last one.
func TestCertsOfASilentGateway(t *testing.T) {
	raw := withGateway(t)
	snap, err := Parse("k3s-lab", raw)
	if err != nil {
		t.Fatal(err)
	}
	var all, some []proxy.Cert
	for _, r := range snap.Routes {
		if h := proxy.CertHost(r.Host); r.TLS && h != "" {
			all = append(all, proxy.Cert{Host: h})
			if h != "home.example.internal" {
				some = append(some, proxy.Cert{Host: h})
			}
		}
	}
	for _, tc := range []struct {
		certs  []proxy.Cert
		partly bool
	}{{all, false}, {some, true}} {
		if raw[FileCerts], err = json.Marshal(tc.certs); err != nil {
			t.Fatal(err)
		}
		if snap, err = Parse("k3s-lab", raw); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(snap.HealthPartly, clusterKey) != tc.partly || !slices.Contains(snap.HealthRead, clusterKey) {
			t.Errorf("%d certificates: read %v, partly %v", len(tc.certs), snap.HealthRead, snap.HealthPartly)
		}
	}
}
