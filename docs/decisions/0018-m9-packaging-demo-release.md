# 0018 — M9: packaging, demo mode and releases
Status: accepted
Date: 2026-11-22

## Context
M9 (plan §12) asks for a systemd unit, `install.sh`, a Proxmox LXC helper, a `--demo` built-in fake
lab, a README with screenshots, a contribution guide and a license. Done when a fresh LXC goes from
one command to a working map in under five minutes, and `--demo` runs with no configuration at all.
The GitHub repository is private for now, so nothing can be downloaded from it anonymously.

## Decision
**License (0001 D2):** AGPL-3.0, chosen by the owner. `LICENSE` holds the verbatim text from gnu.org.

**Demo (`rackward serve --demo`, also `rackward --demo`):** `internal/demo` is a made-up lab (a gateway,
a core switch, an aggregation switch, an AP, a desk switch, a Proxmox host with 8 guests, a NAS, 5 clients)
served by four collectors of kind `demo`. Each returns what its kind of source would see (UniFi-like
LLDP + client MAC table, RouterOS-like LLDP + LACP, Proxmox-like host and guests, TrueNAS-like
health), so correlation, diffing, the store, checks, alerts and the UI are the real code. The check
loop gets two hooks for it: `CheckLoop.RunCheck` (nil = `checks.Run`) and `Discoverer` is now an
interface (`scheduler.Prober`), so checks and discovery answer from the lab without touching the
network. A 15-minute script repeats from start-up: wiki-01's web app answers 502 (3–5 min), VM build-01
runs (6–9 min), NAS disk sdc goes offline (10–12 min), then the pool resilvers (12–13 min), and
sw-desk-01 loses power (13:30–14:30). `TestScriptThroughPipeline` runs one period through the real
scheduler, check loop and store and requires every event.
- The config is built in (`demo.Config`): 30 s cycles, 20 s checks, no login, listening on
  `127.0.0.1:8080` (`-listen` to change it), and one alert target `logger://` (shoutrrr's log
  service), so alerts go through grouping and "sending" without leaving the machine.
- The database is a temporary directory, deleted on exit; `-data DIR` keeps it.
- In demo mode the Sources page says the sources are built in (no UI-added sources run), and
  `/api/session` reports `demo: true`, which shows a "demo" badge on the map.
- Identifiers are invented: `10.10.0.0/16`, `02:00:00:…` MACs, `DEMO…` serials. The models are
  real products that have verified hint files, so the faceplates are exact.
- README screenshots are taken from the demo only.

**Install (`deploy/install.sh`):** root on any systemd Linux host. It installs the binary
(`--binary PATH`, or a release download checked against `SHA256SUMS`), a `rackward` system user,
`/etc/rackward/config.yaml` (kept if present; a new one has no sources: they are added on the
Sources page) and `/etc/rackward/rackward.env` (secrets, `--env FILE` appends `RACKWARD_*` lines).
A new install with password login gets a random admin password, printed once; only its bcrypt hash
is stored, as `RACKWARD_SERVER_ADMIN_PASSWORD_HASH` in the env file. Running it again upgrades and
keeps config, secrets and data. It reads the config through a new `rackward check-config` command
(validates the way `serve` does and prints `auth`, `password set|missing`, `listen`, `storage`,
`sources` as `key value` lines), so the script never parses YAML. It waits for `/healthz` over bash's
`/dev/tcp` (no curl needed inside the container).

**Unit (`deploy/rackward.service`):** `User=rackward`, `StateDirectory=rackward` (`/var/lib/rackward`,
also the working directory), `EnvironmentFile=-/etc/rackward/rackward.env`, `CAP_NET_RAW` only (ICMP
checks), and systemd sandboxing (`ProtectSystem=strict`, private /tmp and devices, kernel protections,
`MemoryDenyWriteExecute`, `RestrictAddressFamilies`). The sandboxing needs mount namespaces; when the
service fails with status 226/NAMESPACE (an LXC without nesting) `install.sh` writes a drop-in that
turns those options off and says so. The unit is embedded in `install.sh` so a piped install needs no
second download; `deploy/deploy_test.go` keeps the two identical and runs `bash -n` + shellcheck.

**Proxmox helper (`deploy/proxmox-lxc.sh`):** run as root on the PVE host. Newest Debian standard
template (downloaded with `pveam` if missing), unprivileged container with `nesting=1`, 1 core,
512 MB, 4 GB, DHCP on `vmbr0`, on boot, tagged `rackward`; all overridable. It pushes `install.sh`
(next to the script, else from the release) and any `--binary` / `--config` / `--env` into the
container, runs it, then deletes the pushed files (they may hold secrets).

**Releases:** `make dist` builds static linux/amd64 + linux/arm64 binaries, copies the scripts and unit,
and writes `SHA256SUMS`. `.github/workflows/release.yml` runs on a `v*` tag (plain runner, no
containers): tests, `make dist VERSION=<tag>`, checks, `gh release create`. While the repository
is private, the scripts are run from a checkout with `--binary`; the download path works once it is
public.

## Consequences
- The Done-when LXC check is run from a checkout copied to the Proxmox host with a locally built
  binary (`--binary`), because releases can't be downloaded yet. The first public tag should be
  checked once with the one-line `curl` commands in the README.
- A container without nesting runs Rackward unsandboxed (still as an unprivileged user); the
  installer says so.
- The demo shows no media stack (the Media page stays empty): the media loop reads apps, not
  collectors, and faking it isn't worth it for v1.
- New CLI command: `check-config`. New make targets: `dist`, `demo`.
