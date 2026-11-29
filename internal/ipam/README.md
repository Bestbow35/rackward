# internal/ipam — M16 (decision 0031)
`Build(state, now) *Report`: the IP addresses page, computed from a stored `diff.State`. Pure: no I/O, no clock
of its own, nothing stored. Served by `GET /api/ipam`.

- **Subnets**: routers' networks (UniFi, OpenWrt, OPNsense, pfSense), DHCP servers' pools, and every countable
  interface address with a prefix (`model.CountableIP`: no container / VM plumbing, loopback, link-local). Named by a
  LAN over a VPN over a WAN; other names land in `Also`.
- **Addresses**: device addresses + management IPs + leases, each in its most specific subnet, with its use:
  `gateway | reserved | dynamic | pool | static`, its devices (a lease's device by MAC when no device carries it),
  sources, last seen, `Active` (a present device that isn't down, or a current lease), `Conflict` (open in
  `State.Conflicts`).
- **Free**: IPv4 subnets up to `MaxFreeScan` (a /16); a range never includes an address a known device (present or
  not) or a current lease holds; split at DHCP pool boundaries; `NextFree` = first free outside the pools. WAN
  subnets aren't scanned (`Self` = the router's address).
- **VLANs / Switches**: the VLAN matrix (non-guest devices' physical + bond ports with VLAN data, with their cable's
  far end) and each VLAN's name, subnets, port count and devices.
- IP conflicts themselves are found by `internal/diff` (events); this package only shows the open ones.
