package api

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Columns of the cluster page: names lead to apps, and apps use what is behind them.
const (
	layerNames = iota
	layerApps
	layerBehind
)

// ClusterNode is an app of a cluster, or a domain name that leads to one.
type ClusterNode struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Namespace string       `json:"namespace,omitempty"`
	Kind      string       `json:"kind"` // what Kubernetes calls it, or "domain"
	Role      string       `json:"role"` // app | agent | db | cache | storage | mail | secrets | observability | ci | infra | domain
	Layer     int          `json:"layer"`
	Status    string       `json:"status,omitempty"` // up | warning | down | off; "" for a domain
	Ready     int          `json:"ready"`
	Want      int          `json:"want"`
	Reasons   []string     `json:"reasons"`
	Image     string       `json:"image,omitempty"`
	DeviceID  string       `json:"device_id,omitempty"`
	Hosts     []ClusterRef `json:"hosts"`            // the machines its pods are on
	System    bool         `json:"system,omitempty"` // part of Kubernetes itself
}

// ClusterRef is a machine of the cluster.
type ClusterRef struct {
	Name     string `json:"name"`
	DeviceID string `json:"device_id,omitempty"`
}

// ClusterEdge is a use: From a node to a node, by ID.
type ClusterEdge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Protocol string `json:"protocol"` // https | http | postgres | mysql | redis | s3 | smtp | secrets | metrics | tcp
	Via      string `json:"via"`      // ingress | env | traffic (model.Via…)
	Service  string `json:"service,omitempty"`
	Env      string `json:"env,omitempty"`
	Requests int    `json:"requests,omitempty"` // in the last hour
	Errors   int    `json:"errors,omitempty"`
}

// ClusterDTO is one cluster with its graph.
type ClusterDTO struct {
	Source     string        `json:"source"`
	DeviceID   string        `json:"device_id,omitempty"`
	ReadAt     time.Time     `json:"read_at"`
	Nodes      []ClusterNode `json:"nodes"`
	Edges      []ClusterEdge `json:"edges"`
	Namespaces []string      `json:"namespaces"`
}

// clusterGraph is GET /api/cluster-graph: every cluster's apps and what uses what, from the last scan (decision 0139).
func (s *server) clusterGraph(w http.ResponseWriter, r *http.Request) {
	ix, _, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	out := []ClusterDTO{}
	for i := range ix.st.Clusters {
		out = append(out, clusterDTO(ix.st, &ix.st.Clusters[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"clusters": out})
}

func clusterDTO(st *diff.State, c *diff.ClusterState) ClusterDTO {
	out := ClusterDTO{Source: c.Source, DeviceID: c.DeviceID, ReadAt: c.ReadAt, Nodes: []ClusterNode{}, Edges: []ClusterEdge{}, Namespaces: []string{}}
	// The cluster's machines, by the name Kubernetes has for them.
	hosts := map[string]string{}
	for i := range st.Devices {
		if d := &st.Devices[i]; !d.IsGuest() && slices.Contains(d.Sources, c.Source) {
			for _, n := range []string{d.Hostname, d.Name} {
				if n != "" {
					hosts[strings.ToLower(n)] = d.ID
				}
			}
		}
	}
	for _, x := range c.Workloads {
		role, layer, system := classifyWorkload(x.Namespace, x.Name)
		n := ClusterNode{ID: x.ID, Name: x.Name, Namespace: x.Namespace, Kind: x.Kind, Role: role, Layer: layer, System: system,
			Status: string(x.Status), Ready: x.Ready, Want: x.Want, Reasons: nonNil(x.Reasons), Image: x.Image, DeviceID: x.DeviceID, Hosts: []ClusterRef{}}
		if x.Status == model.StatusUp && x.Ready < x.Want {
			n.Status = "warning"
		}
		if x.Status == model.StatusDown && x.Want == 0 {
			n.Status = "off" // scaled to 0 on purpose
		}
		for _, h := range x.Nodes {
			n.Hosts = append(n.Hosts, ClusterRef{Name: h, DeviceID: hosts[strings.ToLower(h)]})
		}
		out.Nodes = append(out.Nodes, n)
		if !slices.Contains(out.Namespaces, x.Namespace) {
			out.Namespaces = append(out.Namespaces, x.Namespace)
		}
	}
	slices.Sort(out.Namespaces)
	names := map[string]bool{}
	for _, l := range c.Links {
		e := ClusterEdge{From: l.From, To: l.To, Via: l.Via, Service: l.Service, Env: l.Env, Requests: l.Requests, Errors: l.Errors}
		if l.Host != "" {
			e.From, e.Protocol = "domain/"+l.Host, "http"
			if l.TLS {
				e.Protocol = "https"
			}
			if !names[l.Host] {
				names[l.Host] = true
				out.Nodes = append(out.Nodes, ClusterNode{ID: e.From, Name: l.Host, Kind: "domain", Role: "domain", Layer: layerNames, Reasons: []string{}, Hosts: []ClusterRef{}})
			}
		} else {
			e.Protocol = inferProtocol(cmp.Or(l.Service, l.To), l.Env)
		}
		out.Edges = append(out.Edges, e)
	}
	return out
}

// tokens are a name's words in lower case: "postgres-cluster-rw" is postgres, cluster, rw.
func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func anyPrefix(words []string, prefixes ...string) bool {
	return slices.ContainsFunc(words, func(w string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(w, p) })
	})
}

