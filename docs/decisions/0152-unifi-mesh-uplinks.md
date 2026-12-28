# 0152 — A UniFi access point without a cable is on another one

Status: accepted
Date: 2026-12-27
Amends: 0045 (mesh uplinks didn't follow Wi-Fi)

## Context
A UniFi access point that has no cable (a U6 Extender, or any AP with a wireless uplink) stood on the map joined to nothing. The controller
says which AP it is on, but in the AP's own `uplink`, not in the client list that decision 0045 reads. Its LLDP entries, on interfaces
named `vwire…`, gave a warning about an unknown port on every scan.

## Decision
- **Such an AP is a Wi-Fi client of the AP it is on**, as a Velop node is (0137), with its band, channel, signal and rates. So everything
  that shows Wi-Fi connections shows it: the map's dotted arc, both device pages, and `wifi_roamed` when it moves to another one.
- **Only while it is connected.** Offline, the controller keeps the last uplink, and has been seen to report a wired one without a port for
  an AP that was on Wi-Fi. A circle isn't used.
- The signal is how well the AP without the cable hears the other one: the controller reports that side only.
- **LLDP on `vwire…` and `mld…` (Wi-Fi 7 multi-link, MLO) is skipped without a warning.** It is the same connection, and a cable would be wrong.

## Consequences
- No new endpoint and no new permission.
- Alerts still don't follow Wi-Fi (0045): when an AP goes down, the ones on it are told too.
