# 0166: A Docker host read by several managers shows once

**Status:** accepted, 2026-12-28 (found in the first real tests of 0158)

## Context
Komodo, Arcane and Dockhand were tried on real machines, all three on the same two Docker hosts. Decision 0029 says a host read twice "still shows once (the two host records merge by
address, the containers by host + name)". The hosts did; the containers never did. Each was there three times, with three alerts for one failed health check and an "IP conflict" of a
container with itself. And an agent that calls its manager (the usual setup of Komodo 2 and Arcane 3) leaves no address, so its host stayed beside its own VM.

## Decision
- **On one host, a container's name is its own.** Records of the same container from several sources are one device, whichever sources they are.
- **A host name joins in one case only:** a Docker host about which its manager knows nothing but that name (no address, no MAC, no serial), and exactly one other machine has it. Two
  machines with it, or a name every installer gives (`debian`, `localhost`): not joined, with a note. Everywhere else the rule stays that names never merge devices. Without any other
  source, two managers' records with the same host name are one host.
- **Komodo's own machine** is recognised without an address too: its containers include Komodo Core, publishing the port Komodo is read at.
- **What was in the inventory twice leaves without a word.** Nothing was deleted, so there is no `device_removed` and no `device_gone`. A container's second entry goes; a machine's stays as
  gone, because someone may have given it a place or notes.

## Consequences
- After the update, each such container is in the lists, on Home and in the checks once. An alert that was open for a second entry closes.
- A VM renamed in Proxmox but not inside is found by neither: the user enters its address in Komodo (*External Address*).
