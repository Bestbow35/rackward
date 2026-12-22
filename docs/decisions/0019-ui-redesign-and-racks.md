# 0019 — UI redesign (app shell) and the rack view
Status: accepted
Date: 2026-11-22
Amends: plan §11 (screens): adds a Racks screen and a shared sidebar; not part of any milestone
Amended by: 0111 (racks open in View; shelves, the rear side and undo; patching into a port with a discovered link), 0112 (the map's look, layout and toolbar)

## Context
After M9 the owner asked for the whole UI to look nicer and be easier to use, and for a rack view where
hardware can be mounted in racks whose height (in rack units, U) the user picks. The plan has no rack screen.
The UI had two different headers (the map's own toolbar, which wrapped onto two rows, and `PageBar` on every
other page), no dark-mode switch and flat controls.

## Decision

### App shell
- One `Shell` (`web/src/Shell.tsx`) wraps every page: a sidebar grouped into Network (Map, Racks, Models),
  Monitoring (Services, Health, Alerts, Media) and Setup (Sources), the live-update state, an Auto/Light/Dark
  theme switch (`html[data-theme]`, saved in `localStorage`) and log out. It collapses to an icon rail on
  desktop and becomes a drawer below 860 px.
- Pages still open their own SSE stream; `PageBar` now only reports that stream's state to the sidebar, so
  the shell never opens a second stream.
- The map's actions moved into a floating toolbar over the map (stats left; Scan now, an Add menu for a device
  or a cable, port labels, legend and re-arrange right). The device page's faceplate spans the full width.
- `styles.css` is rebuilt on design tokens (light + dark). Icons are inline SVG in `Icons.tsx`: no new dependency.

### Racks
- Racks are **drawn by the user**, never discovered, and say nothing about cabling: they don't touch
  correlation, the diff or events. Discovery never reads or writes them.
- Store: `rack(id, name UNIQUE, units 1–60, width 19|10)`: a standard rack or a **10″ mini rack** (DeskPi RackMate,
  GeeekPi, Project Mini Rack). `rack_item(rack_id, kind, device_id UNIQUE NULL, label, model, preset, ports,
  position, height)`. `position` is the lowest unit, **U1 = the bottom**.
- `kind` is the **hardware type** (`server`, `storage`, `switch`, `router`, `patch`, `ups`, `battery` (UPS expansion
  battery), `pdu`, `kvm`, `console`, `shelf`, `cable`, `blank`, `fan`, `computer`, `other`). **Any** item may link to
  one inventory device (at most once across racks): a server, but also a UPS's network card or a server's iDRAC
  found as a client, or nothing at all for gear that is offline or not on the network. `model` is free text;
  `ports` the port/outlet/keystone count to draw (a 24- or 48-port patch panel); `preset` the UI's look.
- Migration `00012` made the tables; `00013` (same decision, second pass after the owner tried it) adds `width`,
  `model`, `preset`, `ports`, drops 00012's `device` kind and turns those items into their device's type.
  It keeps every row.
- The store refuses overlaps, items past the top, a device linked twice and shrinking a rack below what is
  mounted (`ErrConflict` / `ErrInvalid` → 409 / 400), with a message naming what is in the way.
- API: `GET/POST /api/racks`, `PUT/DELETE /api/racks/{id}`, `POST /api/rack-items`, `PUT/DELETE /api/rack-items/{id}`
  (`PUT` replaces every field: move, also to another rack, resize, relabel, change the look or the link).
- `GET /api/faceplates` rows gain `height_u` (from the layout or the catalog), so the UI suggests a device's height.

### Hardware library and drawings (UI only)
- `web/src/hardware.ts` lists common homelab rack gear (about 150 entries): Dell PowerEdge R6xx/R7xx/FX2s, HPE
  DL20/360/380, Lenovo, Cisco UCS, Supermicro chassis, rackmount PC cases; Synology/QNAP/NetApp/PowerVault storage;
  UniFi, MikroTik, Cisco, Juniper, Netgear, TP-Link switches and gateways; patch panels (12–96 ports, keystone,
  fiber), brush and D-ring cable managers; APC/CyberPower/Eaton/Tripp Lite UPSes with their expansion batteries,
  PDUs; KVM switches, LCD console drawers, rack monitors; shelves, Pi mounts, fans, blanks; and 10″ mini-rack gear.
  Each entry has a height, a port count where it varies and a drawing hint. A device's reported vendor/model
  picks its entry when one matches (e.g. an R740xd2 → the R740xd2 front). These are generic product facts,
  not the owner's lab.
- `web/src/RackFace.tsx` draws each front from that hint: drive bays (3.5″ / 2.5″), blade sleds, ports, SFP
  cages, keystones, UPS screen and vents, outlets, KVM buttons… in the brand's colors. Drawings, not photos.
