package kubernetes

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

// Wire types: the minimal fields Rackward reads from the Kubernetes API.
// Fetch re-encodes every response through these structs so secrets, annotations
// and pod specs are never retained or recorded. Of environment variables only
// the names of services in the cluster are kept (EnvVar).

// ObjectMeta holds the identifying fields common to Kubernetes objects.
type ObjectMeta struct {
	Name      string `json:"name" scrub:"name"`
	Namespace string `json:"namespace,omitempty"`
}

// PodMeta is a pod's (or a pod template's) metadata: its labels say which services lead to it, its owner which workload it
// belongs to.
type PodMeta struct {
	ObjectMeta
	Labels map[string]string `json:"labels,omitempty"`
	Owners []Owner           `json:"ownerReferences,omitempty"`
}

// Owner is what manages an object.
type Owner struct {
	Kind       string `json:"kind"`
	Name       string `json:"name" scrub:"name"`
	Controller bool   `json:"controller,omitempty"`
}

// NodeList is GET /api/v1/nodes.
type NodeList struct {
	Items []Node `json:"items"`
}

// Node is one cluster node.
type Node struct {
	Metadata ObjectMeta `json:"metadata"`
	Status   NodeStatus `json:"status"`
}

// NodeStatus holds addresses, OS info and readiness conditions.
type NodeStatus struct {
	Addresses  []NodeAddress   `json:"addresses,omitempty"`
	Conditions []NodeCondition `json:"conditions,omitempty"`
	NodeInfo   NodeSystemInfo  `json:"nodeInfo"`
}

// NodeAddress is an address reported by kubelet (InternalIP, ExternalIP, Hostname).
type NodeAddress struct {
	Type    string `json:"type"`
	Address string `json:"address"`
}

// NodeCondition is one node health condition (Ready, MemoryPressure, DiskPressure, PIDPressure).
type NodeCondition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// NodeSystemInfo holds kernel, OS and kubelet versions.
type NodeSystemInfo struct {
	KernelVersion           string `json:"kernelVersion,omitempty"`
	OSImage                 string `json:"osImage,omitempty"`
	ContainerRuntimeVersion string `json:"containerRuntimeVersion,omitempty"`
	KubeletVersion          string `json:"kubeletVersion,omitempty"`
	Architecture            string `json:"architecture,omitempty"`
}

// PodList is GET /api/v1/pods.
type PodList struct {
	Items []Pod `json:"items"`
}

// Pod is one pod in the cluster.
type Pod struct {
	Metadata PodMeta   `json:"metadata"`
	Spec     PodSpec   `json:"spec"`
	Status   PodStatus `json:"status"`
}

// PodSpec holds only the scheduled node and container image names (never env/args).
type PodSpec struct {
	NodeName   string      `json:"nodeName,omitempty" scrub:"name"`
	Containers []Container `json:"containers,omitempty"`
}

// Container holds the container name and image reference.
type Container struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

// PodStatus holds phase, conditions and container statuses.
type PodStatus struct {
	Phase             string            `json:"phase,omitempty"`
	Conditions        []NodeCondition   `json:"conditions,omitempty"`
	ContainerStatuses []ContainerStatus `json:"containerStatuses,omitempty"`
}

// ContainerStatus is one container's runtime status.
type ContainerStatus struct {
	Name         string          `json:"name"`
	Image        string          `json:"image,omitempty"`
	ImageID      string          `json:"imageID,omitempty"`
	Ready        bool            `json:"ready"`
	RestartCount int             `json:"restartCount,omitempty"`
	State        *ContainerState `json:"state,omitempty"`
}

// ContainerState holds only the waiting reason.
type ContainerState struct {
	Waiting *struct {
		Reason string `json:"reason,omitempty"`
	} `json:"waiting,omitempty"`
}

// ServiceList is GET /api/v1/services.
type ServiceList struct {
	Items []Service `json:"items"`
}

// Service is one Kubernetes Service.
type Service struct {
	Metadata ObjectMeta    `json:"metadata"`
	Spec     ServiceSpec   `json:"spec"`
	Status   ServiceStatus `json:"status"`
}

// ServiceSpec holds the service type, which pods it leads to and its ports.
type ServiceSpec struct {
	Type     string            `json:"type,omitempty"`
	Selector map[string]string `json:"selector,omitempty"`
	Ports    []ServicePort     `json:"ports,omitempty"`
}

