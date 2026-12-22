# 0118 — Faceplates come from the gear library when it knows the model

Status: accepted
Date: 2026-12-22
Amends: 0003 (faceplate order), 0083

## Decision
- The order is now: the user's layout, a hint file in the data directory, a built-in hint file, **a checked gear model**, a panel read
  from a photo, **an unchecked gear model**, the catalog with a vendor rule, the live ports in a row.
- A device is matched by its catalog type (`netbox` in the gear file), else by the names it reports. Two models with the same name match
  neither. A model the user chose goes first.
- Front, rear and side network ports are one layout; the rear starts a line of its own.
- Every faceplate slot says which library socket it is (`socket`). Racks keep saving a cable with the live port's name when there is one;
  the socket is where to draw it.
- **A server, NAS or computer stays "approximate"** even when its layout is checked: which of its ports is `eno1` can't be told from
  the names. Pinning a port (0083) settles it.
- A front that counts from right to left (UCG-Max) keeps the device's own port order: `Layout.DeviceOrder`.
