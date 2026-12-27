package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestClassifyWorkload(t *testing.T) {
	cases := []struct {
		ns, name string
		role     string
		layer    int
		sys      bool
	}{
		{"kube-system", "coredns", "infra", 2, true},
		{"cnpg-system", "operator", "infra", 2, true},
		{"default", "postgres-cluster", "db", 2, false},
		{"apps", "postgres-exporter", "observability", 2, false},
		{"apps", "redis", "cache", 2, false},
		{"mailpit", "mailpit", "mail", 2, false},
		{"monitoring", "prometheus", "observability", 2, false},
		{"apps", "vault", "secrets", 2, false},
		{"apps", "vaultwarden", "app", 1, false},
		{"apps", "web-frontend", "app", 1, false},
	}
	for _, tc := range cases {
		if r, l, s := classifyWorkload(tc.ns, tc.name); r != tc.role || l != tc.layer || s != tc.sys {
			t.Errorf("classifyWorkload(%q,%q) = (%q,%d,%v), want (%q,%d,%v)", tc.ns, tc.name, r, l, s, tc.role, tc.layer, tc.sys)
		}
	}
}

func TestInferProtocol(t *testing.T) {
	for _, x := range [][3]string{{"mailpit", "SMTP_HOST", "smtp"}, {"postgres-cluster-rw", "DATABASE_URL", "postgres"}, {"api-backend", "API_URL", "http"},
		{"portal", "UPGRADE_URL", "http"}} {
		if got := inferProtocol(x[0], x[1]); got != x[2] {
			t.Errorf("%s %s: %q, want %q", x[0], x[1], got, x[2])
		}
	}
}

