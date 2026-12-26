# 0137 — Linksys Velop as a source

Status: accepted
Date: 2026-12-26
Amends: 0028 (routers), 0038 (Wi-Fi reports)

## Context
The same request as 0136, for the mesh itself. A Velop answers JNAP on its own address, the protocol of its app and web page. Linksys documents it nowhere; the
field names here are the ones pyvelop 2026.12.2 (the library behind the Home Assistant integration) reads. No code was taken from it.

## Decision
- **Kind `velop`** in `internal/collector/router`: the main node is the router (an access point in bridge mode), the other nodes are access points.
- **The admin password is needed.** There is no login that can only read. This is weaker than every other source, so the form, the guide and this record say so, and
  `velopReads` is a fixed list of eight reads; anything else is refused before it is sent (`TestVelopReadsAreReads`). 0136 is the way without the password.
- **A refused password is not tried again for an hour** (or until the source is saved): a Velop locks its admin account after some wrong ones. The two
  reads that need no login never carry it, and one of them comes first, so a wrong address never gets it.
- **Rackward never asks the nodes to measure** (`Refresh…` is not a read). A reading older than an hour isn't shown; the device stays on its node, without a signal.
  `WiFiClient.SignalDBm` 0 now means "not said", and such a client is left out of the floor plan's estimate.
- **A node on the mesh's own Wi-Fi** is on the node it reaches the mesh through. **What is on a cable** gets no cable on the map: the mesh names the node, not the port, and a switch may be in between.
- The names given in the app win over announced ones. Of a device's other settings (parental controls) nothing is kept.
- Which version of a read is sent follows the services the firmware lists. A Linksys without the mesh services is refused with its model and firmware.

## Consequences
- Written without a Velop: synthetic fixture and a stand-in. Newer models that only work with the Linksys app may not answer at all.
- Over `http://` the password crosses the network readable, as it does on the Velop's own page.
