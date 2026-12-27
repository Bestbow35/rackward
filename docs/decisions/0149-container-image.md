# 0149 — A container image with every release
Status: accepted (0150 adds going back after a failed update)
Date: 2026-12-27
Amends: 0002 (native deployment)

## Context
0002 left a container image out of v1. Some homelabs run everything in Docker and have no systemd host to install on.

## Decision
- **The image holds the release's own binary**, downloaded from the release and checked against `SHA256SUMS`. Nothing is compiled a second time.
- **`release.yml` publishes it** to `ghcr.io/bestbow35/rackward` as `vX.Y.Z` and `latest`, for amd64 and arm64, in a job after the release.
  A separate workflow on `release: published` would never start: a release made with `github.token` starts no other workflow.
- **The base is distroless static**: CA certificates and time zones, no shell. Rackward runs as user 65532.
- **The database is always in the volume** `/var/lib/rackward` (`RACKWARD_STORAGE_PATH`), whatever the config says.
- The native install stays the main one.

## Consequences
- `install.sh`'s way back (the kept binary, `rackward rollback`) doesn't exist in a container: 0150 has its own. Upgrading from the app doesn't either.
- With `--network host`, ping checks need the host's `net.ipv4.ping_group_range` to include the group: a user other than root gets no `CAP_NET_RAW`.
- CI builds the image and starts it on a new volume.
