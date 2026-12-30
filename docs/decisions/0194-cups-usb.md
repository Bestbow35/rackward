# 0194 — CUPS printers, and USB on the map

Status: accepted
Date: 2026-12-30

## Context
A CUPS server knows the printers plugged into it. They should be devices, joined on the map to the machine they are plugged into. A network printer
Rackward already knows should get its name from CUPS. The design is in `docs/superpowers/specs/2026-12-30-cups-printers-design.md`.

## Approaches
| | What | Trade-off |
|---|---|---|
| A | A `link` with source `usb` | Reuses drawing and up/down history, but every reader of `link` (port export, cable count, IPAM…) takes a link for a network cable |
| **B** | **A connection of its own, one field on the device** | **Shows only where we add it. Needs its own line and a rule for outages** |
| C | A list on the server's card | Smallest, but the printer isn't a device on the map |

## Decision
- **B**, as for Wi-Fi (0136): USB is never in `link` and takes no port.
- **One request**, IPP `CUPS-Get-Printers` as `POST /`. IPP is always a POST, so the guard allows this constant body byte for byte
  (`httpx.AllowBody`) and nothing else: a print job can't be sent. Jobs are never read.
- **A network printer is never a device.** CUPS knows only its address, and devices are matched by address within one scan only: a printer that is off
  would get a second device, and a leftover queue would keep a removed one alive. It only gives a name (`Snapshot.Names`, ranked as announced).
- **The host is found by address.** The source reports the address in its URL, and `correlate` takes the one device that has it (a VM or container:
  its physical host). A loopback or unresolved name identifies nothing: a warning asks for the address.
- **State is unknown** unless CUPS says `offline`: an idle queue stays idle when the printer is off. Offline is told as a printer warning, because a
  device that goes from unknown to down raises no event. A printer that is fine when it's off (0190) stays quiet.
- **`marker-types` is read too**, so that an empty waste box isn't "low": it fills up.

## Consequences
- CUPS has no list-only access by address: the guide says so.
- A printer on USB and Wi-Fi is two devices, and two of one model without a serial are one.
- Tried on CUPS 2.4.10 in a container with made-up printers, not yet with a physical printer. The fixture is synthetic.
