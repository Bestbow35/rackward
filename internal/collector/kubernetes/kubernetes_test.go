package kubernetes

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func fixtures(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(filepath.Join("..", "..", "..", "testdata", "kubernetes", "synthetic-k3s"))
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	return raw
}

func parse(t *testing.T) *collector.Snapshot {
	t.Helper()
	snap, err := Parse("k3s-lab", fixtures(t))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return snap
}

func TestParseNodes(t *testing.T) {
	snap := parse(t)
	by := map[string]model.Device{}
	for _, d := range snap.Devices {
		by[d.Key] = d
	}
	if d := by["node:node-a"]; len(by) != 3 || d.MgmtIP != "10.0.0.11" || d.Status != model.StatusUp || !d.Observed {
		t.Errorf("node-a: %+v", d)
	}
	if d := by["node:node-b"]; d.Status != model.StatusDown {
		t.Errorf("node-b isn't ready: %+v", d)
	}
	if d := by[clusterKey]; d.Name != "k3s-lab" || d.OSVersion != "v1.31.4+k3s1" || d.Observed {
		t.Errorf("cluster: %+v", d)
	}
}

// TestParseWorkloads: an app is one guest of the cluster, however its pods are called and wherever they are (decision 0139).
func TestParseWorkloads(t *testing.T) {
	snap := parse(t)
	got := map[string]string{}
	for _, w := range snap.Clusters[0].Workloads {
		got[w.ID] = w.Kind + " " + strconv.Itoa(w.Ready) + "/" + strconv.Itoa(w.Want) + " " + string(w.Status) + " " + strings.Join(w.Reasons, "; ")
	}
	want := map[string]string{
		"monitoring/grafana":         "Deployment 1/1 up ",
		"apps/shop":                  "Deployment 1/2 up 1 of 2 ready",
		"apps/broken-api":            "Deployment 0/1 down 0 of 1 ready; main: CrashLoopBackOff",
		"apps/off":                   "Deployment 0/0 down ",
		"apps/shop-db":               "Cluster 1/1 up ",
		"apps/cache":                 "StatefulSet 1/1 up ",
		"apps/big":                   "StatefulSet 0/1 down 0 of 1 ready; no node has room for it",
		"web/hello":                  "Knative service 1/0 up ",
		"kube-system/svclb-traefik":  "DaemonSet 1/2 up 1 of 2 ready",
		"kube-system/kube-apiserver": "Static pod 1/1 up ",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("workloads:\n got %v\nwant %v", got, want)
	}
	health := map[string]model.HealthStatus{}
	for _, h := range snap.Health {
		health[h.Name] = h.Status
	}
	for name, st := range map[string]model.HealthStatus{"monitoring/grafana": model.HealthOK, "apps/shop": model.HealthUnknown,
		"apps/broken-api": model.HealthDegraded, "apps/off": "", "node:node-b": model.HealthDegraded} {
		if health[name] != st {
			t.Errorf("health of %s: %q, want %q", name, health[name], st)
		}
	}
	for _, g := range snap.Guests {
		if g.ParentKey != clusterKey {
			t.Errorf("%s is on %q", g.Name, g.ParentKey)
		}
		if g.Name == "apps/shop" && (g.Image != "docker.io/example/shop:2.1" || g.ImageDigest != "sha256:"+strings.Repeat("1", 64)) {
			t.Errorf("a sidecar's image was taken: %+v", g)
		}
	}
	if len(snap.Guests) != len(want) || !snap.GuestsComplete {
		t.Errorf("%d guests", len(snap.Guests))
	}
}

// An app missing from the cluster was deleted only when all of its lists could be read.
func TestWholeList(t *testing.T) {
	raw := fixtures(t)
	if s := parse(t); !slices.Equal(s.GuestLists, []string{"app:"}) {
		t.Errorf("whole list = %v", s.GuestLists)
	}
	delete(raw, FileStatefulSets)
	if s, err := Parse("k3s-lab", raw); err != nil || len(s.GuestLists) != 0 {
		t.Errorf("without StatefulSets: %v, %v", s, err)
	}
}

