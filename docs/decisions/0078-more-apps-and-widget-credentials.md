# 0078 — 39 more apps recognised, and what a widget needs said up front
Status: accepted
Date: 2026-12-12
Amends: 0024 (the start page's app fingerprints), 0065 (Home widgets), 0077 (Add a link from an address)

## Context
Of the 158 Home widget kinds that read an app on the network, 50 belonged to no app Rackward recognises, so a card
or link for those apps had no icon and no widget suggestion. The owner asked for the same treatment for them, and for
Rackward to say when an app's widget needs credentials.

## Decision
- **39 apps join `home.Apps`** with the widget that reads them (`Def.Apps`): Arcane, Dockhand, What's up Docker,
  Watchtower, PeaNUT, Pulse, Argo CD, FRITZ!Box, Gluetun, NetBird, Pangolin, NetAlertX, SWAG dashboard,
  DeveLanCacheUI, Channels DVR, HDHomeRun, Dispatcharr, xTeVe, Unmanic, Your Spotify, BookLore, BookOrbit, Atsumeru,
  Suwayomi, Medusa, pyLoad, qui, slskd, Sportarr, Ghostfolio, LubeLogger, mailcow, SparkyFitness, Mastodon, OpenDTU,
  Spoolman, Plant-it, RomM; UniFi Drive's widget joins the existing UniFi app.
- **Titles come from each project's own source** (its `index.html`, layout or template), not guessed: several differ
  from the name ("NetAlert X", "plant_it", "WUD", "mailcow UI", "Dashboard - Pangolin", "DeveLanCacheUI_Frontend").
  Watchtower and Gluetun serve only an API, so they're mostly recognised by their guest's name.
- **Left without an app**: apcupsd (not a web page), Caddy (its `Server` header is on every site it proxies, so it
  would mislabel them), and the widgets that aren't an app (custom API, iframe, calendar, feed, resources, game
  servers, Minecraft, camera stream, Syncthing relay).
- **Icons**: the 35 the pinned dashboard-icons set has are bundled (`make icons`, slugs named as the set names them);
  Atsumeru, OpenDTU, qui and the SWAG dashboard have none there (`TestAppsWithoutIcon`).
- **`Def.Credentials()`** says whether a widget needs a key, token or password: `required`, `optional` (only when
  the app's own login is on: an optional auth, or secret inputs that aren't required) or `none`, and names them (the
  secret inputs' labels, a username first). It's in `widget-defs`, and the address lookup of 0077 returns the widget a
  recognised app gets with it. *Add a link* says it under the app's name ("Its widget needs credentials: Home
  Assistant's address (port 8123) and a long-lived access token."), and so does a card's Widgets section before a
  widget is added.

## Consequences
- 147 of the 158 widget kinds now belong to an app that's recognised by its page or name.
- A page titled "Pulse Connect Secure" (a VPN appliance) would read as Pulse; unlikely in a homelab, and the icon
  and name can be changed by hand.
- Fingerprints for apps not running in the lab are from their source; one that renders its title only in the
  browser (a single-page app) is recognised by name only until a body marker is added.
