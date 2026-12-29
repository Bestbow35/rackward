# Kubernetes collector (decision 0139)

Reads a Kubernetes or K3s cluster over its REST API, GET only, with a ServiceAccount token (or `url: in-cluster`).

- `nodes` → observed servers (address, OS, kubelet version, readiness and pressure as health)
- the cluster → a device of its own; its **workloads** → its guests (`workloads.go`): pods are grouped by their owner, so a guest survives every update.
  Pods of Jobs are skipped. `deployments`, `statefulsets`, `daemonsets` say how many pods are wanted and which services their environment names
- `services` → ports to check, and which workloads a name leads to (selector). A port is a hint on the one app behind it, with the address to ask in `Addr` (decision 0143): the node K3s's
  load balancer puts it on, MetalLB's private address, else the node port on the first node. With no app or several behind it, it stays with the node
- `ingresses`, Gateway API `httproutes` (on `gateways` or `listenersets`) (`gateway.go`, decision 0191), Knative `domainmappings` → routes; `status.loadBalancer` and the Gateways' addresses → `Cluster.Entrances` (none named: every node). `Cluster.Nodes`: the machines' addresses
- `certs.json`: when health is due, the certificate served for each HTTPS name, read with a TLS handshake at the first entrance that answers on 443 (`proxy.ReadCerts`); an HTTPRoute's names at its Gateway's address; health of the cluster's device
- `Snapshot.Clusters` → the workloads and the links between them, for the Cluster page; with `prometheus` set also Istio's request counts (its own client, without the token)

Nodes and pods are required. The others are optional: a 403 becomes a warning in `_missing.txt`; a cluster without Knative or the Gateway API says nothing (a refused Gateway list is a warning when the cluster has the group). Lists are read in pages of 500.
Every answer is re-encoded through `wire.go`; `EnvVar` drops everything but service names while decoding.
