# 0032 — M17: the exposure audit
Status: accepted
Date: 2026-11-26
Amends: 0028 (`RouterInfo` gains VPN servers and UPnP; the OpenWrt ACL two calls), 0031 (UniFi reads `rest/setting`),
0013 (two notice kinds); continues past M13–M16 while their live checks wait (owner's call: "keep building")

## Context
M17: "what the internet can reach": port forwards, UPnP mappings, tunnels (M11), VPN endpoints, proxied domains;
each traced to its service and graded (auth? TLS? known admin UI? outdated per M19?); `exposure_new` when something
becomes reachable. Done-when: every forward and tunnel on the lab is listed and traced; adding a forward raises one
event.

Found while designing (live lab, 2026-11-26):
- The lab's internet edge is the UniFi gateway (one forward: Plex) and a Cloudflare Tunnel (12 names over four
  tunnels). A View Only UniFi account reads `rest/setting` (UPnP on/off) and the VPN networks in `rest/networkconf`
  (the One-Click WireGuard server's port, an IPsec site-to-site peer). **UniFi has no endpoint that lists UPnP
  mappings** (`stat/upnp`, `v2/…/upnp` → 404); the lab has UPnP off.
- OpenWrt's miniupnpd mappings are readable through luci-app-upnp's `luci.upnp get_status` (a read) and its state
  through `uci get upnpd`; neither exists without the package.
- Nothing says whether a service asks for a login, except what M10 already reads: each service's page, its app
  fingerprint and HTTP status (401/403 = a login prompt).
- A reverse proxy's names are reachable from the internet only if something forwards to the proxy; the lab's NPM
  isn't forwarded (its names that are public go through the tunnel).
- Reporting every forward of a router as "new" the first time its source is read (or the first scan after an
  upgrade) would flood the owner with notices about things that were always there.

## Decision
- **The data**: `RouterInfo.VPNServers` (kind, name, interface, protocol, port, site-to-site peer) and
  `RouterInfo.UPnP` (on, mappings, `MappingsUnknown`), stored in `router.vpn_servers` / `router.upnp` (migration
  `00025`). UniFi: VPN servers from its VPN networks, UPnP from `rest/setting` (only `upnp_enabled` is kept; every
  other setting is dropped at fetch). OpenWrt: a WireGuard interface with a `listen_port` is a server; `uci get upnpd`
  and `luci.upnp get_status` are added to `owCalls` and the ACL (setup guide §5a, in-app guide); "not found" for
  them means not installed and isn't a missing part. OPNsense / pfSense: forwards only (their VPN server and UPnP
  APIs are left for later).
- **`internal/exposure`** (pure, depends on `model` only): `Collect` lists enabled forwards, UPnP mappings, enabled
  VPN servers, Cloudflare Tunnel names, and a proxy's names when a TCP forward reaches the proxy's device on 443
  (HTTPS names) or 80 (plain ones); each with a stable key. `Grade(Facts)` → `danger` / `warning` / `ok` with reasons,
  worst first: a risky port with no recognised app on it (SSH, Telnet, FTP, RDP, VNC, SMB, NFS, rpcbind, SNMP, DNS,
  MQTT, databases, the Docker API, Proxmox's 8006) or an admin app (hypervisors, NAS, container managers, routers,
  proxies' admin UIs, DNS filters, BMCs) or an app with no login by default → danger; plain HTTP, a page that may not
  ask for a login, nothing known answering, an unknown address, a UPnP mapping → warning; HTTPS / a tunnel to an app
  with its own login or a 401/403 page, a VPN → ok. **Outdated (M19) isn't graded yet**: there's no version data.
- **Events in diff** (`exposures.go`): each cycle `exposure.Collect` over the next state; a key not seen before is
  `exposure_new` **only if its source was tracked last cycle** (`State.ExposureSources`, table `exposure_source`): a
  source read for the first time, the first cycle and the first cycle after an upgrade are inventory. A key gone for
  `gone_after_cycles` cycles is `exposure_gone`. A failed source keeps its routers' / routes' state (as before), so its
  exposures stay; a removed source's are dropped silently. Open ones are kept in `exposure` (key, kind, source, label,
  since). Subject `exposure:<key>`; the event's device is the one reached (else the router / proxy). Both kinds are
  **notices**; an *Internet exposure* preset (`exposure_new`) is on by default. Not graph problems: being reachable
  isn't "down".
- **`GET /api/exposure`**: each item traced with M11's chain (the backend part of `chainer.route` is now `reach`, used
  by both), its service, app and grade; routers' UPnP state; forwards that are configured but off; what sources are
  behind the page. **UI**: Network → **Exposure**, worst first, the chain on a click; says when no router or tunnel is
  read.
- **Demo**: WireGuard server, UPnP on with a console's mapping, and an SSH forward to build-01 while it runs (one
  `exposure_new`, then `exposure_gone` each period).

## Consequences
- The OpenWrt ACL in the guides grew two entries (`luci.upnp`, `uci upnpd`): the owner's pending M13 setup must use
  the new one.
- A proxy whose names are reached on non-standard ports (a forward 8443 → proxy:443 is matched; proxy:8443 isn't),
  or through another proxy, isn't traced to its names.
- Cloudflare Access policies in front of a tunnel aren't read: a tunnel name to an app Rackward doesn't recognise
  shows "can't tell whether it asks for a login" even when Access guards it.
- UPnP mappings on UniFi, and VPN servers / UPnP on OPNsense and pfSense, aren't listed.
