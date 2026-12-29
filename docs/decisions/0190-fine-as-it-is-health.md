# 0190 — Fine as it is, for a health problem, and machines that may be off

Status: accepted
Date: 2026-12-29
Amends: 0141 (fine as it is), 0173 (acknowledging)

## Context
A NAS that is on once a week for backups makes its share a problem on every Proxmox server for the other six days. *Acknowledge* (0173) stops the reminders of that one
alert, but the share stays degraded, and the next week it is a new alert. *Fine when it's off* (0141) was for VMs and containers only.

## Decision
- **Any health problem can be "fine as it is"**, with an optional comment, where it is listed and in its alert. It then counts as ok everywhere: Health, Home, the map, metrics, alerts. What is
  wrong with it stays readable, with who said so and when.
- **The word holds for what was said**: the same reasons (numbers and spans of time aside), no worse. Anything else counts again and says that it had been fine. It stays when the item is well
  for a while, so what comes and goes needs saying once. An open alert about it closes without a "resolved".
- **It is applied when the state is loaded**, not written into what was read (`Was` keeps the real status), so saying it and taking it back count at once.
- **A storage that several servers of one Proxmox cluster share is one thing**: the word counts on each.
- **Not for backups**, which have *Doesn't need a backup* (0135), **nor for a UPS** on battery.
- **A machine can be "fine when it's off"** as a guest can: a NAS, a server, a PC. While nothing on it answers, or it is gone, neither it, what runs on it, nor its cable is a problem. A source that
  reads that machine only may be unreadable. One thing that fails while the rest answers still alerts.
- **Its checks go on**, unlike a guest's: no source says that a machine is off, so they are what notices that it is back.
- **Not for routers, switches and access points**: with one of those off, everything behind it is.

## Not done, and why
- **Marking the shares of a NAS that may be off by itself.** A storage says a server's name or address, or neither, so it would work for some and not for others without saying which.
- **A rule for all alerts of one kind**: *Choose notifications* (0122) switches those off.

## Consequences
- A share that really breaks while the NAS is on looks the same as one that is off: "not active". The backup itself is watched by Backups.
- `guest_fine_off` keeps its name and also holds machines.
