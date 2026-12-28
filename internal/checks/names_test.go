package checks

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// clusterLab is a cluster with two apps, on a node that is a VM.
func clusterLab() *diff.State {
	app := func(id string) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: "apps/" + id, ParentID: "k3s", GuestKind: model.GuestContainer, Status: model.StatusUp,
			PortNote: model.PortNoteCluster}, Present: true}
	}
	route := func(host, path, svc string, tls bool) model.Route {
		return model.Route{Proxy: "kubernetes", Source: "k3s", DeviceID: "node", Host: host, Path: path, Backend: svc + ".apps.svc:80", TLS: tls, Enabled: true}
	}
	link := func(host, app string) model.ClusterLink {
		return model.ClusterLink{Host: host, To: "apps/" + app, Service: app, Via: model.ViaIngress}
	}
	return &diff.State{
		Devices: []diff.Device{{Device: model.Device{ID: "k3s", Kind: model.KindOther, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "node", Kind: model.KindServer, GuestKind: model.GuestVM, Status: model.StatusUp}, Present: true}, app("cloud"), app("shop")},
		Addresses: []model.Address{{DeviceID: "node", IP: "10.0.0.11"}},
		Services:  []model.Service{{DeviceID: "shop", Port: 30080, Addr: "10.0.0.11"}, {DeviceID: "cloud", Port: 80, Addr: "10.0.0.200"}},
		Routes: []model.Route{route("cloud.example.com", "", "cloud", true), route("example.com", "/shop", "shop", false), route("example.com", "/shop/api", "shop", false),
			route("*.example.com", "", "cloud", true), route("re.example.com", "/(.*)", "cloud", true), route("lost.example.com", "", "gone", true),
			{Proxy: "npm", Source: "npm", Host: "other.example.com", Backend: "http://10.0.0.9", Enabled: true}},
		Clusters: []diff.ClusterState{{Cluster: model.Cluster{Source: "k3s", DeviceID: "k3s", Entrances: []string{"203.0.113.5"}, Nodes: []string{"10.0.0.11", "10.0.0.12"},
			Workloads: []model.ClusterWorkload{{ID: "apps/cloud", DeviceID: "cloud"}, {ID: "apps/shop", DeviceID: "shop"}},
			Links:     []model.ClusterLink{link("cloud.example.com", "cloud"), link("example.com", "shop"), link("*.example.com", "cloud"), link("re.example.com", "cloud")}}}},
	}
}

func TestNames(t *testing.T) {
	var got []string
	for _, n := range Names(clusterLab(), func(model.Route) (string, bool) { return "other", true }) {
		got = append(got, n.DeviceID+" "+n.Key())
	}
	if want := "cloud https://cloud.example.com, shop http://example.com/shop"; strings.Join(got, ", ") != want {
		t.Errorf("names %q, want %q", got, want)
	}
}

// TestProxiedNames: a proxy's name counts when nothing behind it is checked, one per site, kept with the proxy when what is
// behind it isn't known (decision 0169).
func TestProxiedNames(t *testing.T) {
	st := clusterLab()
	add := func(proxy, host, path, backend string) {
		st.Routes = append(st.Routes, model.Route{Proxy: proxy, Source: proxy, DeviceID: "proxy", Host: host, Path: path, Backend: backend, TLS: true, Enabled: true})
	}
	add("caddy", "wiki.example.com", "", "wiki")
	add("caddy", "wiki.example.com", "/login/", "auth") // part of the site
	add("caddy", "photos.example.com", "", "photos:checked")
	add("caddy", "photos.example.com", "/api/", "api") // the site is checked
	add("caddy", "mystery.example.com", "", "")
	add("caddy", "two.example.com", "", "b") // two targets, one of them checked
	add("caddy", "two.example.com", "", "a:checked")
	add("caddy", "pair.example.com", "", "") // two targets, one of them known
	add("caddy", "pair.example.com", "", "z")
	add("caddy", "paths.example.com", "/one", "one")
	add("caddy", "paths.example.com", "/one/more", "one")
	add("caddy", "paths.example.com", "/two", "two")
	add("caddy", "*.example.com", "", "wiki")
	add("caddy", "cloud.example.com", "", "ingress") // the cluster has it
	add("cloudflare", "tunnel.example.com", "", "wiki")
	add("kubernetes", "orphan.example.com", "", "wiki")
	st.Routes = append(st.Routes, model.Route{Proxy: "npm", DeviceID: "proxy", Host: "off.example.com", Backend: "wiki"})
	var got []string
	for _, n := range Names(st, func(r model.Route) (string, bool) {
		if r.Source == "npm" {
			return "other", true
		}
		dev, _, checked := strings.Cut(r.Backend, ":")
		return dev, checked
	}) {
		got = append(got, n.DeviceID+" "+n.Label())
	}
	want := "cloud cloud.example.com, shop example.com/shop, proxy mystery.example.com, z pair.example.com, one paths.example.com/one, two paths.example.com/two, wiki wiki.example.com"
	if strings.Join(got, ", ") != want {
		t.Errorf("names %q, want %q", strings.Join(got, ", "), want)
	}
}

