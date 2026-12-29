package model

// Cluster is what a Kubernetes cluster runs and what in it talks to what (decision 0139). A source that answered replaces
// its Cluster; one that failed keeps the last one (like routes).
type Cluster struct {
	DeviceKey string            `json:"device_key,omitempty"` // the cluster in the snapshot
	DeviceID  string            `json:"device_id,omitempty"`  // set by correlate
	Source    string            `json:"source"`               // collector instance name
	Workloads []ClusterWorkload `json:"workloads"`
	Links     []ClusterLink     `json:"links,omitempty"`
	// Entrances are the addresses its names are answered at: its load balancer's, else its nodes'.
	Entrances []string `json:"entrances,omitempty"`
	// Nodes are its machines' addresses: a port it opens is open on every one of them.
	Nodes []string `json:"nodes,omitempty"`
}

// ClusterWorkload is an app of a cluster: what its pods belong to, never one pod.
type ClusterWorkload struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	ID        string `json:"id"`                  // "<namespace>/<name>", unique in the cluster with Kind
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // Deployment | StatefulSet | DaemonSet | Knative service | an operator's own kind | Pod
	Ready     int    `json:"ready"`
	Want      int    `json:"want"`
	// Nodes its pods are on, by name.
	Nodes []string `json:"nodes,omitempty"`
	Image string   `json:"image,omitempty"`
	// Status as its device has it, and why it isn't well.
	Status  Status   `json:"status"`
	Reasons []string `json:"reasons,omitempty"`
}

// How a ClusterLink is known.
const (
	ViaIngress = "ingress" // an Ingress, an HTTPRoute or a Knative domain leads a name to it
	ViaEnv     = "env"     // its environment names the other one's service
	ViaTraffic = "traffic" // Istio counted requests between them
)

// ClusterLink is one workload using another, or a domain name leading to one.
type ClusterLink struct {
	From string `json:"from,omitempty"` // a workload's ID, "" with Host
	Host string `json:"host,omitempty"` // a domain name
	To   string `json:"to"`             // a workload's ID
	Via  string `json:"via"`
	TLS  bool   `json:"tls,omitempty"` // Host is served over HTTPS
	// Service and Env: the service it is reached by, and the variable that names it.
	Service string `json:"service,omitempty"`
	Env     string `json:"env,omitempty"`
	// Requests and Errors (5xx) in the last hour, when Istio's numbers are read.
	Requests int `json:"requests,omitempty"`
	Errors   int `json:"errors,omitempty"`
}