// inferProtocol goes by the names of the service and of the variable that holds its address: a label for the line, nothing more.
func inferProtocol(service, env string) string {
	words := append(tokens(service), tokens(env)...)
	switch {
	case anyPrefix(words, "postgres", "pg"):
		return "postgres"
	case anyPrefix(words, "mysql", "mariadb"):
		return "mysql"
	case anyPrefix(words, "redis", "valkey"):
		return "redis"
	case anyPrefix(words, "minio", "s3"):
		return "s3"
	case anyPrefix(words, "mail", "smtp"):
		return "smtp"
	case anyPrefix(words, "infisical", "vault"):
		return "secrets"
	case anyPrefix(words, "prometheus", "loki"):
		return "metrics"
	}
	return "http"
}

// systemNamespaces are parts of a cluster itself, besides kube-… and …-system.
var systemNamespaces = []string{"knative-serving", "knative-eventing", "cert-manager", "kyverno", "falco", "velero", "calico-apiserver", "tigera-operator"}

// classifyWorkload says what an app is by its name, for its place on the page.
func classifyWorkload(ns, name string) (role string, layer int, system bool) {
	lns, words := strings.ToLower(ns), tokens(name)
	if strings.HasPrefix(lns, "kube-") || strings.HasSuffix(lns, "-system") || slices.Contains(systemNamespaces, lns) {
		return "infra", layerBehind, true
	}
	switch {
	case anyPrefix(words, "prometheus", "loki", "grafana", "exporter", "promtail", "alertmanager"):
		return "observability", layerBehind, false
	case anyPrefix(words, "postgres", "pg", "mysql", "mariadb", "mongo", "database", "db"):
		return "db", layerBehind, false
	case anyPrefix(words, "redis", "valkey", "memcached", "cache"):
		return "cache", layerBehind, false
	case anyPrefix(words, "minio", "garage"):
		return "storage", layerBehind, false
	case anyPrefix(words, "mailpit", "mailhog", "postfix"):
		return "mail", layerBehind, false
	case slices.Contains(words, "vault") || anyPrefix(words, "infisical"):
		return "secrets", layerBehind, false
	case anyPrefix(words, "harbor", "gitlab", "argocd"):
		return "ci", layerBehind, false
	case anyPrefix(words, "agent") || lns == "kagent":
		return "agent", layerApps, false
	}
	return "app", layerApps, false
}
