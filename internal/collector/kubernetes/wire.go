package kubernetes

import "path"

// Wire types: the minimal fields Rackward reads from the Kubernetes API.
// Fetch re-encodes every response through these structs so secrets, env vars,
// arbitrary annotations and pod specs are never retained or recorded.

// ObjectMeta holds the identifying fields common to Kubernetes objects.
type ObjectMeta struct {
	Name      string `json:"name" scrub:"name"`
	Namespace string `json:"namespace,omitempty"`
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
	Metadata ObjectMeta `json:"metadata"`
	Spec     PodSpec    `json:"spec"`
	Status   PodStatus  `json:"status"`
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

// PodStatus holds phase, pod IP and container statuses.
type PodStatus struct {
	Phase             string            `json:"phase,omitempty"`
	HostIP            string            `json:"hostIP,omitempty"`
	PodIP             string            `json:"podIP,omitempty"`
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

// ContainerState holds only the waiting/terminated reason.
type ContainerState struct {
	Waiting *struct {
		Reason string `json:"reason,omitempty"`
	} `json:"waiting,omitempty"`
	Terminated *struct {
		Reason   string `json:"reason,omitempty"`
		ExitCode int    `json:"exitCode,omitempty"`
	} `json:"terminated,omitempty"`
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

// ServiceSpec holds service type and exposed ports.
type ServiceSpec struct {
	Type      string        `json:"type,omitempty"`
	ClusterIP string        `json:"clusterIP,omitempty"`
	Ports     []ServicePort `json:"ports,omitempty"`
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
	}
	return nil
}
