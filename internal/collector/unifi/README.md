# collector/unifi — M1 (+ M16, M19, M20, M23)
UniFi Network on a UniFi OS console (UDM/UDR/Cloud Key Gen2+) or a self-hosted controller.
Read-only local account (View Only role). See ../README.md for the collector contract and
docs/setup-guide.md §3 for setting up access.

## Endpoints (verified 2026-11-21, UniFi OS console, Network app)
| Call | Raw file | Gives |
|---|---|---|
| `POST /api/auth/login` | — | session cookie + `x-csrf-token` header (self-hosted: `POST :8443/api/login`) |
| `GET /proxy/network/api/self` | `self.json` | `is_super`: **must be false**, else the snapshot carries a warning |
| `GET /proxy/network/api/s/<site>/stat/device` | `stat/device.json` | devices: `model` code, `port_table`, `ethernet_table`, `lldp_table`, `uplink`, `lan_ip` |
| `GET /proxy/network/api/s/<site>/stat/sta` | `stat/sta.json` | clients: `mac`, `is_wired`, `sw_mac` + `sw_port` (→ FDB entries), `ip`, `oui` |
| `GET /proxy/network/v2/api/site/<site>/device` | `v2/device.json` | grouped lists incl. **Protect, Access, Talk** devices with product names |
| `GET /proxy/network/api/s/<site>/rest/networkconf` | `rest/networkconf.json` | M16: networks: subnet, VLAN, DHCP range, purpose (LAN / VPN / WAN), default network |
| `GET /proxy/network/api/s/<site>/rest/portconf` | `rest/portconf.json` | M16: port profiles' VLAN settings |
| `GET /proxy/network/api/s/<site>/rest/user` | `rest/user.json` | M16: known clients' fixed IPs (reservations of offline clients) |
| `GET /proxy/network/api/s/<site>/rest/portforward` | `rest/portforward.json` | M16: the gateway's port forwards |
| `GET /api/system` (the console itself, optional) | `system.json`, reduced to `System` | the console's applications, their versions and offered updates (0210) |
| `POST /api/auth/logout` (CSRF header) | — | end of each cycle |
| `GET /proxy/network/integration/v1/info` | `info.json` | only with an API key (401 with a session login): the Network version (0210) |
(Self-hosted controllers: the same paths without the `/proxy/network` prefix.) The shared client
allow-lists only the login/logout POSTs.

## Normalised output
- Ports are `Port <port_idx>`, and the UniFi port name ("SFP+ 1") is the label (decision 0006).
  Gateway ports get `ifname` (`eth10`) as an alias. A device without a `port_table` (an AP)
  gets one port from `ethernet_table` + `uplink.port_idx`.
- Device MACs: `mac` + internal `ethernet_table` MACs (`srv0`, `rt0`); `chassis_id` = `mac`.
- Gateways: mgmt IP = `lan_ip` (`ip` is the **WAN** address).
- LLDP: `local_port_idx` → `Port N`; UniFi renders port-ID subtype "local" as `local Port 18`,
  and the prefix is stripped; MAC port IDs are normalised.
- Clients are `observed` devices of kind `client` (a client that is also a UniFi/Protect device
  is reported once). A device from the v2 lists that is a wireless client (a Wi-Fi camera) gets a `wireless`
  interface, not `ethernet`; its access point comes from the Wi-Fi report (decision 0045). Wired clients' `sw_mac`/`sw_port` become FDB entries; one naming a port
  that isn't in the switch's `port_table` is marked `NoSuchPort` and makes no cable (issue 7). UniFi reports the
  nearest UniFi switch, so everything behind a non-UniFi switch shows on that switch's uplink port.
- `model` is a code (`USPM24P`) → `ModelCode`; it is resolved via the UniFi public catalog in M4.

