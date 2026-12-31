# 0199 — IP addresses written down by hand

Status: proposed
Date: 2026-12-30
Amends: 0031 (the IP addresses page), 0071 (what programs may read)

## Context
The IP addresses page (0031) shows only what sources report. Some addresses no source sees: a virtual IP, a panel
without an API, a device that isn't bought yet. And nothing says what an address is for or who to ask about it, so
people keep a spreadsheet next to Rackward. Asked for and agreed in discussion 86.

## Decision
- **One table, `ip_record`** (migration `00092`): the address, a name, a description, who to ask, `in_use` or `planned`,
  and optionally a device, its interface and a MAC address. One record per address; that is the only thing that is
  unique, so a device can have as many as it has addresses. A record about a discovered address is the same thing.
- **Only the API writes it, and a scan never reads or changes it.** The page is still computed: `ipam.Build` gets the
  records as a second input and lays each one next to what was found. What was found is never overwritten. When the two
  differ, the page shows both.
- **A device is optional and has no foreign key**, as with assets (0039): the record stays when the device goes, with
  the name it had.
- **The next free address skips every record.** `planned` never counts as in use. When something shows up on a planned
  address, the page says "seen now" and offers *Mark as in use*; Rackward doesn't change it by itself. A DHCP
  reservation made ahead isn't "seen": nothing uses the address yet.
- **The status is checked by the API, not by the database.** A third one can then be added without rebuilding the table.
- **Programs get the name and the status only.** API tokens and MCP don't get the description, the contact, the device or
  the MAC address of a record, and can't read the CSV file, which has them. View-only users see it all: they are people
  who may need to know who to ask. The Showcase makes up the name and leaves the rest out.
- **On the page:** *All addresses* is a list with search, filters and a CSV file. The page still opens on *Subnets*. The form saves by itself (0075), but an address only counts once
  its field is left, so `10.0.0.2` isn't kept on the way to `10.0.0.25`. For an address DHCP hands out, no device is
  filled in: what is written stays with the address, not with the device that has it today.

## Consequences
- Rackward still changes nothing on a router or DHCP server. The form says so.
- There are no alerts about records yet. Subnets and ranges typed in by hand, and a comparison of what was written down
  with what is there, are to follow on their own.
