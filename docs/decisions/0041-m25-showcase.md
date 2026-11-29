# 0041 — M25 showcase: server-side scrubbed images and frozen share links
Status: accepted
Date: 2026-11-27
Amends: decision 0022 ("Showcase: yes"), M25

## Context
M25 lets an owner show the lab off: an image of the map, a rack or a stats card, scrubbed by default, and an
optional public read-only link served by their own Rackward. The Done-when is strict: an export of the lab must
contain no real IP, MAC, name or domain, checked with the fixture leak checker (`internal/scrub.Leaks`), and a
share link must work logged-out and stop working when revoked.

Drawing in the browser (React Flow → `html-to-image`) would need a dependency, and the scrubbing would have
to be done by the same code that draws: every new label on the map would be a new chance to leak. The fixture
scrubber (`internal/scrub`) is dev tooling that is never imported by the app, and it scrubs wire files, not
pictures.

## Decision
- **The server draws, from an allow-list.** `internal/showcase` renders SVG from its own small input types
  (devices with a kind, model, status and position; links; rack items; counts). Only the fields those types
  carry can ever reach an image: no device IDs (they can hold MACs or serials), no port labels, no notes.
- **Scrubbing is on by default** and replaces rather than blanks: devices become `switch-01`, `server-02`… by
  kind (or no name at all), racks `Rack 1`, unlinked rack items their kind, addresses (only if asked for)
  fake `10.x.y.z` with the real /24 grouping kept. Models and vendors stay (they identify a product, not a lab)
  and can be turned off.
- **A guard after drawing.** In scrub mode every image is searched for every identifier the store holds (device
  names and hostnames, IPs, MACs, serials incl. assets', rack names and labels, domains from routes, DNS records,
  certificates and FQDN hostnames, plus each domain's registrable suffix), case-insensitively and in hex, and
  for any MAC-shaped string or IPv4 address that isn't one of the fakes. A hit refuses the export (422) or the
  share. The guard lives in the app (`showcase.Guard`); the test uses `internal/scrub.Leaks` independently.
  Names that are product words (a UniFi device named after its model) or already generic (`server-01`) are not
  identifiers and are skipped, as `scrub.Map.Allow` does for fixtures.
- **PNG is drawn in the browser** from the server's SVG (canvas, 2×), so the bytes are the same picture the
  guard checked; no image library in Go.
- **Share links are frozen snapshots.** `POST /api/shares` renders the chosen images once, scrubbed (unscrubbed
  shares are refused), and stores them in `share` with a 256-bit random token. `GET /share/{token}` serves a
  static HTML page of those SVGs: no login, no cookie, no script, its own CSP (`default-src 'none'`), `noindex`,
  `no-store`. Nothing on it can reach `/api`. *Refresh* redraws the same choice under the same token; *Revoke*
  deletes the row, so the link is a 404 at once. Optional expiry (1, 7 or 30 days). Views are counted.
- **Off by default.** The `showcase.sharing` setting is off on every install and in the demo; while it is off
  no link can be made and every existing one answers 404 (turning it on again brings them back). The token is
  stored as is, so the owner can copy the link again: what it opens is already scrubbed.
- Not in scope: a hosted gallery (0022), exporting floor plans (they show the house), live share pages.

## Consequences
- A new image kind means a new input type in `internal/showcase`, and the guard test covers it automatically.
- A user who turns scrubbing off gets real names in the download (with a warning); such an image can't be shared.
- A lab whose device is named like a product word ("nas") keeps the fake `nas-01`: not a leak, by the rule above.
