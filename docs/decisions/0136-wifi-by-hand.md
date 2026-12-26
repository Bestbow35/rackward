# 0136 — Wi-Fi connections by hand

Status: accepted
Date: 2026-12-26
Amends: 0017 (devices and cables by hand), 0045 (Wi-Fi connections on the map)

## Context
A user asked to join portable and IoT devices to the access points of a mesh no source reads. By hand there were only cables, and a phone
or a smart plug joined by a cable that doesn't exist is wrong on the map.

## Decision
- **One place per device** (`wifi_manual`: device, access point), set with `PUT /api/devices/{id}/wifi {"ap_id"}` and forgotten with `DELETE`. It is not a
  cable: never in `link`, never counted as one, no port taken (0045).
- **What a source reports comes first.** `State.Associations()` falls back to what was said by hand only for a device no source has on Wi-Fi.
- **No signal, band or speed**: nothing measured them. The map draws the same dotted arc in grey, and says "added by hand".
- **It stays where it was put.** Rackward can't see such a device move, so it raises no `wifi_roamed`.
- **It is on the map**, without asking for every Wi-Fi device: someone put it there. Its access point too, even one only found by its address (a client).
- **An access point can be on another one**, for a mesh without cables. A circle is refused. A VM or container can't be on Wi-Fi.
- In the UI: *Add → Device* asks for a cable or Wi-Fi, *Add → Wi-Fi* joins devices already known, and a device's panel and page change or remove it.

## Consequences
- A device a source stops seeing on Wi-Fi goes back to where it was put by hand.
- Such devices are ordinary cards on the map: they are not in an access point's Wi-Fi group (0059).
- Alerts don't use it, like every Wi-Fi connection: an access point that is down doesn't hold back alerts about what is on it.
