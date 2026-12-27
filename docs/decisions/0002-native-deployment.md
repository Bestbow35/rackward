# 0002 — Native deployment: one binary under systemd
Status: accepted (0145 adds a container image)
Date: 2026-11-21

## Context
Rackward reads a whole network from one place, often from a small host or an LXC.

## Decision
- `make build` uses the local Go toolchain; the frontend builds with local Node.
- Deployment: a native static binary under systemd, plus the Proxmox LXC helper script.
- No container image in v1.
- The `docker` **collector** is **optional** (M5, can wait): it reads containers on other hosts over
  their API. It is a data source only.

## Consequences
- ICMP checks rely on `CAP_NET_RAW` in the systemd unit / LXC.
- Releases are binaries and install scripts.
- CI uses a plain runner with setup-go / setup-node.
