# 0091 — How full containers' and VMs' own disks are, and how to fix it

Date: 2026-12-20
Status: accepted
Amends: 0016 (health)

## Context

Rackward watched storages and pools, not the disks inside guests. A container with the usual 4 or 8 GB fills up unseen,
and then its app fails in ways that don't say why. The owner asked for a warning that also explains how to make the
disk bigger.

## Decision

- **A new health kind, `filesystem`,** on the guest itself: "disk space on /". The limits (`storage_warn`,
  `storage_degraded`), events and alerts are those of storages. Read with health, every `schedule.health`.
- **Containers:** used and size are in `/cluster/resources`, which is read anyway. Only the root disk; further volumes
  (`mpN`) aren't in it.
- **VMs:** Proxmox can't see inside one, so the QEMU guest agent is asked (`agent/get-fsinfo`, a GET, the same permission
  as the guest's IPs). Read-only images are left out, and a filesystem mounted twice counts once.
- **A VM without an answer** gets one item of status *unknown* that says why. Unknown raises no event. One that was read in
  the last 24 hours keeps its last reading, or every restart would send the same warning again.
- **"How to fix this"** is worked out in the browser (`web/src/diskFix.ts`) from what was read: what to clear, whether the
  storage has room, the command with the guest's number, volume and an amount that brings it to about 70%, and for a VM
  the steps inside it. Rackward shows commands and never runs them.
- **Not guessed:** which of several virtual disks a filesystem is on, and LVM layouts. The steps say how to look.

## Consequences

- One more agent call per VM at each health read, only for VMs whose agent answered the call for its addresses.
- Making a disk smaller isn't offered: on most storages it isn't possible.
