# cups

Reads the printers of a CUPS server. A printer on USB is a device, plugged into the server; a network printer is never one:
CUPS only gives a name to whatever has its address.

One request: IPP `CUPS-Get-Printers` (0x4002) as `POST /`, a constant that the read-only guard allows byte for byte, so
nothing else (a print job included) can be sent. Jobs are never read. It is kept, with the addresses looked up, as
`printers.json`; the `device-uri` itself is not kept.

Quirks:
- `printer-state` says nothing about whether the printer is on: an idle queue stays idle when the cable is out. Only an
  `offline` reason makes a printer down, and it is a warning too.
- A USB printer is recognised by `usb://` (also behind a wrapping backend), or for `ipp-usb` by `(USB)` in its service name
  or a loopback address.
- `ipp-usb` printers on a loopback address are told apart by their local port only, so two that swap ports swap places.
- Where a printer is (`location`) is in its health item's details: the first queue by name that has one.
- Health is read at every scan: it comes with the same answer.
- A path in the address is kept, for a proxy in front; CUPS itself answers on any path. Behind a proxy on another machine, a USB
  printer is drawn on that machine: the server's address is looked up from the name.