// TestNewPodsSameApp: an update gives every pod a new name and may move it; the guest stays the same.
func TestNewPodsSameApp(t *testing.T) {
	raw := fixtures(t)
	before := parse(t)
	raw[FilePods] = []byte(strings.NewReplacer("7d9f8c6b5", "5f6a7b8c9", "x2k4p", "m1n2o", `"nodeName": "node-a"`, `"nodeName": "node-b"`).Replace(string(raw[FilePods])))
	after, err := Parse("k3s-lab", raw)
	if err != nil {
		t.Fatal(err)
	}
	ids := func(s *collector.Snapshot) (out []string) {
		for _, g := range s.Guests {
			out = append(out, g.Key+"|"+g.ParentKey+"|"+g.GuestID)
		}
		return out
	}
	if a, b := ids(before), ids(after); !slices.Equal(a, b) {
		t.Errorf("guests changed:\n%v\n%v", a, b)
	}
}

func TestParseLinksAndRoutes(t *testing.T) {
	snap := parse(t)
	var got []string
	for _, l := range snap.Clusters[0].Links {
		got = append(got, strings.Join([]string{l.Host + l.From, l.To, l.Via, l.Service, l.Env, strconv.Itoa(l.Requests), strconv.Itoa(l.Errors)}, " "))
	}
	slices.Sort(got)
	want := []string{
		"apps/broken-api apps/shop env shop SHOP_URL 0 0", // gone.apps.svc leads nowhere: no line
		"apps/shop apps/cache traffic cache CACHE_HOST 123 3",
		"apps/shop apps/shop-db env shop-db-rw DATABASE_URL 0 0", // by the service's selector: no app is called shop-db-rw
		"apps/shop web/hello traffic   7 0",
		"grafana.example.internal monitoring/grafana ingress grafana  0 0",
		"hello.example.internal web/hello ingress   0 0",
		"shop.example.internal apps/shop ingress shop  0 0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("links:\n got %q\nwant %q", got, want)
	}
	var routes []string
	for _, r := range snap.Routes {
		routes = append(routes, r.Host+r.Path+" "+r.Backend+" "+strconv.FormatBool(r.TLS))
	}
	slices.Sort(routes)
	if want := []string{"grafana.example.internal grafana.monitoring.svc:3000 true", "hello.example.internal web/hello (Knative) true",
		"shop.example.internal/store shop.apps.svc:http false"}; !slices.Equal(routes, want) {
		t.Errorf("routes: %q", routes)
	}
	var ports []string
	for _, s := range snap.Services {
		ports = append(ports, s.DeviceKey+" "+s.Name+" "+strconv.Itoa(s.Port)+" "+s.Addr)
	}
	slices.Sort(ports)
	if want := []string{"app:apps/shop apps/outside 80 10.0.0.200", "app:monitoring/grafana monitoring/grafana 30030 10.0.0.11",
		"node:node-a kube-system/traefik 443 "}; !slices.Equal(ports, want) {
		t.Errorf("ports: %q", ports)
	}
}

func TestNamespaces(t *testing.T) {
	snap, err := parseWithFilter("k", fixtures(t), map[string]bool{"web": true})
	if err != nil || len(snap.Guests) != 1 || snap.Guests[0].Name != "web/hello" || len(snap.Routes) != 1 || len(snap.Services) != 0 {
		t.Errorf("only web: %v, %+v", err, snap)
	}
}

