# 0119 — Saving the exact model, its parts and your own gear

Status: accepted
Date: 2026-12-22
Amends: 0019, 0111 (undo)

## Decision
- **Migration 00058 only adds**: `rack_item.gear` and `parts`, `faceplate_override.parts`, the table `gear_custom`. No row is rewritten.
  `preset` stays and keeps drawing whatever has no exact model.
- **One device, one model.** A rack item linked to a device shows the device's model (`faceplate_override.model`); its own `gear` is used
  only while it is linked to nothing.
- **Nothing changes by itself.** An item keeps its old look until the user picks "Use the exact model".
- `parts` holds only what differs from the model's usual parts: slot → part, `""` for an empty slot, and `bays` → a drive layout.
- **Your own gear** has ids `my/…` and is JSON with the fields of a gear file. It can't be removed while a device is that model.
- **NetBox types** are `nb/<slug>`: made from the catalog on request, never checked.
- Undo steps from before the migration are dropped: undo compares whole rows, so they could not have been undone.

## Also fixed
Choosing an unknown model for a device whose own model isn't in the catalog crashed that request (a nil match). It answers 400 now.
