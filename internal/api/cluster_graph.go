package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ClusterNode represents one logical Kubernetes/Knative service, domain, or datastore.
type ClusterNode struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	Kind      string   `json:"kind"`     // domain | app | agent | db | cache | storage | ai | mail | secrets | observability | ci | infra
	Layer     int      `json:"layer"`    // 0 = entry/domains, 1 = apps/agents, 2 = data/ai/core
	Status    string   `json:"status"`   // up | warn | down
	Replicas  string   `json:"replicas"` // e.g. "2/2"
	Hosts     []string `json:"hosts,omitempty"`
	Subtitle  string   `json:"subtitle,omitempty"`
	System    bool     `json:"system,omitempty"`
}

// ClusterEdge represents a directed dependency or live traffic edge between two ClusterNodes.
type ClusterEdge struct {
	ID       string `json:"id"`
	From     string `json:"from"`
	To       string `json:"to"`
	Protocol string `json:"protocol"` // https | http | postgres | redis | s3 | smtp | secrets | ai | metrics | tcp
	Source   string `json:"source"`   // istio | knative | ingress | infisical | env
	Req1h    int    `json:"req_1h,omitempty"`
	Err1h    int    `json:"err_1h,omitempty"`
	Label    string `json:"label,omitempty"`
}

// ClusterGraphDTO is returned by GET /api/cluster-graph.
type ClusterGraphDTO struct {
	Nodes      []ClusterNode `json:"nodes"`
	Edges      []ClusterEdge `json:"edges"`
	Namespaces []string      `json:"namespaces"`
	UpdatedAt  time.Time     `json:"updated_at"`
	Error      string        `json:"error,omitempty"`
}

var (
	cgMu      sync.Mutex
	cgCached  *ClusterGraphDTO
	cgExpires time.Time

	svcHostRe = regexp.MustCompile(`([a-z0-9-]+)\.([a-z0-9-]+)\.svc(?:\.cluster\.local)?`)
)

func (s *server) clusterGraph(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("refresh") == "1"
	cgMu.Lock()
	if !force && cgCached != nil && time.Now().Before(cgExpires) {
		dto := cgCached
		cgMu.Unlock()
		writeJSON(w, http.StatusOK, dto)
		return
	}
	cgMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	dto := buildClusterGraph(ctx)

	cgMu.Lock()
	cgCached = dto
	cgExpires = time.Now().Add(15 * time.Second)
	cgMu.Unlock()
	writeJSON(w, http.StatusOK, dto)
}

