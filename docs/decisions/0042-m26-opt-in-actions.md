# 0042 — M26 opt-in actions: how they are configured and run
Status: accepted
Date: 2026-11-27
Amends: 0023 (config shape, how service restart and upgrade work), plan §14 (the container restart action),
0002 unchanged; continues past M25 while its live check waits (owner: "keep building")

## Context
0023 settled the rules: off by default, separate write credentials, own package, confirm + blast radius, every
action logged, never automatic, login required. Building it needs the rest: the config's shape, what each action
sends, how a service is restarted (no read-only integration can), and how a service that runs unprivileged and
sandboxed could ever upgrade itself.

Found while designing:
- A source added on the Sources page has an editable address. If an action reused it, anyone with the web login
  could point the source elsewhere and have Rackward send the **write** credential there.
- Proxmox reuses VMIDs (0033) and Docker container names exist on many hosts: an action aimed by an ID or a name
  alone can hit the wrong thing.
- No source Rackward reads can restart a service inside a host. The ways are SSH, an agent, or restarting the
  whole guest or container (already other kinds).
- The service runs as `rackward` with `ProtectSystem=strict` and `NoNewPrivileges`: it cannot replace its binary.

## Decision
- **Config only.** Actions exist only in `config.yaml` under `actions:`; there is no switch in the app, so a web
  login can never grant itself write access. `actions.enabled` (default false), `actions.timeout` (60 s), then:
  `wol:`, `proxmox.<source>`, `docker.<source>`, `portainer.<source>`, `unifi.<source>`, `qbittorrent.<media app>`,
  `ssh.<any name>`, `upgrade:`. (0023 wrote `actions.<source>`; the level in between says what kind of write the
  entry is.) Each entry lists its kinds in `allow:` and carries **its own address and credential**; nothing is
  taken from the source's settings. Secrets are `${RACKWARD_ACTION_*}` references.
- **Refused at load:** actions enabled with `server.auth: none`; an action credential equal to the config
  source's read credential (Proxmox token ID, Portainer key, UniFi user); a Docker action URL equal to the read
  URL (a proxy that allows restarts must not be the one reads go through). `check-config` and every start list
  each enabled kind as a warning.
- **Kinds and verbs**: `wol` wake · `guest_power` start / shutdown / reboot / stop · `container_restart` restart ·
  `service_restart` restart · `ap_reboot` reboot · `port_cycle` cycle · `download_pause` pause / resume ·
  `rackward_upgrade` upgrade. **Dangerous** (the target's name must be typed, checked by the server): guest
  shutdown / reboot / stop, AP reboot, port cycle.
- **`internal/actions`**: decides what is offered for a target from the stored inventory (pure), and runs it.
  Its own HTTP client lets through only an allow-list of method + path per system, follows no redirect and
  verifies TLS (`insecure: true` logs a warning). Collectors never import it (a test checks).
- **Look before writing.** Proxmox: the VMID must still be a guest of that name (or with one of its MACs).
  Docker / Portainer: the host's own name must be the container's host. UniFi: the controller must list the
  device (an access point; a port that supplies PoE) by one of its MACs.
- **Wake-on-LAN** sends the magic packet for every MAC of a physical machine that isn't up (never a switch,
  router, AP or guest) to: `wol.broadcast` addresses, the broadcast address of each subnet the machine had an
  address in, of each of this host's networks, and 255.255.255.255, UDP port 9. Success means *sent*.
- **Service restart is SSH**, to hosts and units written in the config: key login with a **pinned host key** (no
  trust on first use), and exactly `systemctl restart -- <unit>` (with `sudo -n` unless the user is root or
  `sudo: false`), then `systemctl is-active -- <unit>`. Unit names are limited to a safe character set; nothing
  from the web request reaches the command except which listed unit. The setup guide gives a sudoers line for
  those units only. New use of `golang.org/x/crypto` (already a dependency): its `ssh` package.
- **Upgrade** needs a root helper that only root can install: `install.sh --allow-upgrades` adds
  `rackward-upgrade.path` / `.service` and a root-owned copy of the installer. The app writes the wanted version
  to `/var/lib/rackward/upgrade.request`; the helper reads it as the rackward user, accepts only `vX.Y.Z` newer
  than what runs, downloads that release's installer, checks it against `SHA256SUMS` and runs it (which keeps the
  old binary and rolls back, 0034). The result goes to `upgrade.result` and is logged at the next start. Offered
  only with `actions.upgrade: true`, the helper present, and a newer release known (the release check).
- **Running one**: `POST /api/actions` names the target, kind, verb and argument; the server decides again
  whether that is offered now, checks the typed name, refuses a second action on the same target while one runs,
  and runs it with `actions.timeout`, **not** tied to the browser's connection. One log entry per attempt
  (category *changes*): who, from where, what, on what, the outcome, refusals included. A success starts a scan.
- **API**: `GET /api/actions?subject=device:<id>|app:<name>|rackward` (empty when off), `POST /api/actions`.
  **UI**: an *Actions* card on the device page, on a media app and on About, only when something is offered; a
  confirm dialog with what will happen and the blast radius (M22).
- **Docker**: the container restart action talks to another host's Docker API, with a write login of its own.

## Consequences
- Turning actions on means editing a file on the server and restarting. That is the point.
- A source added in the app gets actions the same way (an entry with the source's name).
- qBittorrent and UniFi have no narrower role than "may change this": the guides say what the account can do.
- A device renamed by hand no longer matches by name; guests still match by MAC, containers by their host's
  discovered hostname.
- Upgrade can't be checked against a real release until the repository is public (0018).