// ServicePort is one port on a Service.
type ServicePort struct {
	Name     string `json:"name,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Port     int    `json:"port,omitempty"`
	NodePort int    `json:"nodePort,omitempty"`
}

// ServiceStatus holds external LoadBalancer addresses when assigned.
type ServiceStatus struct {
	LoadBalancer struct {
		Ingress []struct {
			IP       string `json:"ip,omitempty"`
			Hostname string `json:"hostname,omitempty"`
		} `json:"ingress,omitempty"`
	} `json:"loadBalancer"`
}

// IngressList is GET /apis/networking.k8s.io/v1/ingresses.
type IngressList struct {
	Items []Ingress `json:"items"`
}

// Ingress is one networking.k8s.io/v1 Ingress.
type Ingress struct {
	Metadata ObjectMeta  `json:"metadata"`
	Spec     IngressSpec `json:"spec"`
	Status   struct {
		LoadBalancer struct {
			Ingress []struct {
				IP string `json:"ip,omitempty"`
			} `json:"ingress,omitempty"`
		} `json:"loadBalancer"`
	} `json:"status"` // where its names are answered
}

// IngressSpec holds TLS hosts and HTTP routing rules.
type IngressSpec struct {
	TLS []struct {
		Hosts []string `json:"hosts,omitempty"`
	} `json:"tls,omitempty"`
	Rules []IngressRule `json:"rules,omitempty"`
}

// IngressRule maps one hostname to HTTP paths.
type IngressRule struct {
	Host string `json:"host,omitempty"`
	HTTP *struct {
		Paths []IngressPath `json:"paths,omitempty"`
	} `json:"http,omitempty"`
}

// IngressPath maps one URL path prefix to a backend service.
type IngressPath struct {
	Path    string `json:"path,omitempty"`
	Backend struct {
		Service *struct {
			Name string `json:"name,omitempty"`
			Port struct {
				Number int    `json:"number,omitempty"`
				Name   string `json:"name,omitempty"`
			} `json:"port"`
		} `json:"service,omitempty"`
	} `json:"backend"`
}

// WorkloadMeta is a workload's metadata with the marks of whatever looks after it.
type WorkloadMeta struct {
	ObjectMeta
	Labels      Marks `json:"labels,omitempty" scrub:"name"`
	Annotations Marks `json:"annotations,omitempty" scrub:"name"`
}

// Marks are the labels and annotations that say what put a workload there (decision 0183). Decoding keeps only those:
// annotations can hold whole manifests, with their secrets.
type Marks map[string]string

const (
	markRelease   = "meta.helm.sh/release-name"
	markReleaseNS = "meta.helm.sh/release-namespace"
	markFluxHelm  = "helm.toolkit.fluxcd.io/name"
	markFlux      = "kustomize.toolkit.fluxcd.io/name"
	markArgo      = "argocd.argoproj.io/tracking-id"
	markArgoLabel = "argocd.argoproj.io/instance"
	markK3s       = "objectset.rio.cattle.io/owner-gvk"
)

// UnmarshalJSON keeps only the marks.
func (m *Marks) UnmarshalJSON(b []byte) error {
	var all map[string]string
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*m = nil
	for _, k := range []string{markRelease, markReleaseNS, markFluxHelm, markFlux, markArgo, markArgoLabel, markK3s} {
		if v, ok := all[k]; ok {
			if *m == nil {
				*m = Marks{}
			}
			(*m)[k] = v
		}
	}
	return nil
}

// WorkloadList is GET /apis/apps/v1/deployments, statefulsets or daemonsets.
type WorkloadList struct {
	Items []Workload `json:"items"`
}

// Workload is a Deployment, StatefulSet or DaemonSet.
type Workload struct {
	Metadata WorkloadMeta `json:"metadata"`
	Spec     struct {
		Replicas *int `json:"replicas,omitempty"`
		Template struct {
			Metadata PodMeta `json:"metadata"`
			Spec     struct {
				Containers []EnvContainer `json:"containers,omitempty"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		ReadyReplicas int `json:"readyReplicas,omitempty"`
		Desired       int `json:"desiredNumberScheduled,omitempty"` // DaemonSet
		NumberReady   int `json:"numberReady,omitempty"`            // DaemonSet
	} `json:"status"`
}

// EnvContainer is a container's image and the services its environment names.
type EnvContainer struct {
	Name  string   `json:"name,omitempty"`
	Image string   `json:"image,omitempty"`
	Env   []EnvVar `json:"env,omitempty"`
}

// EnvVar is an environment variable reduced, as it is read, to the services of the cluster its value names
// ("db.apps.svc"): a password in it never gets past the decoder. Name is kept only with one.
type EnvVar struct {
	Name     string   `json:"name,omitempty"`
	Services []string `json:"services,omitempty"`
}

var serviceHost = regexp.MustCompile(`\b([a-z0-9][a-z0-9-]*)\.([a-z0-9][a-z0-9-]*)\.svc\b`)

