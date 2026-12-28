# collector/omada — decision 0175
One site of a TP-Link Omada controller, through its official Open API. A client in the mode Client Credentials with the Viewer role; setup guide §3a.

| Call (below `/openapi/<version>/<omadacId>/sites/<siteId>`) | Raw file | Gives |
|---|---|---|
| `GET /api/info` (no login) | `info.json` | `omadacId`, version |
| `POST /openapi/authorize/token?grant_type=client_credentials` | — | access token, kept until it runs out |
| `GET /openapi/v1/<omadacId>/sites` | `site.json` | the configured site, else the default one |
| `v1 /devices` | `devices.json` | switches, access points, gateway (needed) |
| `v1 /clients` | `clients.json` | who is on which port or access point (needed) |
| `v1 /switches/ports/overview` | `switch-ports.json` | every switch's ports: link, speed, PoE, LAG, VLANs |
| `v1 /switches/<mac>/lldp-neighbors` | `lldp/<mac>.json` | neighbours |
| `v3 /topology` | `topology.json` | the controller's tree: both ports of each uplink, mesh links |
| `v1 /aps/<mac>/radios` | `radios/<mac>.json` | channel, width, power, airtime |
| `v3 /lan-networks`, `v1 /lan-profiles` | `networks.json`, `port-profiles.json` | VLANs, subnets, DHCP ranges |
| `v1 /gateways/<mac>/wan-status`, `/dhcp/user-list` | `gateway/ports.json`, `gateway/leases.json` | the gateway's ports and WAN, leases, reservations |
| `v1 /nat/port-forwardings`, `/vpn/wireguards`, `/upnp`; `v2 /vpn/client-to-site-vpn-servers`, `/vpn/site-to-site-vpns` | `forwards.json`, … | what the internet can reach |

- Every raw file is the answers' data re-encoded through `wire.go`, all pages joined: keys and settings nobody reads never get past `Fetch`. `_missing.txt` lists what was refused.
- `errorCode` ≠ 0 is a refusal (with HTTP 200). −44112 / −44113: the token ran out; asked for again once.
- Ports are `Port <n>`; the names TP-Link switches use in LLDP (`gigabitEthernet 1/0/<n>`) are aliases. LAGs are `LAG <n>`.
- `Protocol: "controller"` marks a neighbour from the tree; LLDP on the same port wins.
- Speeds: 1 = 10M, 2 = 100M, 3 = 1G, 4 = 2.5G, 5 = 10G, 6 = 5G, 7 = 25G, 8 = 100G (the device list's own table; other calls document fewer).
