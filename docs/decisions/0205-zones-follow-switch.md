# 0205 — Clients can follow their switch into a zone

Status: proposed
Date: 2026-12-31
Amends: 0191 (map zones)

## Context

A device on Wi-Fi only is in the zone of its access point. A wired client starts
out in no zone, also when it is plugged into a switch in one, so every new camera
or printer in a rack has to be put there by hand.
[Discussion #105](https://github.com/Bestbow35/rackward/discussions/105#discussioncomment-20956565)
agreed on an option for this.

## Decision

Each zone has a checkbox in its editor: **Devices plugged into this zone's
switches belong to it too**. It is off by default.

- **Who follows.** Clients with a cable straight to a switch in the zone, managed
  or not. Not what is behind another switch, and no servers, access points or
  other switches. A client plugged into switches of different zones follows none.
  A management controller goes with its server (0176).
- **Which zone.** The innermost one around the switch that has the option on. With
  a rack in a room and the option only on the room, the rack's clients are in the
  room.
- **A choice made by hand always wins,** also **No zone**. That is kept per device
  and holds when the cable moves. Unchecking a device in a zone's editor is such a
  choice too. A device's panel says *Follows its switch*, and its menu has
  **Follow its switch** to go back to that.
- **Its place.** A device that joins this way gets a free place in the zone, by the
  rules for one assigned from its panel (0191), and stays where it is if it stands
  in the frame already. Several come in the order of their ports. It has its own
  card, not one in a fold (0116), like every device in a zone.
- **When there is no room.** Nobody asked for this card to be moved, so its place
  never makes the frame, or one around it, grow over something else, and no other
  card makes way. Without such a place the device stays where it is and is in no
  zone yet. The map says how many stay out, the device's panel says why, and it
  comes in with the next refresh once there is room. Putting it in the zone by
  hand works as in 0191: the frame then covers as little as it can.
- **One edit.** Turning the option on, or putting a switch in such a zone, brings
  its clients along in the same save and the same **Undo**. The map says how many.
  Turning it off leaves the cards where they are.
- **When a cable moves,** the next refresh gives the client a place in the zone it
  comes to, or beside its new switch if that is in no such zone. This writes no
  step to undo. It stays out while the hidden Wi-Fi devices can't be read, because
  the card could land on one of them. A lock keeps a zone's devices in place, but who
  is plugged in still counts.
- **Removing the zone** moves these devices up a level with the rest: they become
  members of the zone around it, unless they follow their switch into one.

## Consequences

Who follows is worked out from the cables on the map, never stored as membership,
so a moved cable needs no edit and viewers see the same. The migration adds
`map_zone.follow` and `map_zone_none`, the devices set to **No zone** by hand.
`GET /api/topology` returns them as `follow` in each zone and as `no_zone`, and
`PUT /api/layout` takes both. Omitting `no_zone` keeps the list.

`layout.anchor_id` holds the zone a following client got its place in, as it
holds the access point of a pinned Wi-Fi device (0054). When that differs from the
zone it follows its switch into, its cable was moved. While such a client is off
the map, `zone_positions` gives its place with that `anchor`, so it moves along
with the zone.

A page that was open during the upgrade doesn't know the option, and turns it off
if it changes a zone before it is reloaded.
