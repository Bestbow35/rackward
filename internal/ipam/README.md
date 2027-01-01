# internal/ipam — M16 (decisions 0031, 0199, 0200, 0206, 0208)
`Build(state, records, names, now) *Report`: the IP addresses page, computed from a stored `diff.State` and what people wrote
down (`store.IPRecord`, and subnet names by CIDR). Pure: no I/O, no clock of its own, nothing stored. Served by `GET /api/ipam`.

- **Subnets**: routers' networks (UniFi, OpenWrt, OPNsense, pfSense), DHCP servers' pools, and every countable
  interface address with a prefix (`model.CountableIP`: no container / VM plumbing, loopback, link-local). Named by a
  LAN over a VPN over a WAN; other names land in `Also`.
- **Addresses**: device addresses + management IPs + leases, each in its most specific subnet, with its use:
  `gateway | reserved | dynamic | pool | static | planned`, its devices (a lease's device by MAC when no device carries it),
  sources, last seen, `Active` (a present device that isn't down, or a current lease), `Conflict` (open in
  `State.Conflicts`).
- **Subnet names**: a name given by hand wins (`Named`), what the sources call it is then `Reported`. A VLAN keeps its router's name.
- **Records**: `IP.Record` is laid next to what was found and never changes it. A recorded address is listed even when nothing
  is on it, also outside every subnet; an `in_use` one then counts as used, a `planned` one in `Subnet.Planned`. `Seen` =
  a device that answers or a lease that was handed out (a reservation alone isn't), `Match` = `expected | different` against
  the recorded device or MAC. `Report.Trim` leaves the name and the status: what programs get.
- **Checks**: `Record.Check` is where a record and the network disagree, one reason per address: `different | planned | moved | deleted |
  unseen` (`UnseenAfter`, 30 days). Not on an address with an open conflict, and never about a record without a device or MAC.
  `moved` needs the log to have seen it (`store.IPRecord.LeftAt`): that a device doesn't report an address proves nothing.
- **Free**: IPv4 subnets up to `MaxFreeScan` (a /16); a range never includes an address a known device (present or
  not), a current lease or a record holds; split at DHCP pool boundaries; `NextFree` = first free outside the pools. WAN
  subnets aren't scanned (`Self` = the router's address).
- **VLANs / Switches**: the VLAN matrix (non-guest devices' physical + bond ports with VLAN data, with their cable's
  far end) and each VLAN's name, subnets, port count and devices.
- IP conflicts themselves are found by `internal/diff` (events); this package only shows the open ones.
