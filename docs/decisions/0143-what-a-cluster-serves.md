# 0143 — What a cluster serves is checked like everything else

Status: accepted
Date: 2026-12-26

## Context
With 0139 a Kubernetes cluster's apps, state, updates and names reached the pages that show them. What is built on services did not: an app opened only by its name had no uptime check,
no card on Home, no certificate date and nothing to tell its login by on Exposure. A port it did open was listed under one of the machines, and a port forward to any other machine, or to
the cluster's shared address, was not recognised.

## Decision
- **A name is a service of its app** (`service.source = 'name'`), keyed by app and host, not by port: an app can have several names, all on 443. One per host; with several paths to one app
  the shortest. Wildcards and paths that are patterns can't be asked for.
- **It gets a check once it has answered**, over the name itself, so DNS, the way in and the app are all part of it. Until then it is asked every five minutes. One that never worked would
  only be a false alarm. Below 500 is an answer, as for other web services.
- **Only at addresses of one's own:** a private address, or one a source reported (a router's public address). A chart's example name that belongs to somebody else must never make Rackward
  ask their server. A name that a tunnel or a public proxy answers therefore has no check.
- **It goes when the cluster drops the name.** When only its app is gone it stays with the app, like every other check. One removed by hand is remembered by its name
  (`service_removed.host`).
- **Certificates** are read as for the other proxies: a TLS handshake per HTTPS name at the first of the cluster's addresses that answers on 443, when health is due. They are kept with
  the cluster, not with a machine that may be another tomorrow. When no address answers, the last reading stays.
- **A port belongs to the one app behind it.** The source names the port together with the address to ask (`model.Service.Addr`): a machine, or the private address a load balancer like
  MetalLB gave it. A check that stood at the machine moves to the app with its history. A service with no app or several behind it stays with the machine.
- **Any machine will do:** a port a cluster opens is open on all of them (`Cluster.Nodes`), so a forward or another proxy pointing at any of them leads to the app (`State.ClusterPort`).
- **Its names are exposed** when a forward goes to one of the addresses its Ingresses report (`Cluster.Entrances`), or to any machine when they report none.
- **One problem, not twenty:** a name depends on the app that answers for all of them (Traefik, say) and on that app's machine. Names that fail together otherwise are grouped under the cluster.
- **On Home** an app of a cluster is one card per known app, opened by its name; other names and ports are its alternatives.

## The Cluster page
Drawn with the Media diagram's parts (0102): tiles, cards with the app's icon, cables, its own zoom, so the text grows with the interface size as everywhere else.
- A name stands beside its app. What only others use is on the right, whatever its kind; a dashboard nobody uses is an app like any other. Apps without a link are listed below.
- **One cable per thing used**, along a lane of its own between the columns, in the order that crosses the fewest others. A line for each use was unreadable with twenty apps.
- Icons go by the image, then the name (`workloadIcon`); databases and other parts of a cluster are bundled besides the recognised apps (`icons.Cluster`). Without one, the card shows its kind.

## Consequences
- Migration 00074: `service_hint.addr`, `service_removed.host`, and an index per app and name.
- New connections, all read-only: port 443 of the cluster for the certificates, and a GET per name from the check loop. No new permission in the cluster.
- A forward from 443 to an ingress controller's *node port* (443 → 31443) is matched to that app, but not to the names behind it.
- Not read yet, as before: Traefik's IngressRoute and the Gateway API, so names defined only there are not checked either.
