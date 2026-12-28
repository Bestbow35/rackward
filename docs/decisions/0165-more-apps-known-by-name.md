# 0165: 74 more apps known by name

**Status:** accepted, 2026-12-27 (owner)

## Context
Home names a found web page by what the page says (0024). The research in the expansion plan listed 86 apps that many homelabs run, among them the most installed Proxmox community scripts.
Seven were known already (0155).

## Decision
- **74 more apps**, each with its name, group and, where there is one, its icon.
- **What an app is told by comes from its own source,** and for 29 of them also from a public instance. Never from memory, and never from a port alone (0011, 0024).
- **What the server sends counts, not what the browser shows.** Rackward runs no scripts, so an app whose title is written by a script is told by a line only its page has: NPMplus, NocoDB, SFTPGo,
  Teleport, ioBroker, Stalwart, DiscoPanel, ComfyUI. So is PeerTube, whose title is the name its owner gave it, and Odoo.
- **An everyday word is never looked for in a title:** Sure and TREK are told by an exact line of their page.
- **Paperless-AI comes before Paperless-ngx,** because its title has that word too.
- **Their default ports are tried on guests too** (23 more, 107 in all), so an app in a container of its own is found without a hint.
- **Icons:** only from dashboard-icons (Apache-2.0) at the commit in use. Proxmox's two other products show the Proxmox logo. Eight apps have none there and show their page's own icon:
  Bambuddy, DiscoPanel, Grimmory, Network Optimizer, Nginx UI, PegaProx, PVE-UPS and TREK.

## Left out
- **AgentDVR, iVentoy, ZimaOS:** closed source, and their packages don't show the page's title. They can be added once someone runs one.
- **RustDesk:** the free server has no web page, and the paid one's isn't public.
- **UniFi OS Server** has no entry of its own. Its port (11443) is tried now; that its page is recognised as UniFi, like a console's, hasn't been seen.

## Consequences
- No migration and no new dependency.
- Looking for services takes a little longer: 107 ports per guest instead of 84.
- HAProxy is recognised by its statistics page only when that is at the root of a port. Otherwise by the guest's name.
- An owner who renames an app in its settings (GLPI, Snipe-IT, Rocket.Chat, Metabase, FreePBX and others allow it) hides it from this. Its guest's name still helps.
