# web — React + TypeScript + Vite (M3, M4; redesign + racks: decision 0019)
Built to `web/dist/` (`make web` = `npm ci && npm run build`) and embedded into the binary with
`go:embed`. Versions are pinned exactly in `package.json` (policy in
`docs/dependencies.md`). Decision 0009 explains the choices.

- `src/api.ts`: types mirroring `internal/api` DTOs, plus fetch helpers (same-origin cookie, JSON).
- `src/Topology.tsx`: the map (`@xyflow/react` 12). Refetches `/api/topology` on every SSE message.
  Positions are saved with `PUT /api/layout`; new devices are auto-placed (`layout.ts`) and saved,
  so a refresh never moves anything.
  Toolbar: counts (click what is down to step through it), search (flies to a device), View, Select, Tidy up, Undo,
  exports, Add, Scan now. The change feed starts collapsed to one line.
  With **Square cables** on, **View → Bundle cables** lets cables to aligned devices share a path by default.
  Where two row bundles from the same switch would touch, a single trunk shows the total before
  branching off towards each row. Hover over the trunk to see all its ports and destinations.
  Turn it off to follow each cable separately. This browser remembers the choice (`rackward.bundles`) even
  when straight lines are selected. Counts, physical bonds and folded clients are independent of this setting.
- The map's parts (decision 0112): `src/cableRoutes.ts` (where cables and their labels go), `src/mapLens.ts` (what the map
  points out: the way to the router, problems, what goes down with a device, a VLAN), `src/mapUndo.ts` (undo), all pure
  and tested; `src/MapTools.tsx` (the View menu, the bar, a clicked cable's card).
- [Map zones](../docs/decisions/0191-map-zones.md) are optional. Editors can use **Add → Create zone** or
  start from selected cards. `src/ZoneEditor.tsx` edits direct membership and nesting. `src/mapZones.ts`
  works out which devices belong in each frame, including Wi-Fi-only clients through their access point.
  With a zone's **Devices plugged into this zone's switches belong to it too** its wired clients come along
  ([0205](../docs/decisions/0205-zones-follow-switch.md)): `plugged` says who, `zonesOf` has the zones with them in it, which
  are never saved, and `replugged` finds whose cable was moved. One without a place that leaves the frame clear of other
  cards stays out (`no_room`, worked out by the browser), and every refresh tries it again.
  `src/ZoneNodeView.tsx` draws each frame and handles moving and resizing it. The `useMapZones` hook
  connects these edits to the map and Undo. **Tidy up** leaves assigned cards in place.
  `src/ZoneField.tsx` shows and sets the zone in a device's panel, and has the menu that adds several devices to one. `spotInZone` finds the card's new place.
  Click the name to collapse a zone. This browser remembers the choice (`rackward.foldedZones`).
  Each external link stays visible, including each connection to a folded client card. Hover to see
  the endpoints, or click or tap to reveal them. **Previous view** or Escape restores the map.
  Bonds stay together. The tooltip, trace and cable card list members separately when the reported
  endpoint is an aggregate (`is_bond`) and the physical port pairing is unknown.
- `src/serverCards.ts` (decision 0176): **Server cards** groups eligible hosts with their management controllers.
  **Real fronts** shows their network ports. **Lists on cards** controls guest rows independently of both.
- `src/DeviceNodeView.tsx`: infrastructure as a card (kind color, status, cables, top speed, guests, health),
  clients as a compact pill.
- `src/wifi.ts` + `WirelessCard.tsx` (decision 0045): Wi-Fi connections: dotted arcs on the map (`WifiEdgeView`),
  a chip on the card, the side panel's row and the device page's card. The map's View menu asks for every Wi-Fi
  device; `placeOnAir` (`layout.ts`) arranges those by their access point without saving positions.
- `src/edges.ts` + `LinkEdgeView.tsx`: bond members are drawn as one edge. Color and width by speed (the rack's
  speed bands), line by evidence (solid LLDP / dashed inferred / dotted manual), red dashed when down; a
  selected device's links and its way to the router glow and carry a moving dash. A port label shows only when the port is
  known and there's room.
- `src/SidePanel.tsx`: the device's header and status, actions, its live front panel (`src/PortPanel.tsx`: the
  faceplate with the rack view's jacks, plugs in speed colors, click a port for its details), facts,
  connections (port → device and port, speed, evidence), guests, recent changes.
- `src/route.ts`: hash routes `#/` (the start page), `#/device/<id>[/<port>]`, `#/models` (no router dependency).
- `src/DevicePage.tsx` (M4): faceplate + port card (what's plugged in) + port table, model picker, layout
  editor (`layoutPreview.ts` mirrors the server's placement), export. `src/Faceplate.tsx` draws a panel.
  `src/NASPorts.tsx` lets an admin confirm missing Synology MAC addresses and optional LAN numbers. The switch port still comes from discovery.
  `src/ModelsPage.tsx`: model match + layout source per device, unmatched first.
- `src/Shell.tsx` (decisions 0019, 0044): the sidebar frame around every page (the pinned pages, Settings, live
  state, collapse, mobile drawer) and `PageHeader`, which every page uses and which adds "Make this my start page".
  Pages keep their own SSE stream and report it with `<PageBar stream>`. `src/SideTabs.tsx` draws the tabs and
  reorders them (pointer events, so mouse and touch alike); `src/sidebar.ts` is the order's logic.
- `src/pages.ts`: the one list of pages (sidebar, Settings, start-page choice; mirrors
  `internal/api/settings.go`). `src/uiSettings.tsx`: the saved start page and pinned pages. `src/SettingsPage.tsx`.
- `src/i18n.ts` + `rich.tsx` + `src/locales/` (decision 0182): the interface's language. English texts are the keys, written as
  `t("…")` where they're used; `npm run i18n` (`tools/i18n.mjs`) lists what a language lacks. How: `docs/translating.md`.
- `src/clipboard.ts` + `CopyButton.tsx`: every copy goes through here. `navigator.clipboard` doesn't exist over
  plain http, so never call it directly.
- `src/PortMapExport.tsx` (+ `Menu.tsx`): the port map downloads. `src/theme.ts`: Auto / Light / Dark.
  `src/Icons.tsx`: inline SVG icons. `src/styles.css`: design tokens for light and dark, then components.
- `src/RacksPage.tsx` (`#/racks`): 19″ and 10″ racks of 1–60 U, in two modes. **Arrange hardware**: drag devices
  or library hardware in, edit with a live preview. **Cabling**: the hardware is locked and the racks sit on a
  canvas (`src/usePanZoom.ts`): the wheel zooms around the cursor, dragging pans, a press that doesn't move is
  a click; the zoom is a CSS transform on a fixed layout, so ports never resize or move. Click a port, then
  the other end; click a cable to edit it in the panel on the right. `src/hardware.ts`: the hardware library
  (heights, port counts, drawing hints, model matching). `src/RackFace.tsx`: draws an item's front (jacks,
  cages, keystones, `data-pk` per port; each port is placed in its own grid cell); linked switches use their
  live faceplate, linked servers their live NICs, and any linked device has a network/management jack (`nic`).
  `src/RackCables.tsx`: which cables to draw (typed in + discovered), one SVG over all racks measured from the
  drawn ports in the canvas's own (unscaled) coordinates, the cable and route forms. `src/cables.ts`: cable
  colors, speed bands, media.
- Rooms (decision 0213), on the same page: `src/rooms.ts` has the rules with their tests (what is where, which runs reach a room, what removing one takes along), `src/RoomTiles.tsx`
  the tiles, their cables and the form, `src/RoomDetails.tsx` a room's gear and how it's wired, `src/RoomGearPorts.tsx` its ports in Cabling mode. Gear in a room has `rack_id` 0.
- Management controllers (`src/bmc.ts`, `src/BmcCard.tsx`): mark a device as a server's iLO / iDRAC / IPMI from
  the map's side panel, the device page or a rack item's form (the server can be a rack item that's off). The map
  draws it as "iDRAC · server" tied to its server, the server's card shows its status; in the racks every server
  has a management jack (`bmc`), links to the controller land there, and a cable's far end can be moved there
  (the cable editor suggests it).
- Every port in the rack drawings has its number or name printed by it. Cabling mode's **New cable route** builder
  (`RouteBuilder` in `src/RackCables.tsx`) lays a run by hand: start port, patch panels, end port or out of the
  rack, picked from lists or by clicking ports in the rack.
- IP addresses (`src/IPAMPage.tsx`; `src/IPRecords.tsx` and `src/ipRows.ts`, decision 0199): `ipRows.ts` has the plain logic with its tests (the list's rows, search
  and filters, which subnet an address is in, what the form starts with and says about an address), `IPRecords.tsx` the list, the form and how an address
  is shown, also in the subnets. Where a record and the network disagree (decision 0206), `AddressCheck` says so under the name and `fixFor` is what the form offers.
- `src/SubnetName.tsx` (decision 0200): a subnet's name with a field to change it in place: Enter or leaving it saves, Escape leaves it as it was, an empty one goes back to the reported name.
- `src/MediaPage.tsx`: the media pipeline as a board: headline figures (in flight, stuck, apps answering, playing),
  each stage a numbered node on an animated pipe (moving while requests are in flight, red where a stage is
  down), its apps as brand-colored cards (live status light, figures that count up, disks by folder, links as
  chips, issues that unfold). Motion is off with "reduce motion".
- `src/App.tsx` wraps each page in an error boundary: a page that fails to draw shows an error card, and
  the rest of the app keeps working.
- Dev loop: `make dev` (server on :8080) + `make web-dev` (Vite on :5173, proxies `/api`).
- `dist/.gitkeep` keeps `go:embed` compiling before the first build. The build script recreates it.
