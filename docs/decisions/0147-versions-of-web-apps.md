# 0147: The version of web apps in containers and VMs

**Status:** accepted, 2026-12-27 (owner)

## Context
Updates (0034) knew systems, container images, media apps and DNS servers. An app installed in an LXC or a VM, the usual way on Proxmox, wasn't on it, though the
start page (0024) already knows that it's there.

## Decision
- **Ask the app itself.** `internal/appver` sends one GET an hour to an app the start page recognised, on the app's own address, without a login and without following a
  redirect. There is a list of paths per app, each checked in the app's source or on a public instance. No guessing from page titles or script names.
- **No new setup and no new login.** Home Assistant, Paperless-ngx and Syncthing say their version only to a user. For them the login of their Home widget is used, if there is one.
  The page says so when there isn't.
- **Listed once.** A container's image, a NAS's catalog, a media app and a DNS server say it already; there the app isn't asked.
- **A row belongs to a service** (`app_version`) and goes with it. What counts is the app on the device: an app at two ports is one line and one event.
- **A failed read keeps the last version.** An app that restarts isn't an app without a version.
- **Newest releases** come over the existing opt-in lookups. Codeberg is new, for Forgejo. InfluxDB keeps versions 1, 2 and 3 up to date side by side, so each is compared
  with its own line. Seerr's releases start at 3: an older Overseerr or Jellyseerr is another app and is compared with nothing.
- `services.identify: false` switches it off, because without recognising there is nobody to ask.

## Left out
- SearXNG publishes no releases. Komga and NetBox want a login and have no way to borrow one yet. Uptime Kuma, BookStack, Kavita, Memos, ntfy, Dozzle and ESPHome: no
  path confirmed.
- Links added by hand on Home: they belong to no device.

## Consequences
- Migration 00079. The apps get one more GET an hour from Rackward's address, which can show up in their access logs.
- An app behind a sign-in proxy answers with a redirect; it's listed as not read.
- A path can change with a new version of an app. Then the last version stays, and the next release of Rackward needs the new path.
