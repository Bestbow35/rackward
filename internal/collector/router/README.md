# collector/router — M13 (decision 0028)
Routers and firewalls: `openwrt`, `opnsense`, `pfsense`. Three kinds, one package. Each reader parses its answers
into one vendor-neutral `info`, and `build` (router.go) turns that into the snapshot, so the three behave the same.

What a snapshot holds:
- **The router** (device key `router`, kind router, `MayBeGuest`: a router OS in a VM may merge with that VM by
  MAC), its ports / bridges / VLAN interfaces and their addresses. Bridges, VLANs and bonds share a NIC's MAC: only
  the first port (physical first) carries it.
- **The ARP table** as observed `client:<mac>` records (like a controller's client list), named from DHCP leases
  or host hints. They merge into known devices and guests by MAC in correlate. The router's own MACs are left out.
- **VPN tunnels** (OpenWrt, decision 0040) are `vpn` health items: degraded when down; `diff` also grades them by
  their traffic counters. An interface with `auto '0'` isn't watched.
- A network on a `tun` / `tap` device (an OpenVPN tunnel with its own interface) is a VPN, not a WAN, and is up
  when the device is.
- **WAN gateways** as health items of kind `gateway`, read every cycle (`HealthRead` lists the router whenever the
  gateway part was read; a failed gateway read keeps the stored items).
- **`Snapshot.Routers`** (`model.RouterInfo`): networks (role wan/lan/vpn/other, VLAN, CIDR, DHCP pool), leases,
  port forwards, VPN peers, and `Missing` (parts not read and why). Carried by correlate → diff → the `router`
  table like M11's routes: an answering source replaces its row, a failed one keeps it. **No events.**

Read-only:
- **OpenWrt**: ubus over rpcd's JSON-RPC. Every request is `POST /ubus` (the one allow-listed write path);
  `owCalls` lists the only ubus calls sent (plus `session login`), `owAllowed` refuses anything else. Answers are
  re-encoded through their wire types at fetch time (`wire_openwrt.go`), so WireGuard private keys and PPPoE
  passwords in `uci get network` are never kept. M20: the full `uci get` answers are also rendered into `config.uci`
  (`uci export`-like) at fetch time with every secret masked (`config.go`); `system`, `wireless`, `dropbear` and
  `uhttpd` are read for it only (`configOnly`, optional), never `rpcd`. A login whose ACL can write is logged once as a warning.
  M17 (decision 0032): `uci get upnpd` + `luci.upnp get_status` (optional: "not found" = not installed, not a missing
  part) → `RouterInfo.UPnP`; a WireGuard interface with `listen_port` → `RouterInfo.VPNServers`.
- **OPNsense / pfSense**: GET only (`opnEndpoints`, `pfEndpoints`; the shared client refuses every other method).
  M20: OPNsense's config.xml (`GET /api/core/backup/download/this`) is read only if the user holds *Diagnostics:
  Configuration History* (optional: it can revert); a 403 is the default and not a part missing. Masked at fetch
  (`MaskXML`) into `config.xml`. pfSense has no config read.
  An endpoint may list fallback paths (other releases, other DHCP servers), tried on 404/400. A 403 names the
  privilege to add.

**FRITZ!Box** (decision 0080): TR-064 SOAP over HTTP digest, port 49000 (49443 for https; another port in the URL is
kept). `tr64desc.xml` (no login) gives the model, the MAC (the UDN's last 12 digits) and every service's control URL.
`fritzCalls` lists the only actions sent, all of them reads a FRITZ!OS user with **no rights** may call (First Steps
§6.1): `Hosts:1` `GetHostNumberOfEntries` + `GetGenericHostEntry` per index (one call per host, up to 1,000),
`UserInterface:1` `GetInfo` + `X_AVM-DE_GetInfo` (never `X_AVM-DE_CheckUpdate`), and the IGD's
`WANIPConnection:1` `GetStatusInfo` + `GetExternalIPAddress` (no login; a missing part when UPnP status is off).
Online hosts are the ARP-like neighbours, DHCP hosts the leases; the box's update offer is `Snapshot.Updates`
(`info.Updates`). The digest transport replays a SOAP body (GetBody). Raw files are JSON written by Fetch
(`wire_fritzbox.go`). Fixture: `testdata/fritzbox/synthetic-7.57/` (synthetic, from FRITZ!'s TR-064 documents).

**Linksys Velop** (decision 0137): JNAP, `POST /JNAP/` with the action in `X-JNAP-Action`, as `admin` with its password: there is no
read-only login. `velopReads` lists the only eight actions sent; each version follows the services `core/GetDeviceInfo` lists. A refused
password pauses the reader for an hour (`loginPause`), so it can't lock the admin account. The main node is the router (an access point in
bridge mode), the other nodes are access points, and `Snapshot.WiFi` says who is on which, a wireless mesh link included; a signal older than
`freshSignal` is left out (`SignalDBm` 0). Fixture: `testdata/velop/synthetic-1.0.13/` (synthetic).

**EdgeOS** (decision 0180): the API of the EdgeRouter's web UI. GETs (`edEndpoints`), the login (`/api/login2`, or the form on `/` for EdgeOS 2) and one message on `/ws/stats` that
subscribes to `interfaces` (`edSubscribe`); link state, MACs and a WAN's DHCP address are only there, so it is required. A read that fails on a kept session logs in once more. EdgeOS answers 200 with
`success` 0 to what it can't do: a missing part. Objects whose keys people chose (`edNamed`, `edHosts`) are kept as lists, so the scrubber reaches the names; both forms are read. No ARP
table: with `snmp_community` that one table is read over SNMP v2c (`snmp.ARP`, decision 0186) into `arp.json`, and only hosts on a LAN of the router count. Fixture: `testdata/edgeos/3.0.1/` (recorded, no forwards) and `testdata/edgeos/synthetic-3.0/` (synthetic).

**GenieACS** (decision 0203): one TR-069 router from its ACS's API, `GET /devices/` only. `genieFlatten` makes the nested document a sorted parameter list and masks secrets
(`genieSecret`) at fetch; `tr098` and `tr181` read the two data models. Values carry the time GenieACS read them: `fresh` keeps old ones from saying what is so now. The
config is the writable parameters plus the capabilities. No `_host.txt`: the URL is GenieACS's, the router's address comes from `ConnectionRequestURL` or its LAN. No fixture yet.

Raw files: one JSON per endpoint, plus `_host.txt` (the router's address from its URL), `_at.txt` (read time:
relative lease / handshake times are made absolute with it) and `_missing.txt`. Parse is pure over those.

Fixtures: `testdata/openwrt/synthetic-24.10/`, `testdata/opnsense/synthetic-26.1/`,
`testdata/pfsense/synthetic-rest-v2/` (synthetic, from each vendor's docs). Tests: `openwrt_test.go` (parser, the
call allow-list, login + session expiry over httptest), `rest_test.go` (both REST parsers, fallbacks, 403 hints,
GET only).
