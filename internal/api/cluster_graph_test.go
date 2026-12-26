package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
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

// The cluster names its machines as Kubernetes does; one the user renamed is still found (decision 0140).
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
