# 0132 — The showcase shows the real tabs
Status: accepted
Date: 2026-12-25
Amends: 0041 (server-side drawings; the share links' rules stay)

## Context
The showcase drew its own map, rack and card as SVG. It fell behind everything the pages learnt since (faceplates, cable routes,
the media diagram, Home), covered three things out of fifteen, and its guard refused pictures for a name that looked like a word.
The owner wants to show what the tabs actually look like, only without their names and IP addresses.

## Decision
- **The picture is the page.** The Showcase page opens Rackward itself in a frame (`/showcase-view`, same origin) and takes the picture from it.
  There is no second drawing to keep in step.
- **Replaced on the server, before the browser gets it.** The frame reads only `/api/showcase/data/…`: the real route's answer with every text
  replaced. No component has to know about it, so none can forget. `web/src/showing.ts` closes the frame: no writes, no live stream, no new
  windows, no links out, and no settings kept.
- **Closed by default.** Only listed routes answer (no logs, notes, configs, recovery plan or floor plans), and every text field has a rule in
  `internal/showcase/rules.go`. A field without one is left out and a test names it, so a new field can't leak, only be missing.
- **Two more looks.** After the rules every text is searched for every name, address, MAC, serial and domain Rackward knows, and masked (•••) if one is left. Before a
  download or a link, the picture's visible text is searched again on the server, which refuses it and says why.
- **Made-up names hold everywhere** (`switch-02`, `Rack 1`, `Movie 3`) until Rackward restarts, so the map, the racks and the alerts agree.
  What identifies nobody stays: apps (Radarr), makers and models, and names made of ordinary words ("SSD_FAST"). Racks are always numbered.
- **Addresses are left out unless asked for**, and then made up with the networks kept apart. The IP addresses and Exposure tabs always show made-up ones.
- **The browser takes the picture**: the frame's elements and styles in an SVG `foreignObject`, painted on a canvas. No headless browser on the
  server, no library.
- **Links hold PNGs** (`share_image`), taken by the owner's browser. The server checks their text, keeps only the chunks that draw them, and serves them as
  before (0041: off by default, frozen, revocable, no script). *Take again* needs the owner's browser, so nothing refreshes by itself.
- **Real names** are possible for the owner's own download, marked as such, never remembered and never on a link.

## Consequences
- A new page or field shows up in the showcase as soon as it has rules. Until then it is blank there.
- The server can't see pixels: it trusts the text that the owner's own browser reports with a picture. Someone who is signed in could upload another picture; that is theirs to do.
- Icons Rackward read from the lab's own sites, uploaded wallpapers, embedded pages and camera pictures aren't shown.
- A blur behind panels is left out, because browsers paint it in the wrong place inside an SVG. Firefox doesn't paint checkboxes and list arrows there either, so they are drawn.
- Links made earlier keep their drawings until they are taken again.