- **Live data:** a linked switch or router with a faceplate (M4) is drawn with **its own** port layout, each port
  colored by its live state (same rules as the device page); clicking a port opens it. A linked server shows its
  NICs live and its fastest link. Status LEDs follow the device. Refreshed after every scan.
- Ports are drawn like the real thing: RJ45 jacks with a metal shield, keyed opening, gold contacts and
  link/activity LEDs (odd rows up, even rows down); SFP cages with a module and pull tab when in use; numbered
  keystones on patch panels. A port with a cable shows the plug in the cable's color; a live port that is up
  shows a plug too.
- Rails are numbered both ways: from the bottom on the left, from the top on the right.
- *Superseded by the fifth pass below:* a first zoom resized the layout (60–300 %, Ctrl/⌘ + scroll), so ports
  changed size and moved; zoom is now a transform in Cabling mode.

### Cables in the rack (migrations `00014` + `00015`)
- **Discovered links** with at least one end mounted are drawn for free from the topology (LLDP / LACP / MAC
  table): between two mounted devices, in the same rack or across racks, or **out of the rack** when the other
  end isn't mounted (a client on a switch port). Nothing is stored.
- **Cables typed in**: `rack_cable(a_item, a_port, b_item NULL, b_port, exit, color, label, media, speed_mbps,
  link_id)`. A port is a live interface name or a drawn key (patch panel `"12"`, its **back** `"r12"`, switch `"p7"` /
  `"s2"`); one cable per port. The second end is a port in **any rack**, or nothing: the cable **leaves the rack**
  and `exit` says where to (a wall jack, a room). `media` (copper / fiber / dac) and `speed_mbps` describe it;
  empty/0 = guessed from the ports and the live link.
- **Routing a discovered link**: `link_id` ties cables to the link they carry (e.g. switch port 7 → patch panel
  front 7, then the panel's back 7 → out of the rack to "office jack 7"). A routed link is drawn as its cables,
  not as the discovered line; "back to discovered" deletes them. Cables never feed discovery or the map.
- **Bonds and missing ports:** an end of a discovered link that is a bond (`bond0`, `LAG1`) is drawn at one of the
  bond's member ports, assigned in port order (the first member link on the other side gets the first member),
  so every LAG member gets its own jack; which physical cable is in which member is a guess the user can correct
  by picking the port. An end with no port at all (a link added by hand to a device) is the device's network
  port, `"nic"`.
- A route is saved in one transaction (`POST /api/rack-routes`, all cables or none) and removed by its link
  (`DELETE /api/rack-routes/{link}`). A cable's ends can be replugged on the same item (`a_port` / `b_port` on PUT).
- Moving an item to another rack keeps its cables; deleting it removes them.
- API: `GET /api/racks` adds `cables`, `colors`, `media`; `POST /api/rack-cables`, `PUT|DELETE /api/rack-cables/{id}`.
- Drawing (`web/src/RackCables.tsx`): one SVG over all racks, measured from the drawn ports. In a rack, short
  runs sag and long runs go down the nearer cable channel; between racks side by side, up the channel and over
  the tops; between racks on different rows, through the gap between the rows; out of the rack, up the channel
  and out of the top with a count per side. **Color by speed & type** (default: color = link speed band, line =
  copper / fiber / DAC, dotted = behind the rack, faded = no link now, red dashed = link down) or **by the
  cable's own color**; a legend explains it.
- UI (as of the fifth pass): *Arrange hardware* can show cables read-only ("Show cables", "Discovered links");
  *Cabling* is where they're made: click a port, then the other end in any rack, or "it leaves the rack…"
  (front or back of patch panels, a color for new cables); click a cable to edit it (color, type, speed,
  label, both ends, destination) and a discovered one to route it.

### Cabling mode, the map, and fixes (fifth pass)
- **Racks have two modes.** *Arrange hardware* is the page as before (drag, click to edit; cables can be shown,
  read-only). *Cabling* locks the hardware and puts the racks on a pan/zoom canvas: the wheel zooms around the
  cursor (25–400 %), dragging anywhere pans (a press that moves less than 5 px is still a click), +/−/0 keys,
  Fit. The zoom is a CSS transform on a layout that never changes, so ports keep their size and place; the
  cable overlay measures in the canvas's own coordinates (from its own parent, not a parent's ref, which
  isn't attached yet when the overlay measures) and needs no re-measuring on zoom. Click a port to pick up a
  cable and the other end to plug it; cables and routes are edited in a panel docked beside the racks, not a
  modal, and the cable being edited is highlighted. This replaces the earlier zoom (it resized the ports).
- **Port placement fix:** each jack carries its own grid cell. Before, the cell was set on a `display:
  contents` wrapper, which browsers ignore, so ports were auto-placed: cluster gaps swallowed a port (overlaps
  on the CRS317, port 9 on a 24-port switch) and odd-top layouts were numbered row by row.
- **Cable routes** follow a rack's cable management: short hops hang between the ports; longer runs leave
  along the item's edge, go down the nearer side channel (one lane per cable) and come back in, with rounded
  corners; cables leaving the rack end above the cabinet with a count per side.
- **Every linked device has a network jack** (`nic`) where a cable whose port isn't known plugs in (a UPS's
  network card). For servers this was later narrowed (see *Port numbers* below): servers get a separate
  management port, and `nic` only when a cable uses it.
