# 0028 — M13: OpenWrt, OPNsense and pfSense
Status: accepted
Date: 2026-11-25
Amends: 0012 and 0020 ("an OpenWrt port-forward collector is not planned"), 0016 (a sixth health kind), 0022
(M13's checklist: "LLDP feeding correlation", "WAN status + public IP")

## Context
M13 adds the routers small labs run: OpenWrt (often as a VM in front of a guest network, as in this lab),
OPNsense and pfSense. Done-when: the router, its VLANs and its forwards appear with zero manual input.

Found while designing:
- **OpenWrt's only API is ubus**, over rpcd's JSON-RPC at `/ubus` (what LuCI uses). Every call is a `POST`, reads
  included. rpcd logins carry ACLs (`/usr/share/rpcd/acl.d/*.json`): a login with only a `read` list can't change
  anything, enforced by rpcd. `uci get network` returns WireGuard private keys and PPPoE passwords with the rest.
- **OPNsense** has a real API (key + secret, basic auth) where every change is a POST; per-page privileges limit a
  user to the pages it may read. Port forwards got an API only in **26.1** (`firewall/d_nat`).
- **pfSense has no API of its own.** The REST API package (v2) adds one, with a `-get` privilege per endpoint.
  Its WireGuard endpoint lists configured peers only, without their state.
- **A router OS in a VM is both a guest and a router.** Correlation never merged a self-reported record with a
  guest (a physical device and a guest are vetoed), so the OpenWrt VM showed up twice.
- **None of the three report LLDP neighbours** in a way their read-only access can reach (OpenWrt's lldpd has no
  ubus interface; OPNsense's os-lldpd plugin no API).
- **The public IP**: a WAN's own address says whether it is public, private (double NAT) or CGNAT. Finding the
  address the internet sees behind double NAT would mean asking a service on the internet.

## Decision
- **One package, three sources** (`internal/collector/router`): `openwrt`, `opnsense`, `pfsense`, each a normal
  source (config or Sources page, fixtures + parser tests, form + step-by-step guide, setup guide §5a–§5c). Each
  reader parses into one vendor-neutral `info`; `build` makes the snapshot, so the three behave the same.
- **Read-only:**
  - OpenWrt: an **rpcd login with a read-only ACL** naming exactly the calls Rackward makes (setup guide §5a).
    `POST /ubus` is the one allow-listed write path; `owCalls` is the only list of ubus calls sent (with
    `session login`), anything else is refused before it's sent. A login whose ACL can write is logged once as a
    warning; `username: root` is a config warning. The session is reused until it expires (then one re-login).
  - OPNsense / pfSense: **GET only** (the shared client's default), with a user holding only the pages / `-get`
    privileges read. A 403 on a part is listed on the source with the privilege it needs; the rest is read.
  - Every answer is re-encoded through its wire type at fetch time, so secrets in configs are never kept.
- **The router is a device** (kind router) with its ports, bridges, VLAN interfaces and addresses. Its record is
  marked **`MayBeGuest`**: it may merge with the guest that shares its MAC (the veto skips it), and a guest of
  kind *other* takes kind router from it. A physical device is still never merged with a guest.
- **The ARP table feeds correlation** as observed `client:<mac>` records (like a controller's client list), named
  from DHCP leases / host hints. They merge into known devices and guests by MAC; unknown ones are clients, with
  M2's client churn rules (decision 0008). The router's own MACs are left out.
- **LLDP: not read from the router.** Its neighbours' LLDP tables already name it by chassis MAC, which the
  router's own record carries; the setup guide says to run `lldpd` (OpenWrt) or `os-lldpd` (OPNsense) for that.
- **WAN status = a health item** of a sixth kind, `gateway`, on the router, read every cycle (one call): OpenWrt
  up/down; OPNsense/pfSense from dpinger (online ok; loss/latency warning; down degraded). So a WAN down is
  `health_degraded` → one alert and one recovery, with M7's grading, suppression and badges. No new event kinds.
- **Public IP: classified, not looked up.** The API marks the WAN address `public`, `private` (double NAT) or
  `cgnat` (RFC 6598). Nothing on the internet is asked (principle: no calls out of the lab).
- **Networks, leases, forwards, VPN peers** travel as `Snapshot.Routers` (`model.RouterInfo`), carried like M11's
  routes: correlate sets the router's device, diff replaces an answering source's and keeps a failed one's, the
  `router` table (migration `00021`) holds one row per source, rewritten each cycle. **They raise no events** in
  M13 (a lease or a forward changing isn't something to be paged about; M17's exposure audit may add some).
- **`GET /api/routers[?device=]`** joins them with stored data: each lease and forward to the device that has its
  address/MAC, each forward to the checked service at its port; each network counts its leases and known hosts.
  The device page shows a **router card** (WAN with its address kind, networks and VLANs, forwards, leases, VPN
  peers, parts not read); the Health page shows gateways first.
- **OpenWrt specifics:** the WAN is a network in a masquerading zone (or named `wan*`); VLANs from 802.1q devices
  and DSA bridge VLANs; forwards are the firewall's DNAT redirects; DHCP pools from `dhcp` (start/limit), static
  hosts marked; WireGuard live state from `luci.wireguard` when luci-proto-wireguard is installed, else the
  configured peers (marked `state_unknown`, as pfSense's WireGuard peers always are: a limit of the source, not a
  part that failed, so it isn't listed as missing). An IPv6-only uplink that is down and has no address is neither a
  gateway nor a listed network (OpenWrt's default `wan6` on a line without IPv6 would read as an outage). Port kinds
  come from netifd's `devtype` (its `type` is "Network device" for nearly everything, tunnels included).
- **Checked without the lab** (2026-11-25): the three fixture sets served over HTTP by a fake rpcd / OPNsense /
  pfSense to a running Rackward (only GETs and allow-listed ubus calls arrived) → each router's device page shows
  its networks, VLANs, gateways, forwards (tied to the device they reach), leases and peers; pfSense's WAN gateway
  taken down → one `health_degraded` next cycle, restored → one `health_ok`.
- **The demo lab** gets a router source on its gateway (VLANs, a WAN on a documentation address, forwards, peers).

## Consequences
- **OPNsense and pfSense are not verified on real hardware** (the lab has neither): built from their API docs, on
  synthetic fixtures, marked so in the setup guide. OpenWrt is checked against the lab's OpenWrt VM. First owners:
  `rackward probe opnsense|pfsense -record <dir>` and the fixture scrubber (both have wire types).
- 0012's "no OpenWrt port-forward collector" no longer holds: OpenWrt's forwards are read. 0020's forward folding
  on the start page and Media suggestions stays a heuristic over answers; using the router's real forwards there
  is left for later.
- Leases and forwards aren't history: only the current set is kept.
