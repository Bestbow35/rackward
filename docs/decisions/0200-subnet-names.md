# 0200 — Names for subnets

Status: proposed
Date: 2026-12-30
Amends: 0031 (the IP addresses page)

## Context
A subnet gets its name from a router's network or a DHCP pool. One that is known only from a device's own address has
none, and others have a name that says little, like "dhcp". From discussion 86.

## Decision
- **One table, `ip_subnet`** (migration `00094`): the network and its name. Only the API writes it; a scan never reads
  or changes it.
- **The name given by hand is used everywhere the subnet's name is**: the page, the CSV file, the API, MCP. What its
  sources call it stays in the answer (`reported`), is shown with the subnet's details, and still finds it.
- **It belongs to the network, like `10.0.20.0/24`, not to a source.** It stays when a router goes, and applies again
  when the subnet comes back. A subnet whose size changes is another one, without a name.
- **An empty name goes back to the reported one**, as with a device's (0142).
- **A VLAN keeps the name its router gives it.** One without a name takes its subnet's, so also one given here.
- **Programs may read it**, like every subnet's name before. The Showcase makes it up.

## Consequences
- Nothing changes on a router or DHCP server.
- Subnets nothing reports and ranges kept free aren't part of this: Rackward shows what is on the network, so typed-in
  ones are on hold (discussion 86).
