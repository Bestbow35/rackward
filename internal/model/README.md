# internal/model — M1
Plain structs shared by every package: Device, Interface, Neighbor, FDBEntry, Address,
Service, Health, Link/Endpoint, Event. No DB or HTTP logic here.

- A collector's `Service` is a **port hint** (M5): discovery confirms it before anything is checked.
  `service_down` / `service_up` events come from the check loop (decision 0011).

- Every discovered record carries `Source`. MACs are normalised to lowercase
  `aa:bb:cc:dd:ee:ff` (`NormalizeMAC`); `UsableMAC` rejects zero/multicast/VRRP MACs and the
  Junos internal `bme0` MAC.
- `Key` / `DeviceKey` are snapshot-local (set by collectors); `ID` / `DeviceID` are set by
  `correlate`.
- `Device.Observed`: the record is another device's view (a controller's client list).
- `Interface.Name` is what links refer to; `Label` is display only, never evidence;
  `Aliases` (ifname, altnames) help resolve neighbours' port IDs.
- `NASPort.Fits` checks the full interface list. A confirmed jack may share its own parent
  bond's MAC when DSM reports the membership. An unrelated interface still conflicts.
- `Endpoint.Interface == ""` means the port is unknown (e.g. a host nobody reports NICs for).
- `SourceManual` (M8): devices / interfaces / links added by hand; events `device_added | device_removed |
  link_added | link_removed`.
- `Health` (M7): kind `disk | pool | storage | backup`, name unique per device and kind, `Status`
  `unknown < ok < warning < degraded` (`Rank`, `Worse`), `Reasons`, facts graded by `internal/health`,
  display-only `Detail`. Events `health_degraded | health_warning | health_ok`, subject
  `health:<device>/<kind>/<name>`.
- `WiFiAP` (M23, decision 0038): an access point's radios (`WiFiRadio`: band `2.4 | 5 | 6`, channel, width, transmit
  power, antenna gain, clients, channel use) and clients (`WiFiClient`: device, MAC, band, channel, signal dBm, noise,
  rates), key `<source>|<device>`. `BandOf` / `BandOfChannel` name a band.
- `Usage` (decision 0156): what a machine uses now (CPU %, cores, load, memory, seconds since its start), key `<source>|<device>`; `Outside` = as the machine it
  runs on sees it. Health kind `restart` (name `system`). `Device.Yields` / `Health.Yields`: a record of the operating system alone; another source's own word counts first.
- `PowerInfo` (M21, decision 0036): a UPS / PDU / plug / server power reading, key `<kind>:<device>/<name>`. Health kinds
  `ups` (Detail `state`), `battery`, `sensor`, `psu`. Events `ups_on_battery | ups_on_mains | ups_low_battery |
  ups_battery_ok`, subject the UPS's health item.
