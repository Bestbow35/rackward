# 0022 — v2 roadmap: from "map of the lab" to "where the lab is managed"
Status: accepted
Date: 2026-11-23
Amends: plan §1 (principle 2, see 0023), §12 (milestones M10–M26 added)

## Context
v1 (M0–M9) plus the after-v1 work (racks, media, logs) covers discovery, the map, faceplates, racks,
service checks, alerts with root cause, health and logs. A brainstorm with the owner (2026-11-23) found
three gaps that keep it from being the one tool a homelabber opens every day:
1. **Coverage**: most labs run gear Rackward can't read yet (Unraid, Synology, OPNsense/pfSense, Docker…).
2. **The logical layer**: domains, reverse proxies, certificates, IPs, VLANs and DNS aren't shown.
3. **Power, protection and sharing**: no power or UPS view, no exposure, backup or update checks, and no
   way to show the lab off.

Owner's answers:
- **Target user: anyone with a homelab, whatever the size.** A mini PC + NAS must get value on day one;
  racks and floor plans stay optional and never block the small-lab path.
- **Actions: build them all, the user chooses.** Off by default, see 0023.
- **Showcase: yes.** Image export + scrubbing + an optional public read-only link, all served by the
  user's own Rackward. A hosted community gallery is out of scope (it needs a server we would run).
- **Version tracking: yes, two kinds** (M19). Every device's and app's version over time, and Rackward's
  own: shown in the app, real releases with a changelog, an opt-in update notice, safe upgrades with
  rollback. One-click upgrade is an opt-in action (0023).
- **AI assistant / MCP server: dropped.** The owner isn't sure about it; not planned. Can be reopened
  by a new decision.

## Decision
Milestones M10–M26, built one at a time in this order:

| Phase | Milestones | Why this order |
|---|---|---|
| **Quick wins** (data already there) | M10 start page · M11 domains + certificates | Cheap, and they make Rackward the tab people keep open |
| **A: Coverage**, small labs first | M12 Unraid, Synology · M13 OPNsense/pfSense, OpenWrt · M14 Docker, Portainer · M15 DNS/DHCP | Decides who can use it at all |
| **B: Logical layer** | M16 IPAM + VLAN matrix | Needs M13 + M15 data |
| **C: Protect** | M17 exposure · M18 backups · M19 updates + versions · M20 config backups | Trust: what's open, what's not backed up, what's outdated |
| **D: Physical + docs** | M21 power + UPS · M22 notes, runbooks, blast radius, DR doc · M23 floor plan + Wi-Fi heatmap · M24 labels + assets | What no other homelab tool does |
| **E: Share + act** | M25 showcase · M26 opt-in actions | Showcase needs a lab worth showing; actions need 0023's safeguards |
| **Later** (unordered, no milestone yet) | lab score · `/metrics` exporter · Home Assistant integration · plugin SDK · Omada, ESXi, k3s, Tailscale/Headscale, Redfish beyond power | Pick when M10–M26 are done |

Rules that carry over unchanged: automatic discovery, one config entry per source, read-only credentials
for every *collector*, collectors never write the store, manual data never overwritten, timeouts on every
call, fixtures + parser test per collector, no real lab data in `testdata/`.

Principle 6 ("not a metrics database") still holds: power, temperatures and certificates keep current
state plus hourly rollups like checks (M5), not raw time series.

## Consequences
- Each milestone that deviates from this plan gets its own decision record, as before.
- `docs/setup-guide.md` gains a section per new source, with its "verified" row, in the same change.
- Sources the lab doesn't have (Unraid, Synology, pfSense, Portainer…) can't be verified live; they
  ship on synthetic fixtures from vendor docs and are marked *not verified on the lab* in the tracker,
  like RouterOS today. A milestone's Done-when says which parts need real hardware.
- The demo lab (`internal/demo`) grows with each milestone so every new page has screenshot data.