func buildClusterGraph(ctx context.Context) *ClusterGraphDTO {
	out := &ClusterGraphDTO{
		Nodes:      []ClusterNode{},
		Edges:      []ClusterEdge{},
		Namespaces: []string{},
		UpdatedAt:  time.Now().UTC(),
	}

	k8sHost := os.Getenv("KUBERNETES_SERVICE_HOST")
	k8sPort := os.Getenv("KUBERNETES_SERVICE_PORT")
	if k8sHost == "" || k8sPort == "" {
		out.Error = "Kubernetes in-cluster environment not detected (run Rackward inside a Kubernetes cluster to view the Cluster Service Graph)"
		return out
	}
	tokenBytes, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/token")
	if err != nil {
		out.Error = "ServiceAccount token not readable: " + err.Error()
		return out
	}
	token := strings.TrimSpace(string(tokenBytes))
	baseURL := "https://" + net.JoinHostPort(k8sHost, k8sPort)

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if ca, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"); err == nil {
		pool := x509.NewCertPool()
		if pool.AppendCertsFromPEM(ca) {
			tlsCfg.RootCAs = pool
		}
	}
	hc := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsCfg}}

	kget := func(path string, dst any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := hc.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return err
		}
		return json.Unmarshal(b, dst)
	}

	nodesByID := map[string]*ClusterNode{}
	edgesByKey := map[string]*ClusterEdge{}
	addNode := func(n ClusterNode) {
		if existing, ok := nodesByID[n.ID]; ok {
			if existing.Replicas == "" && n.Replicas != "" {
				existing.Replicas = n.Replicas
			}
			if len(existing.Hosts) == 0 && len(n.Hosts) > 0 {
				existing.Hosts = n.Hosts
			}
			return
		}
		cp := n
		nodesByID[n.ID] = &cp
	}
	addEdge := func(e ClusterEdge) {
		if e.From == "" || e.To == "" || e.From == e.To {
			return
		}
		key := e.From + "->" + e.To + "|" + e.Protocol
		if existing, ok := edgesByKey[key]; ok {
			existing.Req1h += e.Req1h
			existing.Err1h += e.Err1h
			if existing.Req1h > 0 && existing.Label == "" {
				existing.Label = fmt.Sprintf("%d req/1h", existing.Req1h)
			}
			return
		}
		e.ID = key
		cp := e
		edgesByKey[key] = &cp
	}

	// 1. Pods → map workload labels to physical K8s nodes
	var podList struct {
		Items []struct {
			Metadata struct {
				Namespace string            `json:"namespace"`
				Labels    map[string]string `json:"labels"`
			} `json:"metadata"`
			Spec struct {
				NodeName string `json:"nodeName"`
			} `json:"spec"`
			Status struct {
				Phase string `json:"phase"`
			} `json:"status"`
		} `json:"items"`
	}
	hostsByApp := map[string]map[string]bool{}
	if err := kget("/api/v1/pods", &podList); err == nil {
		for _, p := range podList.Items {
			if p.Status.Phase != "Running" || p.Spec.NodeName == "" {
				continue
			}
			app := p.Metadata.Labels["app"]
			if app == "" {
				app = p.Metadata.Labels["app.kubernetes.io/name"]
			}
			if app == "" {
				app = p.Metadata.Labels["cnpg.io/cluster"]
			}
			if app != "" {
				key := p.Metadata.Namespace + "/" + app
				if hostsByApp[key] == nil {
					hostsByApp[key] = map[string]bool{}
				}
				hostsByApp[key][p.Spec.NodeName] = true
			}
		}
	}

	// 2. Deployments & StatefulSets
	type wlItem struct {
		Metadata struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
		Spec struct {
			Replicas *int `json:"replicas"`
			Template struct {
				Spec struct {
					Containers []struct {
						Env []struct {
							Name  string `json:"name"`
							Value string `json:"value"`
						} `json:"env"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
		Status struct {
			ReadyReplicas int `json:"readyReplicas"`
		} `json:"status"`
	}
	var depList, stsList struct {
		Items []wlItem `json:"items"`
	}
	_ = kget("/apis/apps/v1/deployments", &depList)
	_ = kget("/apis/apps/v1/statefulsets", &stsList)

	allWL := append(depList.Items, stsList.Items...)
	nsSet := map[string]bool{}

	for _, w := range allWL {
		ns, name := w.Metadata.Namespace, w.Metadata.Name
		id := ns + "/" + name
		desired := 1
		if w.Spec.Replicas != nil {
			desired = *w.Spec.Replicas
		}
		if desired == 0 {
			continue
		}
		ready := w.Status.ReadyReplicas
		st := "up"
		if ready == 0 {
			st = "down"
		} else if ready < desired {
			st = "warn"
		}
		kind, layer, sys := classifyWorkload(ns, name)
		var hosts []string
		for h := range hostsByApp[id] {
			hosts = append(hosts, h)
		}
		sort.Strings(hosts)
		addNode(ClusterNode{
			ID:        id,
			Name:      name,
			Namespace: ns,
			Kind:      kind,
			Layer:     layer,
			Status:    st,
			Replicas:  fmt.Sprintf("%d/%d", ready, desired),
			Hosts:     hosts,
			System:    sys,
		})
		if !sys {
			nsSet[ns] = true
		}
	}

	// 3. Generic in-cluster service references from plain (non-secret) env values
	for _, w := range allWL {
		fromID := w.Metadata.Namespace + "/" + w.Metadata.Name
		if _, ok := nodesByID[fromID]; !ok {
			continue
		}
		for _, c := range w.Spec.Template.Spec.Containers {
			for _, env := range c.Env {
				v := strings.ToLower(env.Value)
				if v == "" {
					continue
				}
				for _, m := range svcHostRe.FindAllStringSubmatch(v, -1) {
					svcName, svcNS := m[1], m[2]
					targetID := svcNS + "/" + svcName
					if _, ok := nodesByID[targetID]; !ok {
						// Match CloudNativePG -rw/-ro service suffix to its Cluster node
						trimmed := strings.TrimSuffix(strings.TrimSuffix(svcName, "-rw"), "-ro")
						if _, ok2 := nodesByID[svcNS+"/"+trimmed]; ok2 {
							targetID = svcNS + "/" + trimmed
						} else {
							continue
						}
					}
					proto := inferProtocol(svcName, env.Name)
					addEdge(ClusterEdge{From: fromID, To: targetID, Protocol: proto, Source: "env", Label: proto})
				}
			}
		}
	}

	// 4. CloudNativePG clusters (optional CRD)
	var cnpg struct {
		Items []struct {
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
			Status struct {
				Instances      int    `json:"instances"`
				ReadyInstances int    `json:"readyInstances"`
				CurrentPrimary string `json:"currentPrimary"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := kget("/apis/postgresql.cnpg.io/v1/clusters", &cnpg); err == nil {
		for _, c := range cnpg.Items {
			id := c.Metadata.Namespace + "/" + c.Metadata.Name
			st := "up"
			if c.Status.ReadyInstances < c.Status.Instances {
				st = "warn"
			}
			addNode(ClusterNode{
				ID: id, Name: c.Metadata.Name, Namespace: c.Metadata.Namespace,
				Kind: "db", Layer: 2, Status: st,
				Replicas: fmt.Sprintf("%d/%d", c.Status.ReadyInstances, c.Status.Instances),
				Subtitle: "CloudNativePG (" + c.Status.CurrentPrimary + ")",
			})
			nsSet[c.Metadata.Namespace] = true
		}
	}

	// 5. Knative DomainMappings (optional CRD) → Layer 0 domain nodes
	var dmList struct {
		Items []struct {
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
			Spec struct {
				Ref struct {
					Name string `json:"name"`
				} `json:"ref"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := kget("/apis/serving.knative.dev/v1beta1/domainmappings", &dmList); err == nil {
		for _, dm := range dmList.Items {
			domID := "domain/" + dm.Metadata.Name
			addNode(ClusterNode{
				ID: domID, Name: dm.Metadata.Name, Namespace: dm.Metadata.Namespace,
				Kind: "domain", Layer: 0, Status: "up", Subtitle: "Knative DomainMapping",
			})
			target := dm.Metadata.Namespace + "/" + dm.Spec.Ref.Name
			if _, ok := nodesByID[target]; !ok {
				addNode(ClusterNode{
					ID: target, Name: dm.Spec.Ref.Name, Namespace: dm.Metadata.Namespace,
					Kind: "app", Layer: 1, Status: "up",
				})
			}
			addEdge(ClusterEdge{From: domID, To: target, Protocol: "https", Source: "knative", Label: "HTTPS"})
			nsSet[dm.Metadata.Namespace] = true
		}
	}

	// 6. Standard networking.k8s.io/v1 Ingresses → Layer 0 domain nodes
	var ingList struct {
		Items []struct {
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
			Spec struct {
				TLS []struct {
					Hosts []string `json:"hosts"`
				} `json:"tls"`
				Rules []struct {
					Host string `json:"host"`
					HTTP *struct {
						Paths []struct {
							Backend struct {
								Service *struct {
									Name string `json:"name"`
								} `json:"service"`
							} `json:"backend"`
						} `json:"paths"`
					} `json:"http"`
				} `json:"rules"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := kget("/apis/networking.k8s.io/v1/ingresses", &ingList); err == nil {
		for _, ing := range ingList.Items {
			tlsHosts := map[string]bool{}
			for _, t := range ing.Spec.TLS {
				for _, h := range t.Hosts {
					tlsHosts[strings.ToLower(h)] = true
				}
			}
			for _, rule := range ing.Spec.Rules {
				host := strings.ToLower(strings.TrimSpace(rule.Host))
				if host == "" || rule.HTTP == nil {
					continue
				}
				domID := "domain/" + host
				addNode(ClusterNode{
					ID: domID, Name: host, Namespace: ing.Metadata.Namespace,
					Kind: "domain", Layer: 0, Status: "up", Subtitle: "Kubernetes Ingress",
				})
				proto := "http"
				if tlsHosts[host] {
					proto = "https"
				}
				for _, p := range rule.HTTP.Paths {
					if p.Backend.Service != nil && p.Backend.Service.Name != "" {
						target := ing.Metadata.Namespace + "/" + p.Backend.Service.Name
						if _, ok := nodesByID[target]; ok {
							addEdge(ClusterEdge{From: domID, To: target, Protocol: proto, Source: "ingress", Label: strings.ToUpper(proto)})
						}
					}
				}
			}
		}
	}

	// 7. InfisicalSecrets (optional CRD) → secrets sync edges
	var infList struct {
		Items []struct {
			Metadata struct {
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := kget("/apis/secrets.infisical.com/v1alpha1/infisicalsecrets", &infList); err == nil && len(infList.Items) > 0 {
		var infTarget string
		for id, n := range nodesByID {
			if n.Kind == "secrets" {
				infTarget = id
				break
			}
		}
		if infTarget != "" {
			for _, inf := range infList.Items {
				for id, n := range nodesByID {
					if n.Namespace == inf.Metadata.Namespace && n.Layer == 1 {
						addEdge(ClusterEdge{From: id, To: infTarget, Protocol: "secrets", Source: "infisical", Label: "Infisical"})
					}
				}
			}
		}
	}

	// 8. Live Istio service-to-service traffic from Prometheus (optional, via PROMETHEUS_URL)
	promURL := strings.TrimSpace(os.Getenv("PROMETHEUS_URL"))
	if promURL != "" {
		q := url.QueryEscape(`sum by (source_workload_namespace, source_workload, destination_workload_namespace, destination_workload, response_code) (increase(istio_requests_total[1h])) > 0`)
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(promURL, "/")+"/api/v1/query?query="+q, nil); err == nil {
			phc := &http.Client{Timeout: 5 * time.Second}
			if resp, err := phc.Do(req); err == nil {
				defer resp.Body.Close()
				var pr struct {
					Data struct {
						Result []struct {
							Metric map[string]string `json:"metric"`
							Value  []any             `json:"value"`
						} `json:"result"`
					} `json:"data"`
				}
				if json.NewDecoder(resp.Body).Decode(&pr) == nil {
					for _, r := range pr.Data.Result {
						sns, sw := r.Metric["source_workload_namespace"], r.Metric["source_workload"]
						dns, dw := r.Metric["destination_workload_namespace"], r.Metric["destination_workload"]
						code := r.Metric["response_code"]
						if sw == "" || dw == "" || sw == "unknown" || dw == "unknown" {
							continue
						}
						var cnt int
						if len(r.Value) == 2 {
							if s, ok := r.Value[1].(string); ok {
								if f, err := strconv.ParseFloat(s, 64); err == nil {
									cnt = int(f + 0.5)
								}
							}
						}
						if cnt == 0 {
							continue
						}
						fromID, toID := sns+"/"+sw, dns+"/"+dw
						if _, ok := nodesByID[fromID]; !ok {
							continue
						}
						if _, ok := nodesByID[toID]; !ok {
							continue
						}
						errCnt := 0
						if strings.HasPrefix(code, "5") {
							errCnt = cnt
						}
						addEdge(ClusterEdge{
							From: fromID, To: toID, Protocol: "http", Source: "istio",
							Req1h: cnt, Err1h: errCnt, Label: fmt.Sprintf("%d req/1h", cnt),
						})
					}
				}
			}
		}
	}

	for _, n := range nodesByID {
		out.Nodes = append(out.Nodes, *n)
	}
	sort.Slice(out.Nodes, func(i, j int) bool {
		if out.Nodes[i].Layer != out.Nodes[j].Layer {
			return out.Nodes[i].Layer < out.Nodes[j].Layer
		}
		return out.Nodes[i].ID < out.Nodes[j].ID
	})
	for _, e := range edgesByKey {
		out.Edges = append(out.Edges, *e)
	}
	sort.Slice(out.Edges, func(i, j int) bool { return out.Edges[i].ID < out.Edges[j].ID })
	for ns := range nsSet {
		out.Namespaces = append(out.Namespaces, ns)
	}
	sort.Strings(out.Namespaces)
	return out
}

func inferProtocol(svcName, envName string) string {
	s := strings.ToLower(svcName + " " + envName)
	switch {
	case strings.Contains(s, "postgres") || strings.Contains(s, "pg"):
		return "postgres"
	case strings.Contains(s, "redis") || strings.Contains(s, "valkey"):
		return "redis"
	case strings.Contains(s, "minio") || strings.Contains(s, "s3"):
		return "s3"
	case strings.Contains(s, "mail") || strings.Contains(s, "smtp"):
		return "smtp"
	case strings.Contains(s, "infisical") || strings.Contains(s, "vault"):
		return "secrets"
	case strings.Contains(s, "prometheus") || strings.Contains(s, "loki"):
		return "metrics"
	default:
		return "http"
	}
}

func classifyWorkload(ns, name string) (kind string, layer int, system bool) {
	ln, lns := strings.ToLower(name), strings.ToLower(ns)
	if lns == "kube-system" || lns == "istio-system" || lns == "kourier-system" || lns == "knative-serving" || lns == "cert-manager" || lns == "cnpg-system" || lns == "kyverno" || lns == "falco" || lns == "velero" {
		return "infra", 2, true
	}
	switch {
	case strings.Contains(ln, "postgres") || strings.Contains(ln, "mysql") || strings.Contains(ln, "mariadb") || strings.Contains(ln, "database"):
		return "db", 2, false
	case strings.Contains(ln, "redis") || strings.Contains(ln, "valkey") || strings.Contains(ln, "memcached"):
		return "cache", 2, false
	case strings.Contains(ln, "minio") || strings.Contains(ln, "garage"):
		return "storage", 2, false
	case strings.Contains(ln, "mailpit") || strings.Contains(ln, "mailhog") || strings.Contains(ln, "postfix"):
		return "mail", 2, false
	case strings.Contains(ln, "infisical") || strings.Contains(ln, "vault"):
		return "secrets", 2, false
	case strings.Contains(ln, "prometheus") || strings.Contains(ln, "loki") || strings.Contains(ln, "grafana") || strings.Contains(ln, "exporter") || strings.Contains(ln, "promtail"):
		return "observability", 2, false
	case strings.Contains(ln, "harbor") || strings.Contains(ln, "gitlab") || strings.Contains(ln, "argocd"):
		return "ci", 2, false
	case strings.Contains(ln, "agent") || lns == "kagent":
		return "agent", 1, false
	default:
		return "app", 1, false
	}
}
