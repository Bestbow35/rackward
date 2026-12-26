# Kubernetes collector (decision 0139)

Reads a Kubernetes or K3s cluster over its REST API, GET only, with a ServiceAccount token (or `url: in-cluster`).

- `nodes` → observed servers (address, OS, kubelet version, readiness and pressure as health)
- the cluster → a device of its own; its **workloads** → its guests (`workloads.go`): pods are grouped by their owner, so a guest survives every update.
  Pods of Jobs are skipped. `deployments`, `statefulsets`, `daemonsets` say how many pods are wanted and which services their environment names
- `services` → ports to check on a node, and which workloads a name leads to (selector)
- `ingresses`, Knative `domainmappings` → routes
- `Snapshot.Clusters` → the workloads and the links between them, for the Cluster page; with `prometheus` set also Istio's request counts (its own client, without the token)

Nodes and pods are required. The others are optional: a 403 becomes a warning in `_missing.txt`; a cluster without Knative says nothing. Lists are read in pages of 500.
Every answer is re-encoded through `wire.go`; `EnvVar` drops everything but service names while decoding.
