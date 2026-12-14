# 0083 — Faceplate editor: drag, pinned ports and position names
Status: accepted
Date: 2026-12-13
Amends: 0003 (faceplate matching and layouts), 0010 (faceplate hint files)

## Context
A user built a custom panel for a switch added by hand: *Management* ×2, *SFP+* ×4 and *1gb* ×48, each group
numbered from 1. The panel looked right, but everywhere he picked a port to draw a cable he saw *Port1* … *Port54*.
Ports go in by position, left to right across the groups, so the panel's *1gb 1* was *Port7*. *First #* only
changed the printed number. Nothing in the editor let him say which port sits where, or give a position a name, and
the editor was a table of numbers.

The owner asked for a custom panel that's easy to set up, with groups and a layout that can be dragged to match the
device, and for ports to be labelled.

## Decision
- **Position names.** Each position has a name for people (`Slot.Title`). It's the user's name for it if there is
  one, else the switch's own name for the port from the group's name pattern (`1/1/12`), else the group's label and
  number (`1gb 12`). A group without a label that numbers from its own *First #*
  gets its type and number (`SFP+ 1`). Otherwise there's no name, because the number already says it.
- **Names reach every port list.** For devices with a layout saved on their page, the API resolves the faceplate and
  sets each placed port's label to its position name (`namePorts`, in `load`, the port map and the labels page). The
  port then shows as `Port7 (1gb 1)` in the port table, the cable pickers, link ends, the rack's cables and the port
  map, because `Interface.Display()` already shows a label. The name is added to the port's own name, never put in
  its place, and links and cables still store the port's name, so nothing saved changes. Built-in hints and catalog
  layouts aren't named this way: only the user's own layouts are, which also keeps the cost to the few devices that
  have one.
- **Port names as on the switch.** The group's `name_pattern` (until now only in hint files) is *Port names* in the
  editor, with common formats to pick from (`1/1/{n}` Brocade/Ruckus ICX, `Gi1/0/{n}` Cisco, `ether{n}` MikroTik,
  `Port {n}` UniFi …). `{n}` is the printed number, from *First #*. The pattern does two things. It names the
  positions, so a device added by hand reads like the real switch (`Port7 (1/1/1)`). And it places a discovered
  device's ports by name, with no dragging. A pattern for more than one port must contain `{n}`.
- **Console sockets** (group type `console`). Many switches have a serial console, and some a USB port, beside the
  network ports. On a Brocade ICX 6450-48P the management port and the console are stacked at the far left. Drawn
  as RJ45, a console socket used to take a network port by position and push every port after it along. A `console`
  group is drawn but isn't a port:
  - Its positions have no network position (`Slot.Index` = 0), which is what `port_index` and the catalog's port
    order are matched against. They don't count in `PortCount`, and the groups after it number on as if it weren't
    there.
  - Only a pin or a name puts a port there, so a management port can sit in the same stacked group.
  - The editor's *Console + management (stacked)* preset names the two positions *Mgmt* and *Console*.
- **Start from a real switch's layout.** The editor's *Start from* lists the built-in layouts (hint files, local ones
  too) and the layouts saved on other devices (`GET /api/faceplates/layouts`). Choosing one copies its groups, port
  names and console sockets' names. It doesn't copy pins or names of single ports, which belong to the device they
  came from. So a layout made once, or shipped, sets up the next switch like it.
- **Brocade ICX 6450-48P built in** (`faceplates/brocade/ICX6450-48P.yaml`). It was checked against a front photo and
  the hardware guide's figure, both supplied by the owner on 2026-12-13. Two resolver changes came with it, both
  generic:
  - **Catalog ports by kind.** A hint's PoE and catalog names are taken group by group, from the next catalog ports
    of the same kind (copper or cage), not strictly in order, so a panel can list its SFP+ block before the copper
    ports that the library lists first. A layout may leave out the catalog's management-only ports, since it can draw
    them as a console socket. The hint check accepts either count (`borrow`).
  - **Names with a word in front.** An expected name that starts with a digit (`1/1/12`, from `1/1/{n}`) also matches
    a port named with a word before it (`GigabitEthernet1/1/12`, `ethe1/1/12`), when only one port has that ending.
