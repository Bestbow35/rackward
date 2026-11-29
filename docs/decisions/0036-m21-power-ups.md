# 0036 — M21: power and UPS
Status: accepted
Date: 2026-11-26
Amends: 0016 (four health kinds), 0013 (two problem kinds with their recoveries), 0019 ("UPS battery charge/load isn't
read"), 0022 (M21's checklist: "Redfish/IPMI", PDUs); continues past M13–M20 while their live checks wait (owner's
call, 2026-11-26: "build m21" with M20 still 🟨)

## Context
M21: NUT (and APC via NUT/SNMP): load, runtime, battery, on-battery / low-battery events; smart plugs (Shelly, Tasmota)
and PDUs (SNMP); Redfish/IPMI watts, temperatures, fans; watts per device / rack / lab, cost per month (price in
settings), hourly rollups only (principle 6); a "power cut" view: what each UPS powers (rack items), runtime, the order
things shut down. Done-when: pulling a UPS's mains raises `ups_on_battery` once, the page shows runtime and what's on it.

Found while designing (live lab, 2026-11-26):
- The lab has an **APC Smart-UPS X 3000 with an AP9630 network card** (it was a UniFi client, `American Power
  Conversion Corp`, and a `ups` rack item linked to it). It answers **SNMP v1/v2c with the factory community** and serves
  **PowerNet-MIB only** (no RFC 1628 UPS-MIB). A full `upsBasic` walk takes ~8 s on the card; ~28 scalars by GET take
  well under a second. Its firmware reports **load %** but not watts (`upsAdvOutputActivePower` is missing) and no rated
  power. Its `sysName` is the factory "Unknown". `sysDescr` carries the card's serial.
- No NUT server, PDU or smart plug in the lab (an `espressif` client answers neither Shelly nor Tasmota).
- The R740xd2's **iDRAC** answers Redfish (service root open, everything else needs an account); no read-only account
  exists yet.
- A collection cycle is 5 minutes: too slow to notice a power cut.
- `device_bmc` is set by the user only (0019); a Redfish system's `SerialNumber` on Dell is the board's, not the
  service tag TrueNAS reports, and two serials that differ veto a merge (correlate).

## Decision
- **One shape** (`model.PowerInfo`, `Snapshot.Power`): a UPS, PDU, plug or a server's own reading: watts (when measured),
  rated watts, energy counter, volts, amps, relay; for a UPS its state (`online | on_battery | bypass | off`), the
  device's own flags, low battery, replace battery, overload, charge, load, runtime, the runtime at which it signals low
  battery, time on battery, battery temperature, self-test, NUT clients, outlets / outlet groups. Read **every cycle**;
  carried per source like updates (a failed source keeps its last, marked by `read_at`).
