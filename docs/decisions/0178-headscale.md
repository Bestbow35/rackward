# 0178 — Private networks: Headscale

Status: accepted
Date: 2026-12-28
Amends: 0032 (Exposure)

## Context
A third of the people asked in the r/selfhosted survey reach their lab over Tailscale, NetBird or Headscale. Rackward showed nothing of it: not who is in that network, not that one approved route opens the
whole home network to all of them, and not that a server at a remote place drops out the day its key ends.

## Decision
- **Headscale first**: it can be tried for real without an account. `model.PrivateNet` is meant for Tailscale and NetBird too.
- **Its machines are not devices.** They come without a MAC or a local address, only a host name, and names never merge devices. As devices of their own they would double half the inventory; joined by name, a
  laptop would split in two each time it leaves the house. So the list stays the server's, and `diff` notes which known device each machine is: by an address there that the device reports itself, or by
  host name when exactly one machine and one device have it. A device that is away counts. This only links pages and puts a tag on the map.
- **Approved routes and exit nodes are on Exposure in a part of their own.** The internet can't reach them, so they aren't counted or graded with the rest. A new one is `exposure_new`: "Open to your private network".
- **Keys are health items** of the server (`vpn_key`), with the certificates' thresholds (`health.cert_warn`, `health.cert_degraded`). Also Rackward's own API key, which stops the source when it ends.
- **The API key can't be read-only.** Headscale has no such thing. The guide says so; only GET is sent, and the client refuses everything else.

## Consequences
- Migration 00085 (`private_net`).
- An IP seen elsewhere (a proxy's target `10.64.0.2`) isn't traced to the machine yet.
- Policies (who may reach what) aren't read: "open to your private network" means as far as the policy lets them.
