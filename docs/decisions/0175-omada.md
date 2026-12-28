# 0175 — TP-Link Omada

Status: accepted
Date: 2026-12-28
Amends: 0128 (devices removed from UniFi), 0031 (networks and VLANs), 0038 (Wi-Fi)

## Context
Omada is the network many homelabs have instead of UniFi. Until now Rackward had a Home widget for its controller, some device fronts, and SNMP for its switches. The Map knew nothing of its access points,
its Wi-Fi clients or its gateway. Controllers have an official Open API, whose clients can have the role Viewer.

## Decision
- **A collector of its own, `omada`**, one source per site, through the **Open API** only (`/openapi/v1` to `v3`) with a client in the mode Client Credentials. The web page's own API, which the Home widget
  uses with a user's password, isn't documented and stays out. GET only, but for the POST that asks for an access token. The token is kept for as long as the controller says (two hours) instead of
  signing in at every scan, and asked for again once when the controller drops it.
- **A refusal is HTTP 200 with an `errorCode`.** Devices and clients are needed; everything else that is refused is listed as missing and the rest is still read.
- **Answers are re-encoded through the wire types when they arrive:** the WireGuard list holds private keys, others portal and Wi-Fi settings. None of it is kept, not even in a recording.
- **Cables: LLDP first, then the controller.** A switch's own neighbour table counts as LLDP does everywhere. For what it doesn't name (the gateway and the access points have no table to read) the controller's
  topology names both ports; it counts like LLDP heard from one end (80), and its evidence says *controller*. What is below a device the controller doesn't manage isn't cabled to what is above it. A
  controller without that tree still names each device's uplink port in the device list.
- **An access point on another's Wi-Fi** is a client of that access point and has no cable, as with UniFi (0152).
- **VLANs on ports:** the port list says *all*, *none* or *chosen* networks, but not which were chosen. Those come from the port's profile; a port with a choice of its own shows only its untagged VLAN rather
  than a guess.
- **Without an Omada gateway,** the controller still has subnets and DHCP ranges for its networks, also on a new one. Nothing uses them, so only the names and VLANs are kept.
- **Mode Client, not API Key:** 6.4 also has keys, but the client works on older controllers too.
- **Removed in Omada = removed here,** by the same rule as UniFi's (0128).
- **A device that waits to be adopted** isn't the site's and is left out.

## Consequences
- Written from TP-Link's description of the API. See the setup guide's table for what was tried on a controller; **no real devices yet**. The owner's rule for gear nobody here has: ship it, say so, fix it
  from reports.
- Newer firmware isn't shown: the only call for it asks per device, and the documentation doesn't say whether that makes the controller ask TP-Link's servers.
- Not read: the controller's event log, the settings for the config history, the port of an OpenVPN or SSL VPN server (the list doesn't give it), when a lease ends.
- A stack is unverified: its members are read as the switches they are.
