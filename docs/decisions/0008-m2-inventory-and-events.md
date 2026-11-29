# 0008 — M2: stable IDs, change events and client churn
Status: accepted
Date: 2026-11-21

## Context
M2 stores the correlated state and turns differences between cycles into events
(plan §4, §7). The plan sketches the tables and lists event kinds, but leaves open
how a device keeps its identity across cycles, what counts as a change, and how to
keep ordinary churn (phones leaving, MACs ageing out) from drowning real changes.

## Decision

### Identity across cycles
- Discovered rows have **stable TEXT IDs** assigned by `internal/diff`: `dev_<hash>`
  from the first strong identifier (serial, guest host+kind+id, lowest MAC). Links get
  `lnk_<hash>` of their two ends. Interfaces are `<device>/<name>`. Diff stays pure and
  testable, and IDs are deterministic.
- A cycle's device is matched to a stored one by its last correlate ID, then serial,
  then guest key, then any shared MAC. Correlate IDs are only hints, because they change
  when a different collector wins a merge.
- An observed-only record (a controller's client entry) proves a device is present, but
  never overwrites one its own API reported. So when Proxmox is down, the Proxmox host doesn't
  turn into a "client".
- Link ends are `device_id` + interface **name**, not an interface FK. An end's port can be
  unknown (`''`), e.g. a host whose NICs nobody reports.

### Events
- Event kinds used: `device_new`, `device_gone`, `device_back`, `device_down`/`device_up`
  (a source reports a device offline/online, e.g. a UniFi AP), `guest_started`/`guest_stopped`,
  `ip_changed` (management IP), `link_up`, `link_down`, `link_moved`, and
  **`inventory_baseline`**. The baseline is emitted once, on the first cycle against an empty
  database, instead of ~140 `device_new`/`link_up` events.
- Status changes the source states explicitly (VM stopped) are events in the same cycle.
  Absence is debounced: `gone_after_cycles` (default 2) consecutive misses. A cycle where
  one of the device's or link's collectors failed doesn't count as a miss.
- **Same cable, different precision is not a change.** If a link is reported with a less
  specific far end (`host ?` instead of `host bond0` while Proxmox is failing), the stored
  link is kept. A more specific report replaces it silently.
- `link_moved`: a new link uses a named port of a stored link that is gone this cycle.
  It is reported at once, because the new link is positive evidence. No separate
  `link_down` is emitted.

### Client churn
- A **client** (kind `client`, only ever observed through a controller) is *transient*
  unless an LLDP/LACP link proves it's infrastructure. This exception covers the NAS,
  which M2 only knows as a UniFi client with an LACP bond.
- Transient clients get `device_new` once, when first seen. They get no gone/back events,
  and their MAC-table links are dropped quietly. Without this, every phone leaving
  wifi or idle PC would be "a change", and the "no change → zero events" check could never
  hold on a real network.

### Manual data
- `manual_fields` lists locked columns. The device upsert SQL keeps the stored value for
  locked columns, whatever the caller sends, and discovery never edits the list
  (`SetManualFields` is the only writer). Devices and links with `source = manual` are never
  aged out.

### CLI additions
- `rackward cycle` runs one cycle into the database and prints its events. `rackward events`
  lists recent ones. They're for checking M2 by hand, until the UI lands in M3.

## Consequences
- In M2, the NAS appears and disappears with its UniFi client entry. It gets real
  device events once the TrueNAS collector reports it (M7).
- Gone devices and down links are kept for history. Transient clients' links are not.
  Pruning old gone clients is left for a later retention job.
- A wired client moving ports produces no `link_moved` (transient). Revisit if users want
  "client X moved to port Y".
