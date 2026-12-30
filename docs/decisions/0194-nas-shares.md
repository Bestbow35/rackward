# 0194 — A NAS's shared folders on its page

Status: accepted (asked for by the owner)
Date: 2026-12-29
Amends: 0046 (NAS storage)

## Context
Every NAS source reports its shared folders or datasets with their sizes, but they were only shown in Media →
*Library & storage*, which needs a media app, and without their free space.

## Decision
- **A card on the NAS's device page**, grouped by volume or pool: how full that is (percent, used, total, free), then
  its folders with what each takes. Without a sized volume (a ZFS pool's datasets) each row has its own free space. From the storage areas already read; no
  collector changes and nothing more is asked of a NAS.
- **A size a NAS doesn't give is a dash**, never a zero. A share on a volume with no room left shows 0 B free.
- **Health's volume rows** also say "of N" and "M free" when the source gives size and used.

## Consequences
- Free space is shown once per volume, not on every folder that shares it.