- **Map:** infrastructure drawn as cards with a color per kind, status, cables, top speed, guests and health;
  clients as compact pills that can be hidden. Links colored and sized by speed (the rack's bands), line style
  by evidence. Search flies to a device. The change feed starts as one line. The side panel shows the
  device's live front panel (its faceplate when its slots match the ports, plus ports it has no slot for; else
  its physical ports), with a detail card per port, then facts and connections as cards.
- The map's suggestion card (an unmanaged switch) sits in the same overlay stack as the toolbar, under it,
  so a taller or wrapped toolbar never covers it.
- **Unknown ports:** `/api/topology` sent `"?"` as the label of an end whose port isn't known; it now sends
  `""` and the UI says "port not reported" (or shows nothing on the map).
- **Alerts page crash:** with no notification target, `TargetList` returned nil, sent as `"targets": null`,
  and the page read its length and blanked the whole app. It returns `[]` now, the API guards it, the client
  normalizes the lists, and every page is wrapped in an error boundary.

### Management controllers (migration `00016`)
- A server's iLO / iDRAC / IPMI shows up as its own device (usually an unnamed client seen in a switch's MAC table),
  so its cable couldn't be drawn to the server. `device_bmc` records, by the user only, that a device is a
  machine's management controller; the machine is a device or a rack item that isn't one (a server that is off
  while its controller stays on the network). One per host; a linked rack item is stored as its device. Discovery
  never writes it and never guesses it: the UI only ranks the choices (same vendor family, names like idrac/ilo).
- Everywhere: the map draws a controller as "iDRAC · server" with a dotted tie to its server and the server's card
  shows the controller's status; the side panel and device page show it (with a link to its web page) and set it.
  In the racks every server-type item has a management port (`bmc`, labelled iDRAC / iLO / IPMI by brand, lit
  when the controller is up); links to the controller are drawn to it, routes can end there, and a cable's far
  end can be moved to any item's port or out of the rack (`PUT /api/rack-cables/{id}` with `b_item` / `leaves`).
  A cable routed out of the rack to a device that later turns out to be a server's controller gets a one-click
  suggestion to plug it into that server.

### Port numbers and hand-built routes
- Every drawn port has its number or name printed by it (above, below on a bottom row), as on the hardware: the
  faceplate's labels on linked gear, 1…N (SFPs after the copper ports) on library gear, keystone numbers on patch
  panels, short NIC names on servers ("eno5" → "5"), the controller's name on a management port, PDU outlets.
  Jacks keep a jack's proportions instead of stretching to fill the width. The decorative console jack next to a
  switch's status lights is gone: it wasn't a port.
- A server's generic "network port" (`nic`, for a cable whose port isn't known) is drawn only when a cable uses
  it, and never lit: a server has real NICs and a separate management port, so an always-lit extra jack read as a
  management port that wasn't one. Other linked gear (a UPS's network card) keeps it, lit when the device is up.
- **New cable route** (cabling mode): lay a whole run by hand — a start port, any number of patch panels (in the
  front and out the back, or the other way), and an end port or "out of the rack" — with color, type, speed and
  label, each port chosen from a list or by clicking it in the rack. Saved as its cables in one transaction
  (`POST /api/rack-routes`, no `link_id`); for cables plugged in with no link yet, which discovery can't see.

### Media board
- The Media page's pipeline (0012) is redrawn: headline figures (requests in flight, stuck, apps answering,
  playing now), each stage a numbered node on a pipe that moves while requests are in flight and turns red
  where a stage is down, and each app a card in its brand's color with a live status light, figures as tiles,
  disks by folder, links to other apps as chips and issues that unfold (long lists scroll). Same data, no
  API change. Animations stop under "reduce motion".

## Consequences
- One more screen to keep working; it is read/write only for data the user typed (like the map layout).
- Rack contents aren't in `faceplate.yaml` exports or backups other than the database itself.
- No front/rear depth, half-U or half-width items: an item fills whole units across the rack's width.
- Rack drawings are approximations; a model missing from the library uses its type's default look.
- UPS battery charge/load isn't read: a networked UPS only gets a status light until a UPS collector exists.
- Cables can't end on ports that aren't drawn (rear NICs of unlinked servers, PDU outlets). The back of a
  patch panel isn't drawn: its runs start at the panel's top edge, dotted.
- Which member of a LAG a discovered cable is in is a guess in port order until the user picks the port.