- **Closer automatic panels for every model.** There are 3,257 catalog models with 8 or more ports, too many for a
  hint file each. The first step was a better automatic layout, checked against a few dozen photos:
  - **Default:** a copper block of 24/36/48 goes in 2 rows, odd on top, blocks of 12. That is what Cisco Catalyst
    9200L/9300/2960-S/1000/1200, Cisco Business 350, Dell N1548/N2048, Juniper EX2300/3400/4300 and Netgear S3300
    show. Before, it was one long block.
  - **Management ports:** management-only catalog ports get a "Mgmt" group of their own at the right end, so they
    aren't drawn as switch port 1. They never shift the switch ports' numbers.
  - **Vendor rules** (`_rules.yaml`), each checked on 2 or more photos:
    - Cisco 1000/1200/CBS350 48-port: SFP in a 2×2 block.
    - Aruba 2930F/6100: SFP+ 2×2 at the left (`cages_first`).
    - Aruba 2530: SFP+ 2×2.
    - MikroTik CRS326/328-24: blocks of 8.
  - **`even-top`:** a new order with even numbers on top, as on the TP-Link T1600G.
  - **The editor** calls *Block* *Ports per block*. It fills in 12 when a 2-row copper group of 24/48 is made, and
    offers *Use blocks of 12* for a group that has none.
- **A panel per model, read from its photo** (`faceplates/_panels.yaml`). The owner then asked for every catalog
  switch to be compared with a picture of it. 1,045 of the models have a front photo in NetBox's `elevation-images`
  (CC0, at the pinned `CATALOG_REF`); each was looked at next to what Rackward drew, on 2026-12-13. The 734 whose
  photo differs are listed with a short code for their blocks, 289 codes in all.
  - **A code, not 734 hint files:** most panels are shared by many models, and the codes leave names, types and PoE
    to the catalog.
  - **Still approximate.** The codes come from small images, so a model is shown as *approximate*, with the source
    "layout from a product photo". Hint files and saved layouts win over a panel, and a panel wins over a vendor rule.
  - **Not covered:** the other 2,212 models have no photo in the library, and keep the rules and the generic layout.
    Some with a photo were left alone: ports only on the back, modular chassis, DIN-rail devices, and a few whose
    combo ports made a block number out of order.
  - **Numbers and positions:** a block is numbered from its port names when they count up (`sfp-sfpplus1…12`,
    `ethernet1/13…20`), else by the ports' places in the catalog's list (management ports aside). `port_index` is
    always the place in that list, wherever the block is drawn. Switches that print from 0 are still shown from 1.
- **Pinned ports** (`groups[].ports[i].interface`). A pin puts a live port at a position. Pins are placed first, and
  a pinned position is never filled by name or port index. A pin whose port isn't reported leaves the position empty.
  A port pinned twice is refused. Pins live in the group, so moving a group moves its ports with it.
- **Layout of the panel:** `break` starts a group on a new line (two-row chassis, ports on a second line) and `gap`
  leaves port widths empty before it.
- **The editor** (`web/src/FaceplateEditor.tsx`):
  - *Start from* the device's own ports (one group per run of a kind) or an empty panel. *Add group* has presets
    (management, RJ45 ×8/24/48, SFP/SFP+/QSFP).
  - In the table, rows drag by a handle. On the panel, groups drag by their name bar.
  - Ports drag from position to position (a swap, pinning both) or from a tray of the device's ports. Ports not on
    the panel are listed first. Where dragging isn't possible (touch), tap a port in the tray and then a position.
  - Clicking a position opens its name and a port choice, the same as dragging, for keyboards.
  - *Pin all as shown*, *Unpin all*, *Clear names*.
  - For a device added by hand with fewer ports than the layout, a button adds the missing ports.
  - Drag and drop is the browser's own (no dependency). Until a save comes back, the preview shows pins at once and
    takes everything else from the last save.
- **Hint files** gain the same `break`, `gap` and `ports` fields, and *Export layout* writes them.

## Consequences
- `faceplate.Group` gains `Break`, `Gap`, `Ports`; `Block` gains `Break`, `Gap`; `Slot` gains `Title`, `Pinned`;
  `store.FaceplateLayoutDevices`. Stored overrides are JSON, so old ones read unchanged (no migration).
- A port's label from its collector (SNMP's `ifName` behind `PortN`) is replaced by its position name on devices with
  a saved layout. The user's layout says what the port is.
- The rack view draws one line of groups. `break` and `gap` show only on the device page and in the editor.
- Alerts and messages still name the port by its own name: they read the stored state, not the API.
