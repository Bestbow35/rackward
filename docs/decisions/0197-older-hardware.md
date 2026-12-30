# 0197 — Older hardware: HP iLO 3, HP P2000 / MSA, IBM Storwize

Status: accepted
Date: 2026-12-30
Amends: 0036 (server controllers), 0046 (NAS storage)

## Context
Homelabs run on what offices throw out. A user asked about a DL360 G7 with an iLO 3, HP P2000 arrays and a Storwize V5000. None
of them speaks Redfish, and their SNMP leaves out the disks or only sends traps. Each has a documented interface of its own.

## Decision
- **Three small collectors**, not one "old hardware" kind: the protocols share nothing.
- **iLO 3: RIBCL** over HTTPS. One address reads and writes, so the two requests are fixed when the source is built and compared byte
  for byte (`AllowBody`). Both use `MODE="read"`. The answer isn't valid XML on much of the real firmware: its tags are read one by one.
- **P2000: the XML API.** It makes changes over GET, so the GET rule of httpx isn't enough. New `httpx.Options.OnlyPaths` lists the only
  paths any request may go to. The login's hash is in the address and as good as the password: login errors never show the address.
- **Storwize: SSH** with a password, a fixed list of `ls…` commands and a user of the Monitor role. The system's key has to be
  entered as a fingerprint; a test without it says which one the system shows. The password isn't sent before it matches.
- **Old encryption, only here.** `httpx.Options.OldTLS` allows TLS 1.0 and 1.1 for the first two, the Storwize source allows old SSH
  algorithms. Everything else keeps TLS 1.2. The guides ask for a password used nowhere else.
- **Handed out isn't full.** A vdisk or pool given out completely to volumes is normal, so it has no fill level. A Storwize pool has
  one when its volumes were promised more than it holds.
- **`detail.type = "part"`** on a sensor is a controller, processor, DIMM, battery…: something with a state and no reading.

## Consequences
- Synthetic fixtures until somebody records a real one. The P2000's property names for health come from the manual and from an
  open-source reader; an unknown one leaves its item out or without a verdict, not wrong.
- iLO 2 (G5, G6) speaks RIBCL without HTTP and isn't read.
- SSL 3.0 isn't supported: such an iLO needs newer firmware.
