# 0172 — From the racks to the map
Status: accepted
Date: 2026-12-28
Amends: 0017 (devices and cables by hand), 0019 (cables that leave the rack)

## Context
The map feeds the racks (links, status, ports), but nothing went the other way. Someone who had drawn their switches in a rack couldn't connect an access point to them:
the switches were drawings, not devices, so they weren't on the map or in the list of what a cable can go to. A cable leaving the rack could only end at words ("upstairs AP").

## Decision
- **Add to map**, on hardware in a rack that isn't linked to a device: the form for a device by hand (0017), filled in from the drawing. Added, the two are linked.
  It is a form and not one click, since a device made by accident is worse (0075). It says to use a source instead when one can read the hardware: a device by hand is never
  merged with a discovered one, so it would be there twice. Not offered for shelves, panels, cable trays, blanks and fans.
- **Its cables move along.** On a simple drawing a cable end is `p7` or `s1`; the device has `Port1…PortN`, cages after the copper ports. On an exact model, a socket becomes the port the server put in it.
- **A cable that leaves the rack can go to a device**, in *It leaves the rack…* and in *New cable route*. This adds a link by hand between the two, and ties the rack cable to it
  with `link_id`, as routing a discovered link does. Through a patch panel, the link starts at the hardware behind the panel.
- **A link that is already known is used**, not added again.
- **Rack cables still feed neither discovery nor the map** (0019). What is on the map is the link the user asked for, an ordinary one by hand.
- Devices mounted in a rack aren't offered there: those cables go to a port. When the cable doesn't start at a device, only words are possible.

## Consequences
- No migration and no new endpoint.
- Drawing and link are separate, as for any routed link: removing the rack cable, or undoing it, leaves the link on the map, and the page says so. Undoing *Add to map* unlinks the
  hardware and leaves the device.
- Cables between two ports in the racks don't become links on the map. That would need rules for when a drawing and discovery disagree.
- A cable that already ends at words is not converted: remove it and draw it again.
