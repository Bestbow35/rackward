# 0085 — Port lights blink where the device reports a link or PoE

Date: 2026-12-19
Status: accepted

## Context

The rack view drew a link light and an activity light on each jack, but the device page, the editor preview and
the map's port panel showed only a coloured strip, and nothing showed that a port draws PoE.

## Decision

- **Link light:** lit while the device reports the port up (green; amber when nothing is identified on it; blue at
  10 Gb/s or more) and it flickers like real gear. **Activity light:** an amber flicker beside it on copper ports.
  **PoE light:** orange and blinking while a PoE draw was discovered on the port (`poe_watts` above zero).
- **Everywhere a port is drawn from live data:** the device page and the editor preview (`Faceplate.tsx`), the rack
  view (`RackFace.tsx`, a tiny panel blinks its bottom strip instead) and the map's port panel (`PortPanel.tsx`).
  Each port starts at its own point in the blink (`ledOffset`), so a switch doesn't flash in step.
- **Only live data lights a port.** A cable drawn by hand, or a wall jack, has no report behind it, so it stays dark.
- Reduced motion: the lights stay lit and don't blink.

## Consequences

- Nothing new is collected: the lights read the same port data as the strips did.
