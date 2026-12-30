# 0192 — The Gateway API

Status: accepted
Date: 2026-12-29

## Context
0139 reads Ingresses and Knative domains. Clusters that use the Gateway API instead got no names, uptime checks, certificates
or lines on the Cluster page.

## Decision
- **`Gateway`, `ListenerSet` and `HTTPRoute` in `gateway.networking.k8s.io/v1`**, GET like the rest. A route counts when it hangs on a
  Gateway that didn't refuse it; a mesh's route (parent: a service) answers no name from outside.
- A route on a `ListenerSet` takes its listeners from it and its address from the set's Gateway.
- A route's proxy is its Gateway ("Gateway internal"), kept in the proxy field as `gateway:<namespace>/<name>`, so no
  migration is needed. A name two Gateways lead to the same place is one row naming both.
- Names: the route's, else its listeners'. HTTPS when an HTTPS listener it hangs on takes the name. A rule without backends
  (a redirect) and a backend of weight 0 are no route.
- **A Gateway's addresses** are entrances too, and its names' certificates are read there, not at the Ingress controller.
- **Filters and header matches are not decoded:** they can hold tokens.
- A cluster without the API says nothing. A refused list is a warning only when the cluster has that list, so a role made before
  is noticed.

## Consequences
- The role needs `gateways`, `listenersets` and `httproutes`. The guide applies it as YAML, which also updates an existing one: `kubectl create clusterrole`
  refuses lists the cluster does not have.
- A Gateway's name is what someone called it, so the showcase leaves it out.
- Not read: `GRPCRoute`, `TLSRoute`, Traefik's `IngressRoute`, `ReferenceGrant`. Tried on one three-node K3s cluster with
  Envoy Gateway and ListenerSets.
