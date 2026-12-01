# 0048 — A guest deleted in Proxmox leaves the inventory
Status: accepted (owner's request, 2026-11-30)
Date: 2026-11-30
Amends: 0008 (discovery never removed devices)

## Context
A VM or container deleted in Proxmox stayed in Rackward as "gone". Worse, it could stay "running" with its services
shown down: a router's ARP table or a controller's client list still naming its address counted as seeing it; a
deleted guest that was itself a source made that source fail, which froze the count of missed cycles; and a new guest
given the same ID took over the old one's record and services.

## Decision
- A Proxmox VM or LXC that its Proxmox source **no longer lists** is removed after `gone_after_cycles` (2) such
  cycles, with its interfaces, addresses, links, services, checks and their history, and whatever ran inside it that
  no source reports any more. One `device_removed` event each. The hypervisor's list is the only evidence: other
  sources seeing the address, or failing, don't matter. Guests already "gone" go on the first such cycle.
- **Only a trusted list deletes:** the source answered, with at least one guest. An answer with none is what a token
  that lost its permission gives, so those guests are only marked gone, as before. A restarting Proxmox already
  counts as a failed read.
- **Same ID, another guest:** another name *and* no MAC in common. The old one is removed at once. A rename alone or a
  new network card alone is the same guest. New guests' stable IDs include their MAC, so the next guest with an ID
  doesn't inherit the old one's notes; a restore with the same MAC gets them back.
- The deleted guest's MACs are remembered (`removed_mac`, migration 00038) while ARP tables or client lists name them,
  and for 24 h after, so they don't bring it back as a client. A source reporting the MAC itself (a restore) ends that.
- Kept: events, logs, alert history, notes, asset records. Config versions stay in the database but the guest is no
  longer listed under *Configs*. A config service tied to the guest stays, without a device.
- Everything else keeps 0008's rule: physical devices, and other systems' VMs, apps and containers, stay as "gone".

## Consequences
- Deleting a guest is irreversible in Rackward too; a restore starts its check history again.
- A token narrowed to fewer guests (a pool) removes the ones it can no longer see.
- If the very last guest of a Proxmox source is deleted, it stays as gone.
- Services of a guest that took over an ID **before** this change stay on it until removed by hand (*Services →
  Remove*): nothing tells them from a service that stopped.
- Also fixed: a container in a Docker VM or LXC got no parent when its name sorted before the guest's.
