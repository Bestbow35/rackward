# 0031 — M16: IP addresses, IP conflicts and the VLAN matrix
Status: accepted
Date: 2026-11-25
Amends: 0008 (two new event kinds, a first cycle can carry them), 0013 (two notice kinds), 0028 (UniFi reports a
`RouterInfo`); continues past M13–M15 while their live checks wait (owner's call: "keep building, we can test later")

## Context
M16: subnets from routers, DHCP and interfaces; per IP: device, source, static / reserved / dynamic, last seen; a
free-IP finder; duplicate-IP and outside-any-subnet warnings (`ip_conflict`); the VLAN matrix: switch ports × VLANs
(tagged / untagged / PVID), VLAN names, per-VLAN devices. Done-when: every lab subnet is listed with correct use; two
devices on one IP raise `ip_conflict`.

Found while designing (live lab, 2026-11-25):
- **The lab's router is the UniFi gateway**, and nothing read its networks: OpenWrt is a VM behind it, and no
  DNS / DHCP server of M15 is in the lab. A View Only account can read `rest/networkconf` (subnets, VLAN IDs,
  DHCP ranges, VPN and WAN networks), `rest/portconf`, `rest/user` and `rest/portforward`.
- **UniFi ports carry their VLAN settings** in `stat/device` (`native_networkconf_id`, `tagged_vlan_mgmt`,
  `excluded_networkconf_ids`; older networks `forward` + `tagged_networkconf_ids`), as IDs of those networks.
- **UniFi has no lease end times.** `stat/sta`'s `dhcpend_time` is there for clients that got their address by
  DHCP through the gateway, but its value is a duration (0 … 2·10⁷), not a time. Many clients have neither it nor
  a fixed IP (cameras on DHCP, statically set servers): "static or dynamic" can't be told for them.
- **SwitchOS's VLAN settings are in `fwd.b`** (per port: mode, receive filter, default VLAN ID). The lab's
  `vlan.b` is empty and every port is in mode *optional*: each port passes every tag. The model had native +
  tagged VLANs only; "passes everything" couldn't be said.
- **Every Docker host has 172.17.0.1** (docker0), every libvirt host 192.168.122.1, every LXD host 10.x on lxdbr0:
  a naive "same address on two devices" would page on each pair of them.
- **A stopped VM keeps its configured address** (Proxmox reports `ip=` from the config); a gone client keeps its
  last address in the store. Neither is on the network.

## Decision
- **UniFi reports a `RouterInfo`** (kind `unifi`) on its gateway, from the four `rest/*` reads (all optional;
  an older recording or a refused call reads as before): LAN networks with VLAN (the default network = VLAN 1),
  gateway address and DHCP range; VPN networks with a subnet; the WAN from the gateway's `wan1`/`wan2` (address,
  mask, interface, up; a WAN configured with nothing plugged in is left out, like OpenWrt's idle `wan6`); leases:
  a fixed IP = a reservation (also offline clients', from `rest/user`), `dhcpend_time` present = a lease without
  an end time; port forwards. It shows on the gateway's router card like OpenWrt's (M13). No new store table.
- **UniFi port VLANs**: the port's own settings, else its profile's: native = the network named (or the default
  one); `auto` / `forward: all` tags every other VLAN network, `block_all` / `forward: native` none, `custom` all but
  the excluded, `customize` the listed; `disabled` and a gateway's WAN port carry none. APs aren't read.
- **`Interface.VLANAll`** (migration `00024`, `interface.vlan_all`): the port passes every tag, not only its tagged
  list. SwitchOS: untagged = the default VLAN ID, tagged = `vlan.b` entries the port is a member of (`vid`, `mbr`:
  MikroTik's documented format, unverified with entries), `VLANAll` in modes disabled / optional; receive *only
  tagged* = no untagged VLAN, *only untagged* = nothing tagged. RouterOS: `/interface/bridge` (vlan-filtering),
  `/interface/bridge/port` (PVID, frame types), `/interface/bridge/vlan` (`current-tagged`, else `tagged`); a bond's
  VLANs on its members too; a bridge without filtering passes everything (synthetic fixtures). SNMP Q-BRIDGE as in
  M8. Untagged egress on other VLANs than the PVID (hybrid ports) isn't modelled.
- **Container / VM plumbing isn't the network** (`model.InternalInterface`, `model.CountableIP`): addresses on
  `docker*`, Docker's `br-<12 hex>`, `veth*`, `virbr*`, `lxcbr*`, `lxdbr*`, `incusbr*`, `podman*`, CNI / Flannel /
  Calico / Cilium / Weave / `kube-*`, Proxmox's `fw*` and `vnet*`, loopback, link-local and multicast are neither
  subnets nor conflicts. By interface name, never by address range (172.17.0.0/16 is a real LAN in some labs).
- **IP conflicts are found in diff** (`conflicts.go`), each cycle, over the next state: a countable address (or
  management IP) that two or more devices **seen this cycle and not reported down** carry. A new one is
  `ip_conflict` at once (two reports of one address are positive evidence, like `link_moved`); one gone for
  `gone_after_cycles` cycles in a row is `ip_conflict_cleared`; a cycle in which a source of one of its devices
  failed doesn't count. Subject `ip:<address>`. Open ones are kept in `ip_conflict` (migration `00024`, rewritten
  whole by `SaveCycle`). A conflict already there on the very first cycle is reported with the baseline (it's a
  problem, not inventory). Both kinds are **notices** (`AlertNoticeKinds`): one message when it starts, one when
  it's cleared, with an *IP conflicts* preset on by default. They aren't graph problems: a shared address doesn't
  make anything "down" for root-cause grouping.
- **The report is computed, not stored** (`internal/ipam`, pure, `GET /api/ipam`): subnets from routers' networks
  (named by a LAN over a VPN over a WAN: OpenWrt's WAN is the UniFi LAN it sits in, listed under "also called"),
  DHCP servers' pools, and every countable interface address with a prefix (/8–/30, IPv6 /48–/64). Each address
  (device-reported, management IP, lease) lands in its most specific subnet with its use: **gateway** (the router's
  own), **reserved** (a static lease), **dynamic** (a current lease), **pool** (inside a DHCP pool, no lease seen:
  most likely DHCP), **static** (outside every pool, no lease). "In pool" is a use of its own because of UniFi's
  missing lease data: calling it dynamic or static would be a guess. A gone device's address stays listed (greyed,
  last seen) and is never offered as free. Free ranges for IPv4 subnets up to a /16, split at pool boundaries, plus
  the next free address outside the pools; WAN subnets are the ISP's (only the router's address). Addresses no
  subnet holds are "outside every known subnet".
- **The VLAN matrix**: every non-guest device's physical ports and bonds with VLAN data, × every VLAN seen (named
  from routers' networks), each port with the device at the other end of its cable. A VLAN's devices: an address in
  its subnet, an address or VLAN interface tagged with it, or a guest NIC tagged with it.
- **UI**: Network → **IP addresses** (`#/ipam`, `#/ipam/vlans`): conflicts first, subnets with usage, uses, next free
  (copy) and a detail per subnet (addresses, free ranges, pools, sources); VLANs and the matrix. It says what's
  missing: no router / DHCP source (subnets from addresses only), no switch reporting port VLANs. The port panel
  shows "passes every tag".
- **The demo lab**: tv-lounge takes printer-01's address for 45 s each period → `ip_conflict`, then cleared.

## Consequences
- UniFi's `stat/sta` and `stat/device` fixtures were re-scrubbed with the new fields (port VLAN settings, `wan1`,
  client network / fixed IP / `dhcpend_time`) and the four `rest/*` files; the scrubber's allow-list gained generic
  words that network and client names collided with.
- The UniFi gateway now has a router card: networks, leases, reservations, forwards (no WAN gateway health: UniFi
  isn't read for it).
- RouterOS bridge VLANs and SwitchOS VLAN tables with entries are unverified (no device in the lab has them).
- A device whose address is configured but not live (a VM that's off) is never part of a conflict, so a clash is
  only raised once both are actually up.
