# CUPS printers, and USB on the map

Status: approved 2026-12-30
Date: 2026-12-30

## Intent
Add a CUPS server as a source. Each USB printer it manages is a device in Rackward and on the map, joined to the machine it is
plugged into. A network printer Rackward already knows gets its name from CUPS.

What the user asked: "add cups integration to show printers on cups as devices", "USB printer attached to cups shown on map".
They picked a separate connection for USB (approach B). They haven't said why they want it beyond that.

```
 ┌─ srv-01 ───────┐          ┌─ Brother HL-L2350 ────┐
 │ 10.0.0.5     ● │╌╌ USB ╌╌╌│ Idle · toner 60%    ● │
 └────────────────┘          └───────────────────────┘
```

## Goals
- A USB printer is a device with a name, model, location and state, on the map without anyone adding it by hand.
- A dashed line marked "USB" joins it to the physical machine. If that machine goes down, the printer is listed as going with it.
- A network printer Rackward already knows and has no name for gets its name from CUPS. It never appears twice.
- Anyone can set the source up from the guide beside the form.

## Non-goals
- No printing, pausing, cancelling or test pages. No list of jobs: names of documents are private.
- No USB for UPSes yet. The connection must not be printer-only, so they can follow.
- No USB connection by hand.
- No line for a network printer: its cable or Wi-Fi comes from the usual sources.

## Would make it a failure
- USB counted or exported as a network cable anywhere.
- A printer twice on the map, or one shown as offline only because CUPS doesn't know.

## Constraints
- Read-only, through the shared HTTP client. IPP is always a POST, so the guard must allow this one request and nothing else.
- `Parse` stays pure, `correlate` does no I/O, and collectors report without deciding (CONTRIBUTING.md).
- No new dependency.
- CUPS keeps a queue when its printer is unplugged. It may only notice at the next print job.

## Approaches
| | What | Trade-off |
|---|---|---|
| A | A `link` with source `usb` | Reuses drawing and up/down history, but about ten readers of `link` (port export, labels, IPAM, floor plans, metrics, recovery document…) take every link for a network cable. A forgotten exception is silently wrong |
| **B** | **A connection of its own, one field on the device** | **Shows only where we add it. Needs its own line and a rule for outages. No "cable down" event** |
| C | A list on the server's card | Smallest, but the printer isn't a device on the map |

B was picked. It follows decision 0136: Wi-Fi is never in `link` and takes no port.

## Design

### Source `cups`
- Config: `name`, `enabled`, `url` (default port 631), optional `username` / `password`, `insecure`, `ca_file`.
- One request: IPP `CUPS-Get-Printers` (0x4002) as `POST /`, asking only for the attributes listed below. The body is a constant,
  allowed byte for byte with `httpx.AllowBody`. Any other IPP request, a print job included, is refused before it leaves.
- `Fetch` decodes the binary answer into `printers.json` and resolves host names (of the server and of network printers), so
  `Parse` is pure and fixtures go through the usual scrubber. The decoder is our own small one, with limits on sizes.
- Attributes: `printer-name`, `printer-info`, `printer-location`, `printer-make-and-model`, `printer-type`, `printer-state`,
  `printer-state-reasons`, `device-uri`, `marker-names`, `marker-types`, `marker-levels`, `marker-low-levels`. The type tells a waste box,
  which is never "low", from toner.

### Which queues become devices
| `device-uri` | Result |
|---|---|
| `usb://…` | A USB printer, attached to the CUPS host |
| `ipp(s)://` or `dnssd://` with `(USB)` in its service name, or `ipp(s)://` on a loopback address (the `ipp-usb` driver) | The same |
| `ipp`, `ipps`, `http`, `https`, `socket`, `lpd` to an address or a name that resolves | A name for the device with that address. Never a device |
| Classes, remote or discovered queues, PDF and file printers, other `dnssd://` addresses, anything else | Left out |

