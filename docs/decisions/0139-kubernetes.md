# 0139 — Kubernetes and K3s as a source, and the Cluster page

Status: accepted
Date: 2026-12-26

## Context
A user contributed a Kubernetes reader and a page with the services of a cluster and what they depend on. Both were run on a real five-node K3s cluster. As sent, every pod was a
guest of its node, and the page read the cluster by itself, only from inside it. Rackward runs as a native program (0002), so for nearly everyone that page would have been empty.

## Decision
- **An app is the device, not its pods.** Pods get new names with every update and move between nodes. What stays is the Deployment, StatefulSet, DaemonSet, Knative service or
  operator's object that owns them, so that is the guest (`<namespace>/<name>`). An update of all pods is one *image changed*, not a list of gone and new devices.
- **Its host is the cluster**, a device of its own named like the source. The nodes are devices next to it and merge with the machines or VMs they are. Which nodes an app is on now is
  shown on the Cluster page. An alert about an app is therefore not folded into one about a dead node; Kubernetes moves the app in that case.
- **Pods of Jobs are left out:** they come and go by design.
- **Up** = at least one pod is ready. Scaled to 0 is stopped; a Knative service at 0 is up. Too few ready pods alone is no warning, because each update looks like that for
  a while; a crash loop, an image that can't be pulled and no room on any node are.
- **One reader.** The page shows what the last scan stored (`State.Clusters`, table `cluster_info`), like every other page.
- **What uses what** is only what is written or counted: an Ingress or Knative domain, a full service name (`db.apps.svc`) in a workload's environment, Istio's requests in a Prometheus the
  user names. A service leads to the workloads its selector picks. Short names (`db`) are not seen, and the page says so.
- **Environment variables are cut down as they are decoded:** only names of services stay, so a password in one is never kept, stored or recorded. The guide's role can't read Secrets.
- **Ports** are checked on one node that stands for the cluster, always the same one; K3s's own load balancer at the service's port, others at their node port. (Since 0143 they belong to
  the app behind them.)
- `url: in-cluster` works for those who run Rackward in a cluster themselves. It isn't a supported way to install it, and the form doesn't offer it.

## Not taken from the contribution
- The Infisical lines: they joined every app of a namespace to Infisical, which nothing in the cluster says.
- CloudNativePG as a case of its own: its pods name their owner, like any operator's.

## Consequences
- Migrations 00070 (`link.speed_mbps`, the cable speed contributed with it) and 00071 (`cluster_info`).
- After the rework it was tried against a stand-in only, not a real cluster. Not read yet: Traefik's IngressRoute, the Gateway API, volumes.