// UnmarshalJSON implements json.Unmarshaler.
func (e *EnvVar) UnmarshalJSON(b []byte) error {
	var in struct {
		Name     string   `json:"name"`
		Value    string   `json:"value"`
		Services []string `json:"services"` // our own reduced form, read back
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*e = EnvVar{Services: serviceHost.FindAllString(strings.ToLower(in.Value+" "+strings.Join(in.Services, " ")), -1)}
	if len(e.Services) > 0 {
		e.Name = in.Name
	}
	return nil
}

// DomainMappingList is GET /apis/serving.knative.dev/v1beta1/domainmappings.
type DomainMappingList struct {
	Items []struct {
		Metadata ObjectMeta `json:"metadata"` // the name is the domain
		Spec     struct {
			Ref struct {
				Name string `json:"name" scrub:"name"`
			} `json:"ref"`
		} `json:"spec"`
	} `json:"items"`
}

// GatewayList is GET /apis/gateway.networking.k8s.io/v1/gateways.
type GatewayList struct {
	Items []Gateway `json:"items"`
}

// Gateway is one Gateway: what it listens for, and where.
type Gateway struct {
	Metadata ObjectMeta `json:"metadata"`
	Spec     struct {
		Listeners []Listener `json:"listeners,omitempty"`
	} `json:"spec"`
	Status struct {
		Addresses []struct {
			Value string `json:"value,omitempty"`
		} `json:"addresses,omitempty"`
	} `json:"status"`
}

// ListenerSetList is GET /apis/gateway.networking.k8s.io/v1/listenersets.
type ListenerSetList struct {
	Items []ListenerSet `json:"items"`
}

// ListenerSet adds listeners to a Gateway, often one per app; routes hang on it instead.
type ListenerSet struct {
	Metadata ObjectMeta `json:"metadata"`
	Spec     struct {
		ParentRef ParentRef  `json:"parentRef"`
		Listeners []Listener `json:"listeners,omitempty"`
	} `json:"spec"`
}

// Listener is one port a Gateway takes requests on; its certificates' names are not read.
type Listener struct {
	Name     string `json:"name,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	Port     int    `json:"port,omitempty"`
	Protocol string `json:"protocol,omitempty"`
}

// HTTPRouteList is GET /apis/gateway.networking.k8s.io/v1/httproutes.
type HTTPRouteList struct {
	Items []HTTPRoute `json:"items"`
}

// HTTPRoute is one HTTPRoute, without its filters and header matches: those may hold tokens.
type HTTPRoute struct {
	Metadata ObjectMeta `json:"metadata"`
	Spec     struct {
		ParentRefs []ParentRef `json:"parentRefs,omitempty"`
		Hostnames  []string    `json:"hostnames,omitempty"`
		Rules      []struct {
			Matches []struct {
				Path *struct {
					Value string `json:"value,omitempty"`
				} `json:"path,omitempty"`
			} `json:"matches,omitempty"`
			BackendRefs []BackendRef `json:"backendRefs,omitempty"`
		} `json:"rules,omitempty"`
	} `json:"spec"`
	Status struct {
		Parents []struct {
			ParentRef  ParentRef       `json:"parentRef"`
			Conditions []NodeCondition `json:"conditions,omitempty"`
		} `json:"parents,omitempty"`
	} `json:"status"`
}

// ParentRef names the Gateway or ListenerSet, and maybe the listener, something hangs on.
type ParentRef struct {
	Kind        string `json:"kind,omitempty"`
	Namespace   string `json:"namespace,omitempty"`
	Name        string `json:"name" scrub:"name"`
	SectionName string `json:"sectionName,omitempty"`
	Port        int    `json:"port,omitempty"`
}

// BackendRef is where a rule leads.
type BackendRef struct {
	Group     string `json:"group,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name" scrub:"name"`
	Port      int    `json:"port,omitempty"`
	Weight    *int   `json:"weight,omitempty"`
}

// Traffic is the answer of Prometheus to the one question Rackward asks it.
type Traffic struct {
	Data struct {
		Result []struct {
			Metric struct {
				FromNamespace string `json:"source_workload_namespace"`
				From          string `json:"source_workload" scrub:"name"`
				ToNamespace   string `json:"destination_workload_namespace"`
				To            string `json:"destination_workload" scrub:"name"`
				Code          string `json:"response_code"`
			} `json:"metric"`
			Value []any `json:"value"` // [time, "count"]
		} `json:"result"`
	} `json:"data"`
}

// WireType returns the wire type for a raw file of this collector.
func WireType(file string) any {
	switch path.Base(file) {
	case FileNodes:
		return &NodeList{}
	case FilePods:
		return &PodList{}
	case FileServices:
		return &ServiceList{}
	case FileIngresses:
		return &IngressList{}
	case FileDeployments, FileStatefulSets, FileDaemonSets:
		return &WorkloadList{}
	case FileDomains:
		return &DomainMappingList{}
	case FileGateways:
		return &GatewayList{}
	case FileListenerSets:
		return &ListenerSetList{}
	case FileHTTPRoutes:
		return &HTTPRouteList{}
	case FileTraffic:
		return &Traffic{}
	}
	return nil
}
