# 0124 — An app or guest deleted on purpose is not an outage

Date: 2026-12-23
Status: accepted
Amends: 0048 (which guests leave the inventory), 0013 (when a problem is told)

## Context

An app deleted on a TrueNAS sent "DOWN: … connection refused". Service checks notice within about 2 minutes that a port is
closed; the inventory needs `gone_after_cycles` (2) scans, up to 10 minutes. The alert was decided in between, though the
last scan already said that the app was no longer there. Afterwards the app stayed as "gone": decision 0048 removes only Proxmox's guests.

## Decision

- **A TrueNAS app its NAS no longer lists is removed** like a Proxmox guest (0048): after `gone_after_cycles` scans, with its
  services and checks, as `device_removed`. Installed again, it is the same app with its notes.
- **An empty app list counts only when it is sure.** TrueNAS also answers `app.query` with nothing while its app service is
  down. When the list is empty, `docker.network.query` is asked too (names only, Read-only Administrator role): Docker always has
  networks of its own, so an answer with some means that it runs and there are no apps (`Snapshot.GuestsComplete`). Without
  that, the apps become "gone", as before.
- **A problem on a guest or app missing from its system's last trusted list waits** (`device.unlisted`, migration 00060). The
  alert loop asks for another scan, at most every 30 s. Removed: the alert is dropped and nothing is sent. Listed again and still
  down: it is told. Not certain after 5 minutes (the system stopped answering): it is told like any other.
- The same wait holds for critical ("immediate") rules, but only when a finished scan already missed the guest.
- **A closing message never says "back" when the thing isn't.** A service whose guest is gone is no longer checked, and the message
  says that instead of "Back after …".

## Consequences

- An app that crashes or is stopped is still listed, so it alerts as before; so does a NAS whose app service goes down.
- Deleting an app while a scan still sees it stopped can send "app … stopped". That is what the NAS said.
- Docker, Unraid, Synology and ESXi guests keep 0048's rule: they stay as "gone", and deleting one can still send "down".
- The `service_down` event stays in the history: the port did stop answering.
