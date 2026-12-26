# Kubernetes collector

Reads a Kubernetes or K3s cluster over its read-only REST API (`GET` only):

- `/api/v1/nodes` → observed `server` devices with IPs, OS, kubelet version and readiness health
- `/api/v1/pods` → `container` guests attached to their scheduled node (completed `Succeeded` pods are omitted)
- `/api/v1/services` → `NodePort` and `LoadBalancer` service port hints
- `/apis/networking.k8s.io/v1/ingresses` → HTTP/HTTPS routes

Supports either an explicit API server URL + read-only ServiceAccount Bearer token, or `url: in-cluster` when Rackward runs inside the cluster.