// TestClusterGraphAPI: the page reads what the last scan stored, and a domain's chain ends at its app (decision 0139).
func TestClusterGraphAPI(t *testing.T) {
	st, state := labStore(t)
	app := diff.Device{Device: model.Device{ID: "shop", Kind: model.KindOther, Name: "apps/shop", GuestKind: model.GuestContainer, GuestID: "apps/shop",
		Status: model.StatusUp, Source: "kubernetes", PortNote: model.PortNoteCluster}, Present: true}
	next := &diff.State{Devices: append(state.Devices, app),
		Routes: []model.Route{{Proxy: "kubernetes", Host: "shop.example.com", Backend: "shop.apps.svc:80", TLS: true, Enabled: true, Source: "k3s"}},
		Clusters: []diff.ClusterState{{ReadAt: time.Now().UTC(), Cluster: model.Cluster{Source: "k3s",
			Workloads: []model.ClusterWorkload{
				{ID: "apps/shop", Namespace: "apps", Name: "shop", Kind: "Deployment", Ready: 1, Want: 2, Status: model.StatusUp, DeviceID: "shop", Reasons: []string{"1 of 2 ready"}},
				{ID: "apps/db", Namespace: "apps", Name: "db", Kind: "StatefulSet", Ready: 1, Want: 1, Status: model.StatusUp},
				{ID: "apps/old", Namespace: "apps", Name: "old", Kind: "Deployment", Status: model.StatusDown}},
			Links: []model.ClusterLink{{Host: "shop.example.com", To: "apps/shop", Via: model.ViaIngress, TLS: true, Service: "shop"},
				{From: "apps/shop", To: "apps/db", Via: model.ViaEnv, Service: "db", Env: "PG_HOST"}}}}}}
	if _, err := st.SaveCycle(context.Background(), next, nil, nil); err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	resp, body := do(t, nil, "GET", srv.URL+"/api/cluster-graph", "")
	var got struct {
		Clusters []ClusterDTO `json:"clusters"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || resp.StatusCode != 200 || len(got.Clusters) != 1 {
		t.Fatalf("%d %v %s", resp.StatusCode, err, body)
	}
	c := got.Clusters[0]
	if len(c.Nodes) != 4 || c.Nodes[2].Status != "off" || c.Nodes[0].Status != "warning" || c.Nodes[0].DeviceID != "shop" || c.Nodes[3].ID != "domain/shop.example.com" {
		t.Errorf("nodes: %+v", c.Nodes)
	}
	if len(c.Edges) != 2 || c.Edges[0].From != "domain/shop.example.com" || c.Edges[0].Protocol != "https" || c.Edges[1].Protocol != "postgres" {
		t.Errorf("edges: %+v", c.Edges)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/routes", "")
	var routes struct {
		Routes []RouteDTO `json:"routes"`
	}
	if err := json.Unmarshal([]byte(body), &routes); err != nil || len(routes.Routes) != 1 || routes.Routes[0].DeviceID != "shop" || !routes.Routes[0].Resolved {
		t.Errorf("the domain's chain: %v %s", err, body)
	}
}

// The cluster names its machines as Kubernetes does; one the user renamed is still found (decision 0142).
func TestClusterRenamedMachine(t *testing.T) {
	c := diff.ClusterState{Cluster: model.Cluster{Source: "k3s", Workloads: []model.ClusterWorkload{
		{ID: "media/player", Namespace: "media", Name: "player", Kind: "Deployment", Ready: 1, Want: 1, Status: model.StatusUp, Nodes: []string{"node-1"}},
	}}}
	st := &diff.State{Devices: []diff.Device{
		{ID: "d1", Name: "Closet server", ReportedName: "node-1", ManualFields: []string{"name"}, Sources: []string{"k3s"}},
	}}
	got := clusterDTO(st, &c)
	if len(got.Nodes) != 1 || len(got.Nodes[0].Hosts) != 1 || got.Nodes[0].Hosts[0].DeviceID != "d1" {
		t.Errorf("nodes = %+v, want the renamed machine under its app", got.Nodes)
	}
}

// TestClusterNamesEverywhere: a cluster app's name leads to its check and its certificate, and a port forward to any of the
// cluster's machines to what answers there (decision 0143).
func TestClusterNamesEverywhere(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	na := now.Add(60 * 24 * time.Hour)
	app := func(id string) diff.Device {
		d := dev(id, "apps/"+id, model.KindOther, "k3s", model.GuestContainer)
		d.PortNote = model.PortNoteCluster
		return d
	}
	st := &diff.State{
		Devices: []diff.Device{dev("gw", "gw-01", model.KindRouter, "", ""), dev("n1", "node-1", model.KindServer, "", ""), dev("n2", "node-2", model.KindServer, "", ""),
			dev("k3s", "k3s", model.KindOther, "", ""), app("shop"), app("traefik"), app("git")},
		Addresses: []model.Address{{DeviceID: "n1", IP: "10.0.0.11"}, {DeviceID: "n2", IP: "10.0.0.12"}},
		Services:  []model.Service{{DeviceID: "traefik", Port: 443, Addr: "10.0.0.11"}, {DeviceID: "git", Port: 22, Addr: "10.0.0.200"}},
		Routes: []model.Route{{Proxy: "kubernetes", Source: "k3s", DeviceID: "n1", Host: "shop.example.com", Backend: "shop.apps.svc:80", TLS: true, Enabled: true},
			{Proxy: "kubernetes", Source: "k3s", DeviceID: "n1", Host: "plain.example.com", Backend: "shop.apps.svc:80", Enabled: true}},
		Health: []diff.HealthItem{{Health: model.Health{DeviceID: "k3s", Kind: model.HealthCert, Name: "shop.example.com", Status: model.HealthOK, NotAfter: &na}, ReadAt: now}},
		Routers: []model.RouterInfo{{Source: "gw", DeviceID: "gw", Forwards: []model.Forward{
			{Name: "web", Protocol: "tcp", ExtPort: "443", IntIP: "10.0.0.12", Enabled: true}, {Name: "git", Protocol: "tcp", ExtPort: "2222", IntIP: "10.0.0.200", IntPort: "22", Enabled: true}}}},
		Clusters: []diff.ClusterState{{Cluster: model.Cluster{Source: "k3s", DeviceID: "k3s", Nodes: []string{"10.0.0.11", "10.0.0.12"}, Entrances: []string{"10.0.0.11", "10.0.0.12"},
			Workloads: []model.ClusterWorkload{{ID: "apps/shop", DeviceID: "shop"}},
			Links:     []model.ClusterLink{{Host: "shop.example.com", To: "apps/shop", Service: "shop"}, {Host: "plain.example.com", To: "apps/shop", Service: "shop"}}}}},
	}
	svcs := []store.Service{{ID: 7, DeviceID: "shop", Name: "shop.example.com", Port: 443, Protocol: "https", Source: store.ServiceName, Check: store.Check{Status: "up", Target: "https://shop.example.com/"}},
		{ID: 8, DeviceID: "traefik", Name: "way in", Port: 443, Protocol: "https", Source: store.ServiceScan, Check: store.Check{Status: "up", Target: "https://10.0.0.11:443/"}}}
	by := map[string]RouteDTO{}
	for _, r := range buildRoutes(st, svcs, now) {
		by[r.Host] = r
	}
	if r := by["shop.example.com"]; r.ServiceID != 7 || r.DeviceID != "shop" || r.Cert == nil || r.Chain[0].Status != "up" {
		t.Errorf("the name's check and certificate: %+v", r)
	}
	if r := by["plain.example.com"]; r.ServiceID != 0 || r.DeviceID != "shop" || r.Cert != nil {
		t.Errorf("a name without a check: %+v", r)
	}
	got := map[string]ExposureDTO{}
	for _, x := range buildExposure(st, svcs, nil, now).Items {
		got[x.Kind+" "+x.Host+x.ExtPort] = x
	}
	if len(got) != 3 {
		t.Errorf("exposed: %+v", got)
	}
	if x := got["domain shop.example.com443"]; x.DeviceID != "shop" || x.ServiceID != 7 {
		t.Errorf("a name behind a forward to the other machine: %+v", x)
	}
	if x := got["forward 443"]; x.DeviceID != "traefik" || x.ServiceID != 8 {
		t.Errorf("the forward itself: %+v", x)
	}
	if x := got["forward 2222"]; x.DeviceID != "git" {
		t.Errorf("a forward to the load balancer's address: %+v", x)
	}
}

func TestWorkloadIcon(t *testing.T) {
	for _, x := range [][3]string{
		{"immich-postgres", "docker.io/tensorchord/pgvecto-rs:pg16-v0.2.1", "postgresql"},
		{"immich-server", "ghcr.io/immich-app/immich-server:v1.124.2", "immich"},
		{"redis", "docker.io/valkey/valkey:8.0", "valkey"},
		{"authentik", "ghcr.io/goauthentik/server:2024.12.1", "authentik"},
		{"mosquitto", "docker.io/library/eclipse-mosquitto@sha256:00", "mosquitto"}, //nolint:misspell // its name
		{"cert-manager", "ghcr.io/jetstack/cert-manager-controller:v1.16.2", "cert-manager"},
		{"traefik", "docker.io/rancher/mirrored-library-traefik:2.11.10", "traefik"},
		{"corner-shop", "docker.io/example/shop:2.1", ""},
	} {
		light, _ := workloadIcon(x[0], x[1])
		if got := strings.TrimPrefix(strings.SplitN(light, "?", 2)[0], "/api/home/icons/bundled/"); got != x[2] {
			t.Errorf("%s: %q, want %q", x[0], got, x[2])
		}
	}
}
