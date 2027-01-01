# 0206 — Where the records and the network disagree

Status: accepted
Date: 2027-01-01
Amends: 0199 (address records)

## Context
A record (0199) is shown next to what was found on its address, in small print: "written down for lock-01", "seen now". In a
list of a few hundred addresses nobody finds that, and a record whose device moved or was deleted says nothing at all.
From discussion 86.

## Decision
- **An address is "to check" for one reason, the first that fits:** another device or MAC address is on it than was written down;
  it is planned and in use; its device moved; its device isn't in the inventory any more; its device hasn't been seen for 30 days.
- **It is worked out each time the page is computed.** Nothing is stored, so a line goes away by itself once the two agree.
  A scan still never changes a record.
- **What can't be told is left alone.** A record without a device or MAC address is about whoever is there. An address
  nothing was ever seen on is what records are for. A device whose source can't be read stays as it was. Another device on an
  address DHCP hands out is how DHCP works, unless the address was planned.
- **A device that is switched off does show up, after 30 days.** Rackward can't tell it from one that was taken away. Marked *Fine when
  it's off* on its page (0190) it never does. The page says so above the list. What the network hangs on can't be marked (0190): a
  switch, a router, an access point.
- **A device added by hand has never been seen** (0017), so it can't be away for 30 days and isn't a sign that a planned address is in
  use. A source that finds the same machine adds a device of its own, which isn't merged with it: a record follows the one it names. So
  one that names the device added by hand stays quiet, also when a source did read that machine once and no longer does.
- **"Moved" needs the log.** Many sources report one of a device's several addresses, so an address missing from what
  it reports proves nothing, and neither does another main address: most devices keep the old one too. It counts when the log
  saw the device's main address change from this one after the record was made, and the device doesn't have it any more.
- **A virtual IP** (0208) is only ever "planned, and in use": moving between devices is what it is for.
- **An IP conflict stays an IP conflict** (0031) and isn't said twice. Its line now says who the address was written down for.
- **On the page:** a filter *To check* and its count at the top, both only when there is something; one sentence under the
  address' name, with *Mark as in use* or *Change the record*. The form saves by itself (0075), so it opens with
  the record as it is and offers what was found one click away.
- **An address nobody wrote anything about isn't a disagreement.** Those have a filter of their own, *Not written down*.
- **People only.** Programs keep getting a record's name and status.

## Not done, and why
- **Alerts.** First the list has to prove quiet. An alert also has to remember when it began.
- **"Fine as it is" for a line.** It would have to be stored. Changing the record settles every kind: a record without a
  device says that whoever is there is fine.
- **A setting for the 30 days.**

## Consequences
- A device renamed, or known by another interface than was written down, is still the same device.
- A device whose source was removed counts as not seen 30 days later.
