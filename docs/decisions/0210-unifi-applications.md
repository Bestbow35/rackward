# 0210 — Updates of the applications on a UniFi console

Status: accepted
Date: 2027-01-01
Amends: 0034 (updates and versions)

## Context
Updates listed the firmware of every UniFi device, not the applications on the console (Network, Protect, Access, Talk),
so a console with a Network update waiting looked up to date (discussion 96). Tests there on a UDM Pro showed that a
local View Only login can read the offered versions from the console's own `GET /api/system`.

## Decision
- **The `unifi` source reads `GET /api/system`** each cycle, with the session it already has. It is optional: firmware
  and everything else don't depend on it. Only the MAC, the model code and each application's name, version, installed
  flag and offer are kept; the full answer holds the owner's account and location.
- **One row per application**, kind *app*, on the console's device (`UpdateInfo.App`). The console is found by its MAC,
  else by being the gateway's very model. If neither fits, nothing is reported: with a Cloud Key, the site's gateway
  would be the wrong device.
- **Three answers are kept apart:** a version is an offer, `null` is up to date, and a missing field is *not known*
  (`UpdateInfo.NotSaid`). An offer without an installed version is shown too: Protect answers so until it is set up.
- **A console lists only the applications the account has a role in.** The guide keeps *Network: View Only* as the
  default and says what each further role opens (Protect's includes live video). An application that isn't listed isn't
  called missing or up to date.
- **A busy console** (timeout, 429, 5xx) keeps the last answer; a refusal drops it.
- With an API key only Network's installed version can be read (`/proxy/network/integration/v1/info`), the newest as
  *not known*. `stat/sysinfo`'s `update_available` isn't used: it said *false* while an update was offered.

## Consequences
- Access, Talk and Protect need an extra role. Connect and InnerSpace only offer *Full* or *None*, so they normally don't show.
- What Network itself answers while an update is waiting hasn't been seen yet; Protect's offer was.
- UniFi Drive's row (the UniFi NAS source) is now called an app too, instead of firmware.
