package kubernetes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParseSyntheticK3s(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "testdata", "kubernetes", "synthetic-k3s")
	raw, err := collector.ReadRaw(dir)
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	snap, err := Parse("k3s-lab", raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(snap.Devices) != 2 {
		t.Fatalf("want 2 nodes, got %d", len(snap.Devices))
	}
	if snap.Devices[0].Name != "node-a" || snap.Devices[0].MgmtIP != "10.0.0.11" || snap.Devices[0].Status != model.StatusUp {
		t.Errorf("unexpected node-a: %+v", snap.Devices[0])
	}
	if snap.Devices[1].Name != "node-b" || snap.Devices[1].Status != model.StatusDown {
		t.Errorf("unexpected node-b (expected Down): %+v", snap.Devices[1])
	}

	// Completed Job pod should be skipped; 2 active pods remain.
	if len(snap.Guests) != 2 {
		t.Fatalf("want 2 active pods, got %d", len(snap.Guests))
	}
	byKey := map[string]model.Device{}
	for _, g := range snap.Guests {
		byKey[g.Key] = g
	}
	if g := byKey["pod:monitoring/grafana-0"]; g.Status != model.StatusUp || g.ParentKey != "node:node-a" {
		t.Errorf("unexpected grafana pod: %+v", g)
	}
	if g := byKey["pod:apps/broken-api-0"]; g.Status != model.StatusDown {
		t.Errorf("expected CrashLoopBackOff pod to be StatusDown, got %+v", g)
	}

	// NodePort service (30030) should be discovered as a service hint.
	if len(snap.Services) != 1 || snap.Services[0].Port != 30030 {
		t.Errorf("want 1 NodePort service on 30030, got %+v", snap.Services)
	}

	// Ingress route should be discovered with TLS=true.
	if len(snap.Routes) != 1 || snap.Routes[0].Host != "grafana.lab.local" || !snap.Routes[0].TLS {
		t.Errorf("unexpected routes: %+v", snap.Routes)
	}
}

func TestFetchWithBearerAuthAndOptional403(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "testdata", "kubernetes", "synthetic-k3s")
	fixtures, err := collector.ReadRaw(dir)
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET only, got %s", r.Method)
		}
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/v1/nodes":
			_, _ = w.Write(fixtures[FileNodes])
		case "/api/v1/pods":
			_, _ = w.Write(fixtures[FilePods])
		case "/api/v1/services":
			_, _ = w.Write(fixtures[FileServices])
		case "/apis/networking.k8s.io/v1/ingresses":
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := New(config.Kubernetes{
		Common: config.Common{Name: "test-k8s", Enabled: true, URL: srv.URL},
		Token:  "secret-sa-token",
	}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if gotAuth != "Bearer secret-sa-token" {
		t.Errorf("want Bearer header, got %q", gotAuth)
	}
	if len(snap.Devices) != 2 {
		t.Errorf("want 2 nodes, got %d", len(snap.Devices))
	}
	if len(snap.Warnings) == 0 || !strings.Contains(snap.Warnings[0], "ingresses") {
		t.Errorf("expected warning for forbidden ingresses, got %v", snap.Warnings)
	}
}
