# 0076 — Links on Home are recognised like found apps: their page (local only), name or host name
Status: accepted
Date: 2026-12-12
Amends: 0024 (the start page), 0073 (a card's settings)

## Context
A card added with *Add a link* stayed bare: no icon, no widget suggestion, and its settings had no Widgets section at
all, though the API already accepted widgets on `link:` keys. The owner added Home Assistant this way (its host isn't
one Rackward discovers) and got a plain card with no way to add its widget. Links are typically typed with a
nickname or a misspelling and an IP address, so a match on the name alone wasn't enough.

## Decision
- **Every link's settings have Widgets**, as found cards do.
- **A link's page is read like a service's** (`home.Loop.Links`, `LinkReader`): its title and own icon say what app it
  is, whatever the link is called. The read is stored in `web_ident` under the link's key and pruned with the link.
  Adding a link, or saving one, triggers a round (`HomeSetup.Trigger`), so the icon shows within seconds.
- **Links are read only on local addresses** (`home.NewLocalReader`): private (RFC 1918, ULA), loopback, link-local
  and shared (100.64.0.0/10). The check is on the address each connection dials, so a host name that resolves to the
  internet is refused too. Rackward contacts nothing on the internet unless asked (decision 0068), and a link to an
  outside site is not a request to fetch it every day. TLS is verified (links have no `insecure` switch); a link with a
  self-signed certificate falls back to the next rule.
- **Otherwise the name or host name** (`home.ByLink`): the name read like a page title ("My Home Assistant") or as a
  whole short name ("HA", "hass"), else the host name's first label ("homeassistant.lan"). Never an IP alone.
- Removing a link removes its widgets (they stop reading the app, their keys go) and its uploaded icons.
- Reading pages at all still follows `services.identify`; with it off, only the name and host name rules apply.

## Consequences
- A link to a local app gets the app's own icon and its widget suggested, as a found card does.
- A link to an internet site, or to a local HTTPS app with a self-signed certificate, isn't read; it's recognised
  only by name or host name, and the icon can still be picked or uploaded by hand.
- Undoing a link's removal brings the link back without its widgets.
