# collector/docker — M14 (decision 0029), other managers (decision 0158)
Docker hosts, in one package: `docker` (one host's Engine API, through a read-only socket proxy or a local
unix socket; Podman's Docker-compatible API too) and `portainer` (every Docker environment one Portainer manages,
through Portainer's Docker proxy `/api/endpoints/<id>/docker/…`).

`komodo`, `arcane` and `dockhand` are the other managers (below).

All feed one parser (`parseHost`, parse.go) per host:
- **The host**: an **observed** device (kind server, its hostname and OS from `/info`, the address Rackward reached
  it at). Correlate merges it with the VM / LXC / server that has that address; with no other source it's a device
  of its own. A loopback URL or a unix socket means this machine: its LAN addresses are used (`localAddrs`).
- **Containers**: guests (`GuestContainer`), identity = container name (recreated containers stay the same guest),
  status from `State` (`restarting` counts as down), `Image` + `ImageDigest` (the registry digest of the
  repository the reference names; a moved tag is resolved through `/images/json`). Kept for M19.
- **Ports**: published TCP ports become service hints (checked on the host's address at those ports only:
  `checks.Target.HintsOnly`; a host that is itself a guest skips them, and a port it already held moves to the
  container: `Target.Skip`, `Discovered.Claim`). Ports bound to loopback are skipped.
- **Host network** (`imageports.go`, decision 0125): Docker lists no ports there, so the TCP ports the image declares are the
  hints, minus 22, ports another container publishes and ports two host-network containers declare. Read from
  `/images/<id>/json` once per image ID (kept in memory). Never from `/containers/<id>/json`: it holds the environment.
- **`PortNote`**: why a running container got no hint (host network, shares another's network, loopback, UDP only, none).
- **macvlan / ipvlan** networks (driver from `/networks`): the container's own address and MAC.
- **Health**: Docker's health-check result from the status line → `model.HealthContainer` (healthy ok, unhealthy
  degraded, starting unknown), read every cycle; every container key is in `HealthRead`.

Read-only: GET only (the shared client refuses anything else). Engine: `/info`, `/containers/json?all=1` (both
required), `/images/json`, `/networks`, `/images/<id>/json` (optional; a 403 names the proxy setting: `IMAGES=1`, `NETWORKS=1`).
Portainer: `/api/system/status` (or `/api/status`), `/api/endpoints?excludeSnapshots=true`, then per Docker
environment (types 1, 2, 4; Kubernetes skipped) the same reads. An environment that is down or fails is listed
in `_missing.txt` and skipped, the others still read. Every answer is re-encoded through its wire type at fetch time:
commands, env and mounts are never kept. Of the labels, only `homepage.*` ones are kept (M36, `labels.go`,
`KeepHomeLabel`): none whose path carries a credential word, at most 64, keys ≤ 200 and values ≤ 1000 bytes. They
go onto the container's device (`HomeLabels`) and become Home suggestions (`internal/homeimport.Suggest`).

**Komodo, Arcane, Dockhand** (`managers.go` + a file each): `Fetch` writes `environments.json` and each environment's answers under
`env/<id>/`, pruned through the kind's own wire types (`ManagerWireType`); the parser turns an environment into the Engine API's
shapes (`envFiles`) and hands it to `parseHost`. Only the containers are required. Komodo's API is a POST per read: five calls at
`/read/<name>` are allow-listed (two more under their names before 2.3), never `Inspect…`, which shows environments. Its agent may run in a container and
then reports that container's name and system: both are dropped (`komodoEnvs`), and `komodoHost` finds the machine. Arcane 3 has
`/api/agents`, older ones `/api/environments`. Dockhand says "can't reach it" with an empty list and a header. Image ports: Arcane only.
**Whole lists** (`GuestLists`, `Unread`, decision 0162): Arcane's and Dockhand's list is held against Docker's own count, like
Portainer's; Komodo gives none, but shows all of a server's containers to who may read it, so a list that isn't empty is whole. One it
can't reach, or whose Docker doesn't answer it, is unread.

Raw files: `info.json`, `containers.json`, `images.json`, `networks.json`, `image-ports.json` (image ID → TCP ports), `_host.txt` (addresses, one per line),
`_missing.txt`; Portainer adds `status.json`, `endpoints.json` and puts each environment's under `env/<id>/`.

Fixtures: `testdata/docker/synthetic-engine-1.51/`, `testdata/portainer/synthetic-2.27/` (synthetic, from the API
references). Tests: `docker_test.go` (both parsers, fetch over httptest and a unix socket, 403 hints, secrets
dropped, homepage labels kept minus planted credential ones, wire types), `correlate/docker_test.go` (a host merging into its VM), `checks` and `store` tests for the
port skip / claim.
