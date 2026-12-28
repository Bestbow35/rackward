# 0151 — A deleted Docker container leaves the inventory

Status: accepted
Date: 2026-12-27
Amends: 0048 and 0124 (which guests leave the inventory)

## Context
A container that was deleted stayed as "gone", with an alert that stayed open and no way to take it away. On a Docker host that happens all
the time: an app that was replaced, a `docker run --rm` that a scan happened to see, and the temporary name (`<id>_<name>`) that
`docker compose` gives a container while it makes it again. Decision 0124 left Docker out.

## Decision
- **A container its Docker host no longer lists is removed**, like a TrueNAS app (0124): after `gone_after_cycles` scans, with its services
  and checks, as `device_removed` ("deleted from Docker"). Ones that were already "gone" go on the first such scan. Made again with the same
  name, it is the same container with its notes.
- **An empty list counts.** Docker answers for itself: when it isn't running there is no answer, and the scan of that source fails. So
  `Snapshot.GuestsComplete` is always set.
- **Only a Docker host that is read directly.** Portainer lists several, and leaves out one that doesn't answer, which looks the same as
  its containers being deleted. Unraid, Synology and Kubernetes keep 0048's rule too.

## Consequences
- A stopped container is still listed (`all=1`), so it alerts as before.
- A container that removes itself when it stops (`--rm`), or a `docker compose down`, is a deleted one: the history says so, and nothing
  alerts as gone.
- 0124's wait covers containers now: a service that stops answering because its container was just deleted isn't told as an outage.
