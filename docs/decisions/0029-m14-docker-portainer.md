# 0029 — M14: Docker hosts and Portainer
Status: accepted
Date: 2026-11-25
Amends: 0011 (the `docker` collector, "optional, not built"), 0026 (containers on their host's address), 0016 (a
seventh health kind), the plan's "one milestone at a time" for this once (below)

## Context
M14: a Docker host's containers show under it and on the start page; a container stop raises an event in one cycle.
Also Portainer as an alternative, and each container's image tag + digest kept for M19.

**Started before M13 was ✅**, at the owner's request (2026-11-25): M13 was built and checked end to end on its
fixtures; only its live OpenWrt check was left, and that needs the owner at home to create the read-only rpcd login.
M13 stays 🟨 until that check passes; nothing in M14 depends on it.

Found while designing:
- **The lab has no Docker host or Portainer.** As for M12 (0022), both are built from the API references (Docker
  Engine API 1.51, Portainer 2.27), tested on synthetic fixtures and over HTTP against a fake engine.
- **The Docker socket is root on its host**, over TCP too. Docker's TLS mode authenticates clients with a
  certificate that also grants full control. The common read-only answer is a socket proxy
  (`tecnativa/docker-socket-proxy`: per-section switches, `POST=0`).
- **Portainer Community Edition has no read-only role** (Business Edition has "Read-only user"), and a standard user
  may not see containers created outside Portainer.
- **A Docker host is often a Proxmox VM or LXC**, and M5 discovery probes guests on their default ports. A container
  publishing port 3000 on that VM would be found twice: as the VM's service and as the container's (0026's
  `HintsOnly` probe on the host's address). Discovered services are only ever added, so installs that already
  found the port on the VM would keep both.
- Docker's container list shows a container's health-check result only in its status line ("Up 2 hours
  (unhealthy)"), and its `Image` becomes the image ID once the tag has moved on to a newer image.
- Labels (and commands, env) often carry app settings and secrets.

## Decision
- **One package, two sources** (`internal/collector/docker`): `docker` (one host: `tcp://` / `http(s)://` to a socket
  proxy, or `unix://` for Docker on the Rackward host) and `portainer` (an access token; every Docker environment —
  local, agent, edge — through Portainer's Docker proxy; Kubernetes ones skipped; one that is down is listed and
  skipped). Both feed one parser, so a host looks the same either way. Forms, guides, setup guide §8 / §8a.
- **Read-only:** GET only (the shared client's default). Engine: `/info`, `/containers/json?all=1` (required),
  `/images/json`, `/networks` (optional; a 403 names the proxy switch to turn on). Docker TLS client certificates
  are not supported (they grant full control). Portainer CE: an admin's token, GET only enforced in code, as with
  the arr apps (0012); BE: a Read-only user. Answers are re-encoded through wire types at fetch: labels, commands,
  env and mounts are never kept. Container names aren't scrubbed in fixtures (app names, like Unraid's, and they
  appear in image names); host and environment names are.
- **The host is an observed device** with the address Rackward reached it at (M11's pattern): it merges with the
  VM, LXC or server that has that address, and never overrides that device's own source; alone, it is a device of
  its own (kind server, its hostname and OS). A loopback URL or a unix socket means this machine: its LAN addresses
  identify it (Docker's and other virtual bridges left out).
- **Containers are guests** of the host (identity = container name, as Unraid's in 0026), up when `running`,
  down otherwise (`restarting` too: it isn't serving). Stopped → `guest_stopped` in the same cycle.
- **Ports:** published TCP ports are hints probed on the host's address at those ports only (0026); loopback-bound
  ones are skipped; macvlan / ipvlan containers have their own address and MAC (network driver from `/networks`).
  **New:** a host that is itself a probe target skips its containers' ports (`checks.Target.Skip`), and a
  container's find carries `Claim` = its host: when the host already holds a *scanned* service at that port, that
  service moves to the container with its check and history (`store.SaveDiscovered`). Manual services never move.
  The start page needs nothing new: container services get tiles like any other.
- **Health checks** are a seventh health kind, `container` (`model.HealthContainer`), read every cycle from the
  status line: healthy ok, unhealthy degraded (→ one alert, one recovery), starting unknown. Only running containers
  that have a health check get one.
- **Image + digest** are two new device columns, `image` and `image_digest` (migration `00022`), not lockable, set
  only for containers. A moved tag is resolved through the image's own tags; the digest is the registry digest of
  the repository the reference names (none for a locally built image). Shown on the container's page and in its
  host's guest list. No events on an image change: version history is M19's.
- **The demo lab:** `monitor-01` runs Docker (grafana, uptime-kuma with a failing health check, prometheus, a
  stopped backup-runner), so the host-skips / container-claims split and the start page tiles are visible there.

## Consequences
- **Not verified on a real Docker host or Portainer.** Checked without the lab (2026-11-25): the fixtures served by
  a fake engine to a running Rackward (only GETs arrived) → the host and its 7 containers on its page, images and
  digests, the published port found on the host's address and recognised (Homepage tile on the start page);
  container stopped → `guest_stopped` next cycle; started with a failing health check → `guest_started` +
  `health_degraded`; healthy → `health_ok`. First owner of a real host: `rackward probe docker|portainer -record
  <dir>` and the fixture scrubber (both have wire types).
- Containers on Docker's bridge network with no published ports are listed but not checked (nothing reachable).
  `network_mode: host` containers listen on the host's own ports, which stay the host's services.
- (The containers of such a host were not merged until decision 0166.)
- Adding the same host both directly and through Portainer reads it twice; it still shows once (the two host
  records merge by address, the containers by host + name).
