# 0117 — A gear library: exact models with every port in its place

Status: accepted
Date: 2026-12-22
Amends: 0019 (rack hardware library), 0083 (panels read from photos)

## Context
What a device looks like is known in four places that don't know each other: the rack presets in `web/src/hardware.ts` (a look and a
port count), the NetBox port catalog (port lists without places), `faceplates/` (a few exact fronts) and what the user types on the
map. None knows a back, power, drive bays or add-on cards.

## Decision
- **One file per exact model**, `gear/<brand>/<model>.yaml`, embedded in the binary and read by `internal/gear`: size, height, front,
  rear and side sockets in their places, PoE, power, bays, and slots for parts. Parts are in `gear/parts.yaml`. The id is
  `<brand>-<model>` and never changes: it is saved with racks and devices.
- **A place is side, line, group, row and column**, the way faceplates already work. No millimetres.
- **Never guessed.** A side says `checked: true` only when someone read the place of every socket from a figure or photo and wrote that
  down in `gear/specs.yaml` (`front_panel` …). Otherwise its sockets are drawn in a plain row and the app says the layout isn't checked.
- **`gear/specs.yaml` is written from the source, not from the gear file.** `TestGearMatchesSpec` compares the two for every model:
  sockets by type, speed and PoE on each side, their order, size, bays, slots, power.
- **Keys** (`p7`, `s2`, `bmc`, `in1`, `o3`, `ndc.p1`) are what a cable is saved with. They are those the racks already used, so old
  cables keep their ends. A key never changes once released.
- **Drawn by us.** No product photos, logos or files from makers in the repository. NetBox's library (CC0) gives port counts to compare
  with; its photos are only looked at.

## Consequences
A new model is two entries: a file and a spec. `hardware.ts` stays for what has no exact model. The library is about 170 files, a few
hundred KB.
