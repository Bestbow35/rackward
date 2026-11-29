# 0026 — M12: Unraid and Synology
Status: accepted
Date: 2026-11-24
Amends: 0022 (M12's checklist said "Synology DSM (read-only user)"; its Done-when names a real box), 0011 (which
guests service discovery probes)

## Context
M12 adds the two NAS systems small labs run most. The lab has neither, and the owner has no box to borrow
(2026-11-24): both are built from vendor material and tested on synthetic fixtures, as 0022 allows for sources
the lab doesn't have.

Found while designing:
- **Unraid's API is GraphQL** (built into Unraid 7.2+, the Unraid Connect plugin before). Every request is a
  `POST /graphql`, reads included. API keys carry roles; **VIEWER** is "read-only access to all resources". The
  schema is generated and changes between releases: a field an older server doesn't know fails the whole query.
- **DSM has no read-only administrator.** The storage API (`SYNO.Storage.CGI.Storage`, disks, pools, volumes)
  answers only users in the *administrators* group (Home Assistant's integration needs the same). The login is a
  POST to the same `entry.cgi` every read goes to.
- **Most containers have no address of their own**: they publish ports on their host's. Service discovery (M5)
  probed only guests with an IPv4 address, so these containers' web UIs were never found.
- DSM packages (Plex, Synology Photos, Container Manager…) are the apps a Synology owner thinks of. They run on
  the NAS's own OS, not as guests.

## Decision
- **Two sources** (`internal/collector/unraid`, `internal/collector/synology`), each a normal source (config or
  Sources page, fixtures + parser tests, setup guide §6a / §6b).
- **Unraid** sends only fixed `query` documents (anything else is refused before it's sent; `POST /graphql` is the
  one allow-listed write path). Each part is its own query with fallbacks for older APIs (without the field the
  older one lacks); only the system info is required, other parts that fail are listed as source warnings. The
  key's roles are checked once (`me { roles }`): a warning if it has more than VIEWER.
- **Synology** uses a dedicated user in *administrators* with **no access to any shared folder or application**,
  not a read-only user, which DSM doesn't have. Without the group, Rackward reads what DSM allows and lists the
  rest as "not read". Only allow-listed `(API, method)` pairs are sent (`allowed()`); the login is the only POST
  (password in the body); one session per collection, logged out after.
- **Packages are guests of a new kind `app`** (`model.GuestApp`) on the NAS: running or stopped, shown with VMs
  and containers on the device page. DSM's own built-in packages (`install_type` system / system_hidden) are left
  out. Containers (both) and VMs (Unraid, Virtual Machine Manager) are guests as usual, a container's identity
  being its name (Unraid recreates containers on update; the ID changes, the name doesn't).
- **A container without an address of its own is probed on its host's addresses, at the ports it publishes
  only** (`checks.Target.HintsOnly`). The host's other ports belong to the host or to other containers. A
  container on an Unraid custom network named after a host interface (`br0`, `eth0`, `bond0`, `br0.10`:
  Unraid's macvlan/ipvlan networks) has its own address and MAC instead.
- **Health into M7's grading, no new kinds:**
  - Unraid: the array is pool `array` (degraded when not started or a disk is disabled / missing / wrong; usage
    graded; the last parity check's failure or errors raise a warning; shares listed in its details); each
    assigned disk is a disk under its slot name; each cache pool a pool graded on usage; unassigned disks too; the
    boot flash left out. **The parity check's age isn't graded**: Unraid doesn't schedule one by default and many
    run them quarterly, and `scrub_max_age` is about ZFS scrubs.
  - Synology: storage pools → pool (`pool1`, like DSM's `volume1`), volumes → storage (usage graded), drives → disk, Hyper Backup
    tasks → backup (last result, last good run against `backup_max_age`; never run → "no successful backup on
    record"). Hyper Backup times have no zone and are read in the Rackward host's zone.
  - Synology: a health read that fails for a moment drops the whole health read for that cycle (stored items
    stay), as TrueNAS does; a missing permission is permanent and simply not read.
- **HTTP errors no longer repeat the request's URL** (`httpx.Do` unwraps `*url.Error`): DSM passes the session ID
  in the query string, and an error must not put it in a log.

## Consequences
- **Not verified on real hardware.** Unraid is shaped after its generated GraphQL schema; Synology after DSM 7
  answers recorded in py-synologydsm-api's tests (storage, network, packages) and the API names DSM's own UI uses
  (Container Manager and Hyper Backup answers are the least certain: both known shapes are accepted). The setup
  guide and tracker say so. The first owner of a real box: `rackward probe unraid|synology -record <dir>` and the
  fixture scrubber (both have wire types).
- The M12 Done-when ("on a real box the NAS shows its disks, pools and apps") is checked against the fixtures
  served over HTTP to a running Rackward instead: collector → correlate → store → API → device page.
- The demo lab doesn't get an Unraid or Synology box: M12 adds no page, and the existing NAS covers the Health
  page's screenshots.
- A future Docker / Portainer source (M14) gets the same container rule for free.
