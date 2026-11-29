# internal/power — M21 (decision 0036)
What the Power page shows, from the stored readings (`diff.PowerState`), the feeds the user typed in, racks, hourly
rollups and settings. `Assess` is pure.

- **Counting:** a device draws its own reading (a server's controller), else the plug or PDU outlet that feeds only it.
  The lab, and each rack, sum the meters (UPS / PDU / plug) nothing upstream in scope measures, plus servers on no
  measured feed: every watt once. A UPS without a watt reading is load × its rated power (the page's setting wins over
  the UPS's), marked estimated.
- **Trees:** what a UPS / PDU / plug powers, with what hangs off the PDUs and plugs on it; for each target the UPSes
  above it.
- **Power cut:** at once (infrastructure on no UPS), at low battery (NUT clients' running guests, then the clients),
  when the battery is empty (the rest on it), with times from the runtime at the current load.
- **History:** hourly lab draw over the last 7 days, the 30-day kWh and average, the month's kWh (× 730.5 h) and cost.
- `Watch` (`watch.go`, the only I/O here): asks every `collector.PowerWatcher` every `power.watch` and calls `Trigger`
  (a cycle) when one's answer changes. It writes nothing.
