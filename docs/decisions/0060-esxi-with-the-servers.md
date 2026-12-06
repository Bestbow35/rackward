# 0060 — VMware ESXi listed with the servers, as a preset of the SNMP source
Status: accepted
Date: 2026-12-06
Amends: 0027 (in-app setup guides), 0051 (ESXi over SNMP)

## Context
ESXi is read by the `snmp` collector (0051), so on the Sources page it was only reachable as *Network → SNMP device*,
with its steps folded in a section under the SNMP guide. Someone adding an ESXi host looks for it under *Servers and
virtual machines*, next to Proxmox, and doesn't find it. A new collector kind for it would undo 0051's choice: the
same reads, a second config list and a second probe for one vendor.

## Decision
**A source kind can be a preset of another** (`KindSpec.As`). *VMware ESXi* (`esxi`, `As: snmp`) is offered under
*Servers*, with a form that has only the settings ESXi uses: the address, `v3`, the user (`rackward` by default),
`SHA` and `AES` (the only ones ESXi offers, so they are the only options) and the two passwords. It has its own full
guide in `guides.go`, the in-app version of setup guide §9b: turning the agent on, the user from hashed passwords,
the firewall, checking it answers, proving it can't SET, and the notes (datastores by UUID, no guest IPs, VMware
Tools, never-started VMs). The SNMP guide now points to it instead of repeating it.

**The source keeps the preset's kind in the store** (`source.kind = 'esxi'`), so the list shows it as VMware ESXi,
*Edit* opens the ESXi form, and it counts as a server (the *Servers* badge, Getting started). It is turned into the
collector's kind only where the collector is built (`collectorKind`: validation and `build`), so it is read exactly
like an SNMP source: its runs, devices and the power count say `snmp`. No migration: `kind` is free text.

A preset's fields must be its collector's, with the same secret flags and options from its collector's
(`TestPresetsAreTheirCollectorsFields`), and a filled-in preset form must validate as that collector.

## Consequences
- `config.yaml` has no `esxi` list: there an ESXi host stays under `collectors: snmp:` (the guide says so).
- An ESXi host already added as an *SNMP device* keeps working and stays listed as one; removing it and adding it
  again under *Servers* lists it as ESXi.
- A downgrade to a version without the preset skips an `esxi` source (logged as an unknown kind) until it is added
  again as an SNMP device.
- Another vendor read by an existing collector can be offered where people look for it the same way, with no new
  collector.