// TestTargetsClusterPorts: a cluster app's port is asked at the address its source names, and a node's own probe leaves it alone.
func TestTargetsClusterPorts(t *testing.T) {
	st := clusterLab()
	by := map[string]Target{}
	for _, x := range Targets(st) {
		by[x.DeviceID] = x
	}
	if s := by["shop"]; !s.HintsOnly || s.Key() != "hints:10.0.0.11|:30080@10.0.0.11" || s.Hints[0].Claim != "node" {
		t.Errorf("node port %+v", s)
	}
	if c := by["cloud"]; !c.HintsOnly || c.Key() != "hints:10.0.0.200|:80@10.0.0.200" || c.Hints[0].Claim != "" {
		t.Errorf("load balancer %+v", c)
	}
	if n := by["node"]; len(n.Skip) != 1 || n.Skip[0] != 30080 {
		t.Errorf("node %+v", n)
	}
	for at, want := range map[string]string{"10.0.0.11": "shop", "10.0.0.12": "shop", "10.0.0.13": ""} {
		if got := st.ClusterPort(at, 30080); got != want {
			t.Errorf("port at %s is %q's, want %q", at, got, want)
		}
	}
}

func TestProbeName(t *testing.T) {
	var asked, status atomic.Int32
	status.Store(http.StatusOK)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(int(status.Load()))
	}))
	defer srv.Close()
	at := map[string]string{"127.0.0.1": "127.0.0.1", "stranger.example.com": "198.51.100.9", "mine.example.com": "203.0.113.5"}
	d := &Discoverer{HTTPTimeout: time.Second, Lookup: func(_ context.Context, h string) ([]netip.Addr, error) {
		if at[h] == "" {
			return nil, errors.New("no such host")
		}
		return []netip.Addr{netip.MustParseAddr(at[h])}, nil
	}}
	own := OwnAddresses(clusterLab())
	host := strings.TrimPrefix(srv.URL, "https://")
	d2 := *d
	d2.Lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	f, ok := d2.ProbeName(context.Background(), Name{DeviceID: "cloud", Host: host, TLS: true}, own)
	if !ok || !f.Insecure || f.Target != srv.URL+"/" || f.Port != 443 || f.Name != host || f.Kind != KindHTTP {
		t.Errorf("found %v %+v", ok, f)
	}
	status.Store(http.StatusBadGateway)
	if _, ok := d2.ProbeName(context.Background(), Name{Host: host, TLS: true}, own); ok {
		t.Error("a name whose app doesn't answer gets no check yet")
	}
	asked.Store(0)
	for _, h := range []string{"stranger.example.com", "nowhere.example.com"} {
		if _, ok := d.ProbeName(context.Background(), Name{Host: h, TLS: true}, own); ok || asked.Load() > 0 {
			t.Errorf("%s was asked", h)
		}
	}
	for a, want := range map[string]bool{"10.1.2.3": true, "100.64.0.0": true, "203.0.113.5": true, "198.51.100.9": false, "2001:db8::1": false, "fd00::1": true} {
		if own(netip.MustParseAddr(a)) != want {
			t.Errorf("own address %s: want %v", a, want)
		}
	}
}