- A backend may wrap another one: `beh:/1/0/60/usb://…` (CUPS' own error handler) or someone's own `name:/usb://…`. The table is
  applied to the address inside: what follows the wrapper, from the last known scheme with `://`. No wrapper is known by name.
- The serial is the `serial` parameter of a `usb://` address, for example `usb://Brother/HL-0000%20series?serial=X0X000000`.
- Queues with the same USB serial, or without one the same inner address, are one device. The first queue by name gives the
  device its name; the others are listed in its details.
- Name: `printer-info`, else `printer-name`. Kind: `other`. The printer picture already exists and is chosen by name and model.
- Known limit: a printer on USB that is on Wi-Fi too is two devices, unless another source reports the same serial.

### Network printers
CUPS knows only an address for these. Making a device from that would go wrong: devices are matched by address only within one
scan, so a printer that is switched off, or whose source fails once, would get a second device. CUPS would also win from the
controller that really sees the printer, about its kind and whether it is up. A leftover queue would keep a removed printer alive.
So a network queue only gives a name, through the existing `Snapshot.Names`, which never makes a device. It ranks as an announced
name (`NameLease`): a name someone chose stays.

### Finding the host
The source reports the address of the CUPS server (from `url`), not a device, for the same reason. `correlate` looks for the one
device with that address. A machine and the containers that share its
address count as one. If none or several have it in a scan, the last known host stays. If there never was one, the printer is
on the map without a line, and its page says why. A loopback `url` can't identify the machine: a warning asks for the LAN address.

### Attached to
- `model.Device` gets `AttachedIP` (from the source) and `AttachedID` (set by `correlate`), beside the guests' parent fields.
  `ParentID` isn't reused, since some code takes any device with a parent for a guest.
- `correlate` follows a VM or container to its physical host, with the existing `physical()`.
- Stored in one new column on `device`, empty by default. While the source doesn't answer, or its host isn't found, the last value stays.
- API: `attached` on the topology (device, host, type `usb`) and on both devices' detail.

### On the map and the pages
- A USB printer is always on the map, and so is its host when that is known.
- A dashed line in a neutral colour, labelled "USB". Not in the cable count, without speed or port numbers.
- It takes part in the automatic layout, like Wi-Fi does: the printer is placed near its host.
- The side panel and device page say "USB, on srv-01" for the printer, and list "USB devices" for the host.
- New texts go through `t()`. Dutch, German and French can follow.

### State, supplies and outages
- Only for USB printers. Device status: down when CUPS reports `offline-report`, else unknown: an idle queue
  says nothing about whether the printer is on. The queue's own state (idle, printing, stopped) is shown beside it.
  A stopped queue is not down.
- One health item per printer, of a new kind `printer`: a warning for a stopped queue, a reported error or a supply at or under
  its low level; else ok. Supply levels are in its details, and negative levels mean "not known". It is read at every scan.
- What goes down with a host includes what is attached to it, unless that has a network connection of its own, with the reason "attached to", also in alert grouping:
  one message for the host, none for its printer.

### Setting it up
The guide has steps to let only Rackward's address reach CUPS, and how to undo it. It says plainly that CUPS has no
read-only access by address: an address that may list printers may usually print too. Rackward itself refuses to send that.

### Tests
Synthetic fixtures at first, marked as such: USB with a serial, the same behind a wrapper, two queues on one printer, `ipp-usb`, network, PDF, class.
Also: the decoder on cut-off and hostile input, the guard refusing a print job, the host in a VM, the host missing for one scan
(no second device, the line stays), a network queue that never makes a device, the outage rule, and USB missing from the port export and the cable count. The demo lab gets a USB printer.

## To check on a real CUPS
The documentation is silent on these. A real answer decides them before the fixtures are final:
- whether the serial is always in a `usb://` address (seen on one real printer, behind a wrapper: `usb://Make/Model?serial=…`; the collector reads it);
- whether CUPS accepts a request addressed by IP without a `ServerAlias`: yes, in a container and on a real server;
- which reasons it reports when a USB printer is off (one real queue, behind a wrapper: idle, no reasons. A job sent then ended as completed within seconds, also without reasons; the page came out, so something had switched the printer on, probably the wrapper. `offline` not seen on a real printer);
- whether `ipp-usb` queues are recognised by `(USB)` or a loopback address.

## Left to the builder
File layout, names of internal types, exact colours, wording of texts, the numbers of the migration and the decision record.