- **The UPS's state is two health items** (new kinds `ups` and `battery`, plus `sensor` and `psu` for servers): the output
  is degraded on battery (Detail `state = on_battery`), the battery degraded when low, a warning when it needs
  replacing or failed its self-test. Collectors list the UPS in `HealthRead` every cycle. Diff raises **`ups_on_battery`
  / `ups_on_mains`** and **`ups_low_battery` / `ups_battery_ok`** for them instead of `health_degraded` / `health_ok`;
  the subject is the item's (`health:<device>/ups/<name>`), so the alert engine's walk, incident, one-message and
  recovery logic apply unchanged (problem kinds `ups_on_battery`, `ups_low_battery`; a **Power cuts** preset, on by
  default). Grading is unchanged (thresholds don't apply to these kinds).
- **The UPS watch** (`power.watch`, default 30 s, `internal/power.Watch`): collectors that read UPSes implement
  `collector.PowerWatcher` (one cheap read: SNMP a GET of four OIDs, NUT `GET VAR ups.status`). A changed answer
  **starts a collection cycle at once**; the cycle reads the UPS fully and diff raises the event. The watch writes
  nothing. A source that answers "nothing to watch" (an SNMP switch) is asked again after 10 minutes.
- **Sources** (forms, guides, setup guide §14g, category *Power*):
  - **SNMP** (existing kind): an agent that answers the APC UPS, APC rPDU2 or RFC 1628 UPS-MIB probe GET is read with
    GETs (scalars) and walks (outlet tables). APC: `upsBasic/Adv/HighPrec` (state from `upsBasicOutputStatus` + the
    64 state flags), outlet groups. UPS-MIB: output source, battery status, runtime, per-line volts / watts / load,
    alarms (battery bad, overload), rated power. rPDU2: total watts, energy, switched + metered outlets. The UPS's serial
    becomes the device's (the same UPS over NUT merges with it); an APC card's default sysName "Unknown" is dropped.
  - **`nut`**: upsd on 3493, **no login**; only `LIST UPS`, `LIST VAR`, `LIST CLIENT`, `GET VAR`, `LOGOUT` can be sent
    (allow-list in code). Each UPS is a device (`ups/<name>`, vendor, model, serial); `device.type = pdu` is a PDU.
  - **`smartplug`**: one plug per source. Shelly Gen1 (`/shelly`, `/status`, basic auth) and Gen2+ (`/rpc/Shelly.GetDeviceInfo`,
    `/rpc/Shelly.GetStatus`, digest auth), Tasmota (exactly `cm?cmnd=Status 0`, its password in the query as Tasmota
    wants). Plugs have no read-only account: the guide says so.
  - **`redfish`**: GET with basic auth (no session POST), a read-only account. Systems (power state, model, host name,
    NIC MACs), every chassis's `Power` (consumed watts, PSUs) and `Thermal` (temperatures with thresholds, fans), or
    `EnvironmentMetrics.PowerWatts` on newer BMCs. **No serial** is reported (it would veto merges); the server merges by
    its NICs' MACs. **IPMI over LAN isn't built**: RMCP+ is a binary protocol needing a new dependency, and every BMC
    a homelab buys today (iDRAC 7+, iLO 4+, Supermicro X10+, ASRock Rack, OpenBMC) speaks Redfish. The BMC itself is not
    reported as a device and `device_bmc` stays the user's.
- **What feeds what is the user's** (`power_feed`, migration `00029`; written only by `PUT /api/power/feeds`): a device,
  or a rack item not linked to one, on a UPS / PDU / plug reading, at an outlet if known (a linked rack item is stored as
  its device; a dual-PSU server has two rows). Nothing can discover a power cable; discovery never writes it.
- **Counting** (`internal/power.Assess`, pure): a device draws its own reading (Redfish), else the plug or PDU outlet
  that feeds only it. The lab (and each rack) is the sum of meters nothing upstream in scope measures, plus servers on
  no measured feed: **each watt once**. A UPS without a watt reading is **load × rated power** (the UPS's, or one typed on
  the page), shown with ≈.
- **History**: `power_rollup` per reading and hour (samples, sum and max of watts, sum of load %), added by SaveCycle from
  fresh reads only, pruned with check rollups (1 year). The lab's hourly draw, the 30-day kWh and the monthly cost
  (`30-day average W × 730.5 h × price`) are computed at read time with today's counting rule. **Price and currency** in
  `power:` (config) and on the page (the `setting` table wins once used).
- **Power cut view** per UPS: at once (infrastructure on no UPS), at low battery (`runtime − low-battery runtime`: the
  NUT clients' running guests first, then the clients), when the battery is empty (everything else on it), with time
  estimates at the current load. A UPS nothing watches says that everything on it just loses power.
- **API / UI**: `GET /api/power`, `PUT /api/power/settings` (price, currency, rated watts per UPS), `PUT /api/power/feeds`;
  Monitoring → **Power** (UPS cards: state, battery, runtime, load / watts, mains volts, self-test, what's on it, the
  power cut; PDUs, plugs, servers; who draws what; racks; a 7-day hourly chart; the price). A **Power** card on the
  device page; the Health page shows the new kinds.
- **Demo**: a UPS on NUT-like data (mains gone 2:00–3:00 each period, battery low from 2:30), a metered PDU on it, a
  Shelly-like plug under the desk switch (off while it has no power), pve-01's controller reading; its feeds are seeded
  once on a fresh demo database.

## Consequences
- A power cut is recorded within ~30 s + one cycle (the watch's interval plus the triggered cycle), not 5 minutes;
  every 30 s each UPS source gets one small request.
- Watts for a UPS that reports only load are an estimate until its rated power is known.
- Feeds must be typed in; until then the page lists the UPS's state and runtime, but not what it powers, and totals count
  servers and plugs separately from the UPS (they may overlap).
- History uses today's feeds: changing what a UPS powers re-counts past hours.
- Live: the APC UPS over SNMP (recorded, scrubbed). NUT, rPDU2, UPS-MIB, Shelly, Tasmota and Redfish are written from
  their docs and schemas (synthetic fixtures; NUT, plugs and Redfish also checked against fakes over the network).
- The APC card's factory SNMP community is a write community on many firmware versions; the guide says to set a
  read-only one.