// TestSecretsNeverKept: what an environment variable holds is gone as soon as the answer is decoded.
func TestSecretsNeverKept(t *testing.T) {
	const in = `{"items":[{"metadata":{"name":"a","namespace":"n","annotations":{"x":"hunter2"}},"spec":{"template":{"spec":{"containers":[{"image":"i","args":["hunter2"],"env":[
		{"name":"PASSWORD","value":"hunter2"},{"name":"DB","value":"postgres://db.apps.svc.cluster.local:5432/x?password=hunter2"}]}]}}}}]}`
	out, err := reencode([]byte(in), FileDeployments)
	if err != nil || strings.Contains(string(out), "hunter2") || strings.Contains(string(out), "PASSWORD") || !strings.Contains(string(out), `"db.apps.svc"`) {
		t.Fatalf("%v: %s", err, out)
	}
	again, err := reencode(out, FileDeployments)
	if err != nil || string(again) != string(out) {
		t.Errorf("reading the reduced form changes it: %v\n%s\n%s", err, out, again)
	}
}

func TestFetch(t *testing.T) {
	raw := fixtures(t)
	files := map[string]string{}
	for _, p := range apiParts {
		files[p.path] = p.file
	}
	var prometheusAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if r.URL.Path == "/api/v1/query" {
			prometheusAuth = r.Header.Get("Authorization")
			_, _ = w.Write(raw[FileTraffic])
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret-sa-token" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		switch f := files[r.URL.Path]; f {
		case FileIngresses:
			http.Error(w, "forbidden", http.StatusForbidden)
		case FileDomains, FileGateways, FileListenerSets, FileHTTPRoutes, "":
			http.NotFound(w, r)
		default: // one object per page
			var l struct {
				Items []json.RawMessage `json:"items"`
			}
			if err := json.Unmarshal(raw[f], &l); err != nil {
				t.Error(err)
			}
			i, _ := strconv.Atoi(r.URL.Query().Get("continue"))
			next := ""
			if i+1 < len(l.Items) {
				next = strconv.Itoa(i + 1)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]any{"continue": next}, "items": l.Items[i : i+1]})
		}
	}))
	defer srv.Close()
	c, err := New(config.Kubernetes{Common: config.Common{Name: "test-k8s", Enabled: true, URL: srv.URL}, Token: "secret-sa-token", Prometheus: srv.URL},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := parse(t); len(snap.Guests) != len(want.Guests) || len(snap.Devices) != 3 {
		t.Errorf("read in pages: %d guests, %d devices", len(snap.Guests), len(snap.Devices))
	}
	if prometheusAuth != "" {
		t.Error("the cluster's token went to Prometheus")
	}
	if len(snap.Warnings) != 1 || !strings.Contains(snap.Warnings[0], "ingresses") {
		t.Errorf("a list it may not read is a warning, a missing Knative or Gateway API is none: %v", snap.Warnings)
	}
}

// TestEntrances: where the cluster's names are answered, and the certificates it serves there, kept with the cluster
// (decision 0143).
func TestEntrances(t *testing.T) {
	snap := parse(t)
	c := snap.Clusters[0]
	if want := []string{"10.0.0.11", "10.0.0.12"}; !slices.Equal(c.Entrances, want) || !slices.Equal(c.Nodes, want) {
		t.Errorf("entrances %v, nodes %v", c.Entrances, c.Nodes)
	}
	certs := map[string]model.HealthStatus{}
	for _, h := range snap.Health {
		if h.Kind == model.HealthCert {
			certs[h.DeviceKey+" "+h.Name] = h.Status
		}
	}
	if certs[clusterKey+" grafana.example.internal"] != model.HealthOK || certs[clusterKey+" hello.example.internal"] != model.HealthUnknown ||
		len(certs) != 2 || !slices.Contains(snap.HealthRead, clusterKey) {
		t.Errorf("certificates %v, read %v", certs, snap.HealthRead)
	}
	// Not due: nothing is said, so the last reading stays.
	raw := fixtures(t)
	delete(raw, FileCerts)
	if later, err := Parse("k3s-lab", raw); err != nil || slices.Contains(later.HealthRead, clusterKey) {
		t.Errorf("read without certificates: %v", err)
	}
	// Ingresses that name no address are answered on every node.
	if got := entrances([]Ingress{{}}, nil, map[string]string{"10.0.0.12": "b", "10.0.0.11": "a"}); !slices.Equal(got, c.Nodes) {
		t.Errorf("without an address: %v", got)
	}
}