## Networks and VLANs (M16, decision 0031; verified on the UDM-SE with View Only, 2026-11-25)
- With `rest/networkconf` read, the snapshot carries a `RouterInfo` (kind `unifi`) on the gateway: LANs (default
  network = VLAN 1), VPN subnets, the WAN from `wan1`/`wan2` (skipped when nothing is plugged in), leases (fixed IP =
  reservation; `dhcpend_time` present = a lease with no end time: its value is a duration), forwards. All four
  `rest/*` reads are optional.
- Port VLANs (`networks.go`, `portVLANs`): own settings, else the port profile's; see decision 0031 for the modes.
  A gateway's WAN port (`network_name: wan`) and APs carry none.

## Exposure (M17, decision 0032)
- `rest/setting` (`FileSettings`): only the `usg` entry's `upnp_enabled` is kept (other settings hold secrets) →
  `RouterInfo.UPnP` with `MappingsUnknown` when it's on: UniFi has no endpoint listing UPnP mappings.
- VPN servers from `rest/networkconf`'s VPN networks (`vpn_type`, `local_port`, `wireguard_interface`,
  `ipsec_peer_ip`): WireGuard / OpenVPN / L2TP servers, site-to-site tunnels with their peer.

## Not yet verified
- UniFi LAGs (`aggregated_by` / `lag_member`): the lab has none on UniFi.
- API-key auth (`X-API-KEY`) against the classic endpoints.

## Firmware updates (M19, decision 0034)
Each device's `upgradable` / `upgrade_to_firmware` (stat/device) → an `UpdateInfo` ("UniFi firmware", its version,
the newer one when the controller offers it). The fixture marks one switch upgradable (7.5.15 → 7.6.11).

## Applications (decision 0210)
`apps.go`: each of `/api/system`'s `apps.controllers` that is in `appNames` → an `UpdateInfo` with `App`, on the console's
device (by MAC, else the gateway when the model code is the same; otherwise nothing). `updateAvailable`: a version = offered,
`null` = up to date, missing = `NotSaid`. Only applications the account has a role in are listed. A timeout, 429 or 5xx
keeps the last answer, a refusal drops it. Answers from a UDM Pro, UniFi OS 6.2.7 (discussion 96).

## Config history (M20, decision 0035)
`config.go`: per device *UniFi device settings* (the setting fields of `stat/device`: `[settings]`, one `[port N]`
per port override, one `[radio X]` per radio's settings) and per site *UniFi site settings*, on the gateway (none:
no device) from `rest/networkconf`, `wlanconf`, `portconf`, `portforward`, `firewallrule`, `firewallgroup`,
`routing`, `dynamicdns`, `radiusprofile`, `setting` and `v2/api/site/<site>/firewall-policies` (each optional): one
`[section "name id"]` per item, JSON with keys sorted, `hits` / `last_hit` dropped, secrets (`x_*` …) masked. The new
`rest/*` files have no wire types, so `make fixtures` doesn't keep them: the fixture's `rest/wlanconf.json` and
`v2/firewall-policies.json` are synthetic.

## Wi-Fi (M23, decision 0038)
An AP that reaches the network over another AP's Wi-Fi (`uplink.type` = `wireless`, `state` = 1) is a client of that AP
(`uplink_mac`, `radio`, `channel`, `signal`, `tx_rate` / `rx_rate`): `stat/sta` doesn't list it (decision 0152). LLDP entries on
its `vwire…` and `mld…` (Wi-Fi 7 multi-link, MLO) interfaces are the same connection and are skipped.

`wifi.go`: per AP, its radios from `radio_table` (settings: channel, `ht` width, `tx_power` or `max_txpower`, antenna
gain) overlaid with `radio_table_stats` (the running channel and transmit power, `num_sta`, `cu_total`), and every
wireless client of `stat/sta` on it (`ap_mac`, `signal`, `noise`, `radio`, `channel`, `tx_rate` / `rx_rate` in kbit/s,
`satisfaction`), with the client's device key. Same two files as before: no new endpoint. The lab fixture has 3 APs
(one with a 6 GHz radio) and their wireless clients.
