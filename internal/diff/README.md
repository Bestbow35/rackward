# internal/diff — M2
`Diff(prev State, res *correlate.Result, Options) (next State, events)`. Pure: no I/O, no clock.
Rules in detail: package doc in `diff.go` and decision 0008.

- Stable IDs: `dev_<hash>` / `lnk_<hash>`. Match order: last correlate ID → serial → guest
  (host + kind + id) → shared MAC. An observed-only record never overwrites a self-reported device.
- `AttachedID` (what a USB device is plugged into) is a stable ID here and in the store. A scan that doesn't find the
  machine keeps the stored one; a change raises no event.
- Debounce: a device/link must be missing `gone_after_cycles` (default 2) consecutive cycles
  before `device_gone` / `link_down`. A cycle with a failed collector (`Options.Failed`) doesn't
  count its devices/links as missing, and neither does one asked for ahead of schedule (`Options.Early`): an alert asks
  for one within seconds, which would use up the debounce. Identical input twice → zero events.
- Deleted guests (`deleted.go`, decisions 0048, 0124, 0151, 0162): a Proxmox VM / LXC, a TrueNAS app or a Docker container its source no longer lists (the source
  answered with at least one, or made sure there are none: `GuestsComplete`; until removed the device is `Unlisted`) is dropped from the state after `GoneAfter` cycles, whatever else still sees its
  address or fails, with the containers inside it (`device_removed`); at once when another guest (other name, no MAC in
  common) has its ID. A source that lists several Docker hosts (Portainer) decides per host: `GuestLists` are the ones whose list is whole, `Unread` the ones that
  didn't answer, which keep their state with everything on them. `State.Removed` keeps its MACs so observed records don't recreate it as a client.
- Joined (`Result.Joined`, decision 0166): a stored device that is part of another one now says nothing: a container's second entry is dropped, a machine's
  kept as gone.
- Gear removed from UniFi or Omada (`deleted.go`, decisions 0128, 0175): a switch, AP or gateway its own controller no longer lists (it answered with
  at least one other; nothing else sees the device; no source of it failed) is `Unlisted`, quietly gone after `GoneAfter` cycles and
  dropped (`device_removed`) once it hasn't been seen for 15 minutes. No `device_gone` / `link_down`, and its MAC isn't remembered.
- Source-reported status changes are immediate: `guest_started/stopped`, `device_up/down`,
  plus `ip_changed`. `link_moved` when a new link takes a named port from a vanished one.
  `wifi_roamed` (`wifi.go`, decision 0053) when a device is on another access point than at the last fresh read (both
  reads known; not on first read or after a failed one); info only, in no alert preset.
- A stored MAC-table link to a port its device doesn't have (`Result.NoSuchPorts`) is dropped quietly (no `link_down`). So is one
  to a device that is on Wi-Fi behind that port (`Result.WiFiBehind`).
- The same cable reported more or less precisely (far port unknown, or the bond instead of the port in it) is not a change. The more precise one stays, unless it names
  an interface without a socket (`IfVirtual`).
  On a full scan an unknown FDB endpoint replaces a previously inferred port. If the learned MAC of a
  confirmed NAS jack expires while the NAS and switch port remain up, the stale inferred link expires
  quietly (decision 0189).
- A port in a bond that was worked out from traffic (decision 0185) stays while the cable is up, also when a cycle only names the bond (`stillThere`). It doesn't once the port or the cable was down.
- A stored MAC-table link counts as seen while its device shares that port with others that cables added by hand join to it (`Result.SharedPorts`).
- A stored link that names a port of a present one, and at the other end the bond instead of the port in it, is that cable once more: dropped quietly (no `link_down`).
- A cable known only from a MAC table stays up while its port is up and in the same bond as another cable to the same place that was seen this cycle (`quiet`): a switch
  can learn an address on any port of a bond. An address that goes to another port of the bond is no `link_moved` (`sameTrunk`). It goes down as usual when its port
  is down or leaves the bond, or when no cable of the bond is seen (issue 93).
  When a UniFi MAC table identifies a whole Synology bond, that link already includes its
  members. Drop earlier MAC-table observations of those members without a link-down event.
- Transient clients (observed-only, no LLDP/LACP link): `device_new` once, otherwise silent.
- `manual_fields` are never overwritten; `source = manual` devices/links never age out. `ReportedName` follows the source also when `name` is
  locked (decision 0142): match on `Names()`, and use `SourceName()` where a name has to prove which device it is.
  `ReportedKind` does the same for a type the user chose (decision 0209): use `SourceKind()` where the kind decides what its source can do with it.
- First cycle on an empty inventory → one `inventory_baseline` event.
- Manual (M8): a `manual/<id>` correlate ID matches stored device `<id>`. A discovered link whose named port a
  manual link took is dropped quietly (no `link_down`). `ManualInput(state)` builds correlate's manual input;
  `State.Suggestions` carries the result's suggestions with stable IDs (not diffed: the store keeps decisions).
