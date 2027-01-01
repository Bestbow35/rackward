# collector/mikrotik — RouterOS v7 REST
See ../README.md for the contract and docs/setup-guide.md §4 for setting up access.

> ⚠️ Built from MikroTik's documentation. The lab CRS317 ran SwitchOS during M1, so
> the fixtures in `testdata/mikrotik/synthetic-7/` are **synthetic**. Replace them with a
> scrubbed recording (`rackward probe mikrotik -record …`, then `tools/scrub`) and re-check
> the assumptions below.

## Requests
| Call | Raw file | Gives |
|---|---|---|
| `GET /rest/system/identity` | `system/identity.json` | name |
| `GET /rest/system/resource` | `system/resource.json` | board name, version |
| `GET /rest/system/routerboard` | `system/routerboard.json` | model, serial |
| `GET /rest/interface` | `interface.json` | every interface: `type`, `default-name`, MAC, `running`, `comment` |
| `GET /rest/interface/bonding` | `interface/bonding.json` | bonds: `slaves`, `mode` |
| `GET /rest/interface/bridge/host` | `interface/bridge/host.json` | MAC table (`local=true` rows = own MACs, skipped); port = `on-interface` |
| `GET /rest/interface/bridge` | `interface/bridge.json` | M16: `vlan-filtering` per bridge (off = every port passes every tag) |
| `GET /rest/interface/bridge/port` | `interface/bridge/port.json` | M16: each bridge port's `pvid` (untagged VLAN) and `frame-types` |
| `GET /rest/interface/bridge/vlan` | `interface/bridge/vlan.json` | M16: `vlan-ids` × `current-tagged` (else `tagged`) ports; a bond's VLANs go to its members too. Synthetic only |
| `GET /rest/ip/neighbor` | `ip/neighbor.json` | LLDP/CDP/MNDP: `interface`, `mac-address` (chassis), `interface-name` (port ID), `identity`, `address4` |
| `GET /rest/ip/address` | `ip/address.json` | addresses; the one matching the URL host is the mgmt IP |
| `GET /rest/ip/arp` | `ip/arp.json` | clients (decision 0161, `clients.go`): `status`, `complete`, `published`; checked against the MAC table |
| `GET /rest/interface/wifi` | `interface/wifi.json` | Wi-Fi (decision 0198, `wifi.go`): `radio-mac`, `master-interface`, `cap`, `configuration.mode`, `channel.band`. Quiet when missing |
| `GET /rest/interface/wifi/registration-table` | `interface/wifi/registration-table.json` | Wi-Fi clients: `interface`, `mac-address`, `signal`, `band`, `tx-rate`, `rx-rate`, `dhcp-address`, `dhcp-hostname` |
| `GET /rest/interface/wifi/radio` | `interface/wifi/radio.json` | `radio-mac` → `cap` (on a CAPsMAN; a radio without one is local), `bands` (the radio's band when it has only one) |
| `GET /rest/interface/wifi/configuration` | `interface/wifi/configuration.json` | profiles: `name` → `mode` (for an interface without a mode of its own) |
| `GET /rest/interface/wifi/capsman/remote-cap` | `interface/wifi/capsman/remote-cap.json` | CAPs: `identity`, `base-mac`, `address`, `common-name`, `board-name`, `serial`, `version`, `state` |
| `POST /rest/interface/bonding/monitor-slaves` `{"bond":…,"once":""}` | `interface/bonding/monitor-slaves/<bond>.json` | LACP `partner-sys-id`, `partner-port-number` (802.3ad bonds only) |
The POST is a read-only monitor command and is the only non-GET request the shared client
lets through (decision 0006).

## Normalised output
- Interface names as RouterOS reports them. Physical ports are ordered naturally by
  `default-name` (`ether1`, then `sfp-sfpplus1…16`) → `PortIndex`. The kind comes from the
  default-name prefix.
- Kind `switch` for CRS/CSS models (MikroTik's switch lines), otherwise `router`.
- Clients: `ip/arp` through `Snapshot.AddClients`, without the interfaces of the list `WAN` (`interface/list/member`), else those of the default route (`ip/route`); names from
  `ip/dhcp-server/lease`. Aged entries need the MAC in `interface/bridge/host`.
- Wi-Fi (decision 0198): registration-table clients go to `Snapshot.WiFi` on their access point (self, or a CAP `cap:<base-mac>`) and to
  `Snapshot.AddClients` as connected. A CAP is matched by MAC first, by identity only when unique, otherwise its clients have no access point.
  The wifi files are re-encoded through their wire types when read (`keepWiFiFields`).
- `ip/neighbor.interface` can list several (`sfp-sfpplus13,bond1,bridge`): a bond member beats its bond.

## Assumptions to verify on a live device
- With LLDP on a bond slave, `interface` names the member, not just the bond.
- `monitor-slaves` field names, and whether the read-only group (`read,api,rest-api`) may run it.
- That an `incomplete` ARP entry has no `mac-address` in REST.
- Wi-Fi: checked on RouterOS 7.25.3 (CAPsMAN, one CAP): `cap` is `identity@<MAC>%<interface>`, the MAC being the one in `remote-cap.address`;
  `tx-rate` / `rx-rate` are bits per second (a rate with a unit is read too). Not yet a recording.
- SFP DOM (`ethernet/monitor`) and link speed are not read yet (M4).

## Updates (M19, decision 0034)
`system/package/update` (optional; `latest-version` only after a *Check for updates*: Rackward never starts one) →
RouterOS's `UpdateInfo`; `system/routerboard`'s `current-firmware` / `upgrade-firmware` → RouterBOOT's.

## Config history (M20, decision 0035)
RouterOS REST has no GET export (`/export` is a POST command). `config.go`: Fetch GETs each menu of `configMenus`
not already read (quietly skipping a menu that isn't there), and `renderConfig` writes an `/export`-like
*RouterOS configuration*: a `/menu` header, `add k=v …` per static item (`set …` for one-object menus), properties
sorted, `dynamic=true` items, counters and state (`rosRuntime`, `menuRuntime` per menu, `rx-*`, `tx-*`, `fp-*`, `driver-rx-*`, `driver-tx-*`)
left out, secrets and an SNMP
community's name masked. Built only when at least three config menus were read (older recordings have none).
