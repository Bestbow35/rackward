# 0040 — Watching a router's VPN tunnels

Status: accepted (2026-11-26, owner asked for it during M13's live check). Beyond the plan; extends 0028.

## Context
Homelabs send traffic (often download tools) through a VPN on the router and rarely notice it dropping. The M13 live
check found the lab's OpenVPN tunnel read as a down WAN; once listed as a VPN nothing would say it failed. Rackward is
read-only, and the read-only login gives each interface's state and each device's traffic counters.

## Decision
- A new health kind, `vpn`: one item per VPN tunnel network that should be running. Existing health events,
  alert rules, grading and badges apply; no new event kind, no setting.
- **Down** (netifd interface not up and no up tunnel device) → degraded, from the collector.
- **Silent** (up, nothing coming back) → degraded, from `diff`, comparing counters with the last time bytes arrived:
  at least 4 min and 50 kB sent with none received; sticky until bytes arrive or the counters restart; the baseline
  restarts after 30 min of near silence. No probe is sent and nothing is asked of the internet.
- OpenWrt only for now.

## Consequences
- A dropped tunnel is seen within one cycle (5 min), a silent one within two.
- An idle tunnel with a dead far end stays `ok` until something tries to use it.
- Not seen: traffic leaving outside the tunnel (that is the router's firewall to prevent), and OPNsense / pfSense /
  UniFi tunnels.