- IP conflicts (M16, `conflicts.go`, decision 0031): a countable address (`model.CountableIP`) or management IP that
  two or more devices **seen this cycle and not down** carry → `ip_conflict` at once (subject `ip:<addr>`);
  gone `GoneAfter` cycles in a row (cycles where one of its devices' sources failed don't count) →
  `ip_conflict_cleared`. `State.Conflicts` keeps the open ones. A conflict on the baseline cycle is reported with it.
  An address in `State.VirtualIPs` (decision 0208) is never a conflict, and a management IP change from or to it is no
  `ip_changed`.
- Exposures (M17, `exposures.go`, decision 0032): `exposure.Collect` over the next state each cycle. A new key is
  `exposure_new` only if its source is in `prev.ExposureSources` (a source's first read, the first cycle and the first
  cycle after an upgrade are inventory); gone `GoneAfter` cycles → `exposure_gone`; a removed source's are dropped
  silently. `State.Exposures` / `State.ExposureSources` are stored. `Owner` maps an address to its present device.
- Private networks (`privatenet.go`, decision 0178): carried like routers; `tellMachines` notes which stored device each machine is (address, else a host name only one has). Never a device, never a merge.
- Per-source carrying (`carry.go`): routes, routers and DNS keep a failed source's last items (`failedKeeps`);
  backups, storage and updates also keep them when the source ran without reporting any (`unreportedKeeps`). New
  per-source data uses `carry` with one of these rules. Power and Wi-Fi have their own rules (`Fresh`, see below).
- Backups (M18, `backups.go`, decision 0033): `State.Backups` carried per source (replaced when it reports, kept when it
  ran without reporting or failed, dropped when it's gone); `backup.Assess` judges every protected thing,
  `State.BackupStates` keeps each one's status, since and first seen. `backup_failed`: a job's last run failed and is
  new (per copy on a system without backup jobs, PBS); `backup_missing`: a thing turned missing / stale. Neither on the
  baseline or for a source read for the first time. Backup health items raise no health events any more.
- Updates and versions (M19, `versions.go`, decision 0034): `State.Updates` (what systems say about their own
  updates) carried per source like backups. `State.Versions`: what every present, self-reported device runs
  (`os:<id>`), each container's image + digest (`container:<id>`), each DNS server's version (`app:<id>/<kind>`), with
  since when; a device not read keeps its versions, one gone from the inventory loses them. `version_changed` when a
  fresh read reports another version (or digest), never on first sight or the baseline; subject `version:<key>`.
- Configs (M20, `configs.go`, decision 0035): `State.Configs` holds each config's latest version with its text
  (`ConfigState`: hash, since, checked). A read whose hash differs → `config_changed` (summary with the line count
  and the sections touched; before/after carry both hashes), never on first sight or the baseline; `New` tells
  SaveCycle to keep the version. A config not read this cycle is kept while its device is in the inventory (a gone
  device keeps its last config); one without a device while its source runs. Subject `config:<key>`.
- Health (M7, `health.go`): a device+source with a fresh read (`Result.HealthRead`) gets exactly the
  items read now; others keep theirs. → degraded `health_degraded`; ok/unknown → warning
  `health_warning`; better again `health_ok`; → unknown nothing. `Since` changes with the status.
- When it will be full (`fill.go`, decision 0133): each pool, storage and filesystem read now gets `Health.Full` from the stored days
  (`Options.Fill`), the source's own (`Result.StorageDays`) and this reading. Within `Options.FullWithin` ok becomes warning, and
  goes back only beyond 1.5 times that. `State.StorageDays` hands the source's days to the store.
- VPN tunnels (`vpn.go`, decision 0040): a `vpn` health item the router reports up is `degraded` when bytes went in but
  nothing came out since the last time something arrived (4 min at least, 50 kB), and stays so until bytes arrive.
- `State.Associations()`: who is on which access point. What sources report first, then `ManualWiFi` (decision 0136); `wifi_roamed` looks at reports only.
- Wi-Fi (M23, `wifi.go`, decision 0038): access points' radios and clients carried per source like power; a client
  whose device left the inventory keeps only its MAC. No events.
- Usage (`usage.go`, decision 0156): what machines use, carried like power, no events. `State.UsageByDevice()` is one answer per machine: its own figures first, for a
  container its host's. Health items that yield leave another source's stored item alone (`better`), and "can't tell how full" goes when another source can.
- Power (M21, `power.go`, decision 0036): readings carried per source (a failed source keeps its last; `Fresh` marks this
  cycle's for the rollups). A UPS's `ups` / `battery` health items raise `ups_on_battery` / `ups_on_mains` /
  `ups_low_battery` / `ups_battery_ok` instead of the generic health kinds (`upsEvent`).
- Fine as it is (`accepted.go`, `fineoff.go`, decisions 0141, 0190): `State.AcceptedHealth` holds the user's words by `HealthSubject`; an item in trouble that one covers has `Status` ok and `Was` its real
  status (`Real()`). `AcceptHealth` applies them on load, `health` on what was read now. `OffOnPurpose` is what its source says is off, `SwitchedOff` a machine nothing answers on,
  `QuietSources` the sources that read only such a machine (a USB device counts as the machine it is plugged into).
