# 0079 — A card offers to read its app as a source
Status: accepted
Date: 2026-12-12
Amends: 0015 (in-app source setup), 0014 (media app setup), 0077 (Add a link from an address)

## Context
A card or link Rackward recognises is often an app it can also read as a source (Pi-hole, Proxmox, Nginx Proxy
Manager…) or as a media app (Sonarr, Plex…). Setting that up meant going to Sources or Media and typing the address
again. The owner asked for a recognised card to fill that in.

## Decision
- **`home.AppSources` and `home.AppMedia`** map an app to the source kind or media app kind that reads it at the
  address its web UI answers on. Apps read somewhere else (ESXi over SNMP, Caddy's admin API, a Docker host's socket
  proxy) are left out.
- **`GET /api/home/tiles/{key}/source`** says whether a card's app can be read that way, and which source or media
  app reads its address already (same host and port; a missing port is the scheme's). For a media app, an address
  the Media page learnt the app is also reached at (a router's port forward, its `Aliases`) counts too. The address lookup of 0077
  returns the same offer for a page that answered.
- **The card's settings** show either "Rackward reads it as a source too (name)" or a short note with *Set it up as a
  source*, which opens that kind's form on Sources (`#/sources/<kind>?url=`) or Media (`#/media?add=<kind>&url=`)
  with the address filled in. The person still adds the read-only login or key, with the guide beside it; nothing is
  added by itself. *Add a link* says the card will offer it.
- Not offered in the demo (its sources are built in) or for a kind this build has no collector for.

## Consequences
- The offer only fills the address: a source whose API listens elsewhere than its web UI (Traefik's API port, for
  one) may need the port changed in the form, which its Test then says.
- Proxmox clusters: a card for one node offers a source even when another node's address is the source. The source's
  name in "reads it already" makes a duplicate easy to spot.
