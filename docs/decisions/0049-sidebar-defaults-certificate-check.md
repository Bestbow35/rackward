# 0049 — Sidebar defaults, Account at the bottom, the certificate check, guest setup in the app
Status: accepted
Date: 2026-11-30
Amends: 0044 (default sidebar; Account was a tab), 0027 (source guides)

## Context
The owner's review of a fresh install (2026-11-30):
- The sidebar should start with the pages they pin on a new install, with Account fixed at the very bottom.
- When adding a source, nobody should have to know whether *Don't verify the TLS certificate* is needed.
- The steps that make every VM and container show up (above all the QEMU guest agent) weren't to be found in
  Sources: one optional line in the Proxmox guide.

## Decision
**Sidebar.** Default tabs: Home, Map, Racks, Services, Backups, Power, Updates, Alerts, Logs, Media, Sources.
Account is not a tab: it's the last link under the sidebar's buttons (with a password login), can't be moved or
unpinned, and a saved list that has it is read without it. Health leaves the default.

**Certificate check.** `POST /api/sources/certificate {url}` makes a TLS handshake (nothing is sent) and verifies
the certificate as a collector would. The form asks when the address has been typed or changed, and sets the box:

| What the address presents | The box |
|---|---|
| a certificate that verifies, or not https at all | off |
| self-signed, or from an authority this host doesn't know | **on**, with the warning that the server can't then be told from an impostor |
| a trusted certificate for another name, or outside its dates | off, with what to fix |
| nothing readable | left as it is |

A box clicked by hand is never changed; a saved source is checked only when its address changes; changing the
address clears a tick the check made. *Save* never turns verification off unseen: if the check ticks the box
while saving, the form stays and a second *Save* saves.

TLS verification stays on by default (CLAUDE.md): `config.yaml` is unchanged, collectors don't probe, and nothing
turns `insecure` on outside this form, where it is shown with its reason.

**Guides** may have further titled sections (`Guide.More`). Proxmox has *So every VM and container shows up fully*,
also in the setup guide §2.

**All source guides** were gone through (same day): each says which port Rackward needs and what the usual Test
errors mean (those any web address can have are added once, `addressTips`). A *Test* lists its warnings instead of
counting them, and counts routes, DNS records, leases, backup jobs and copies and power readings, so a source
without devices doesn't read as "nothing reported". The Docker guide's `ufw` step is replaced by a `DOCKER-USER`
rule: published ports bypass `ufw`.

## Consequences
- Steps for software the lab doesn't run (most routers, DNS servers, NAS and proxy kinds) come from the collector
  code, the setup guide and the vendors' documentation; the new ones haven't been followed on a real device.
- Ticking the box for a self-signed certificate is trust on first use without remembering the certificate: someone
  between Rackward and the server at that moment, or later, wouldn't be noticed. That was already so for anyone
  who ticked it by hand. Pinning the certificate's fingerprint would close it and could be added later.
- Installs that never changed their sidebar get the new default on upgrade.
- The guest agent commands for Fedora-likes, Alpine, Windows and OPNsense come from those projects' packaging, not
  from a lab test.
