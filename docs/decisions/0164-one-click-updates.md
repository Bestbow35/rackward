# 0164 — Updating Rackward with a button
Status: accepted
Date: 2026-12-27
Amends: 0042 (the upgrade action: what turns it on, where it is offered), 0047 (the banner), 0145 (view-only users: not for them)

## Context
0042 built updating from the app: the app writes the version it wants, and a root helper that `install.sh --allow-upgrades` installs does the rest.
Nobody could use it:

- **The button never showed.** The release check keeps versions without their `v` (`1.25.1`), and the action accepted only `v1.25.1`. The tests used
  the second form, and it was never tried on a real installation (0042 says why).
- It took three steps: the helper, `actions.enabled` and `actions.upgrade` in `config.yaml`, and a restart.
- It was only on the About page. The banner on every page, which people do see, said how to update by hand and didn't mention it.
- What came of it was only in Logs.

## Decision
- **The helper is the switch.** Only root can install it, so it says the same as the config did: a web login still can't give itself anything. With it, any
  admin is offered newer releases, whatever `actions:` says; view-only users aren't, and get a 403; all other actions stay as they were. `actions.upgrade` still loads and does nothing.
  `install.sh --no-allow-upgrades` turns it off. Never with `server.auth: none`. A warning at every start says that it is on.
- **One command turns it on**, on an installation by `install.sh`: the installer's own, with `--allow-upgrades`. *How to update* shows it where it isn't on yet.
- **The banner's button is *Update*** where it is on. It asks first, as every action does. While it runs, every page says so; the page loads itself again once the new
  version answers (0061). When it doesn't work, the banner says what went wrong, with *Try again* and the steps by hand. About has the button too, for who hid the banner.
- **The server says how it is doing** (`one_click` in `GET /api/about`: `off`, `ready`, `running`, `failed`). It is kept in memory: an update that works ends with a restart, and the
  helper answers one that doesn't after the version before is running again. A helper that hasn't answered after 17 minutes (its service is stopped after 15) is given up on.
  A request it hadn't taken when Rackward restarts counts as running from then, or its file would be in the way of every later one.
- Nothing updates by itself: 0023's *never automatic* stands.

## Consequences
- Somebody who installed the helper but left actions off in the config has the button after this update.
- In a container the image is what's updated, from outside: no button there (0150 undoes a failed one). Nor for a build from source.
- The helper installs only a newer official release, checked against its `SHA256SUMS`, as before: an admin can choose when, not what.
