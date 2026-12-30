package model

// Install is how a guest was put there, as far as its source says (decision
// 0183): what "How to update" needs to name the exact place and command. Nil
// when nothing says.
type Install struct {
	By string `json:"by"` // InstallCompose…

	// Docker: a compose project's folder on its host, its files when they
	// aren't the folder's usual one, its name, and the container's service.
	Dir     string   `json:"dir,omitempty"`
	Files   []string `json:"files,omitempty"`
	Project string   `json:"project,omitempty"`
	Service string   `json:"service,omitempty"`

	// Kubernetes: the workload ("deployment/web"), its namespace, the container
	// whose image counts, and the Helm release it belongs to.
	Namespace string `json:"namespace,omitempty"`
	Workload  string `json:"workload,omitempty"`
	Container string `json:"container,omitempty"`
	Release   string `json:"release,omitempty"`
	K3s       bool   `json:"k3s,omitempty"` // the cluster is a k3s one
}

// What put it there.
const (
	InstallCompose = "compose" // docker compose
	InstallSwarm   = "swarm"   // docker stack deploy (Project)
	InstallRun     = "run"     // a container without a compose file
	InstallScript  = "script"  // a Proxmox helper script (community-scripts)
	InstallKubectl = "kubectl" // a manifest: nothing says that a tool looks after it
	InstallHelm    = "helm"    // a Helm release
	InstallGitOps  = "gitops"  // Argo CD or Flux puts back what is in Git
	InstallK3s     = "k3s"     // a part of k3s, updated with it
)
