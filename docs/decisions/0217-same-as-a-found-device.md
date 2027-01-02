# 0217 — A device added by hand that Rackward found too

Status: accepted
Date: 2027-01-02
Amends: 0017 (a device added by hand was never merged with a found one)

## Context
A user with an old switch that no source can read added it by hand, with its ports and its address. Their router's source had found that address too, so the switch was there twice,
with an IP address conflict. A found device can be renamed and given another type (0142, 0209), but not ports. So they had the ports or the state, never both.

## Decision
- **The user says it:** *Same as a device Rackward found* on the form for adding and editing a device by hand. Rackward offers the one with the typed address, but never joins two by itself.
- **The device added by hand stays, and takes the found one's MAC addresses** (`device.macs`, empty until now for such a device; no migration). `correlate` joins what sources see of that
  MAC to it, after every other merge. Its name, type, vendor, model and ports are the user's; its address, host name and state are the scan's.
- **Only a device that others see can be chosen** (`observed`: an ARP table, a lease, a controller's client list), with a MAC and no guest. One that a source reads itself has its own ports.
  If such a source is added later, the two are apart again, with a note: what was typed never mixes with what a device says.
- **What was added to the found one moves along**: notes, its place in racks, zones and floor plans, cables added by hand, services, its purchase and its history. Where both have something,
  the one added by hand keeps its own.
- **Not seen by a scan: its state is not known.** It isn't reported as gone: a switch can drop out of an ARP table while it works.

## Consequences
- Its MAC in a switch's table now places it on the map without a cable added by hand.
- Parted again (*They're two devices*), the found one comes back with the next scan as a new device. What moved along stays with the one added by hand.
