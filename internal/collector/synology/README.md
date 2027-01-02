# collector/synology — M12
See ../README.md for the contract, docs/setup-guide.md §6b for access setup and decision 0026.
DSM 7 Web API with a dedicated user (in *administrators* for storage; no folder or app access).
`SYNO.API.Info query` (where each API lives, no login), `SYNO.API.Auth login` (the only POST,
`format=sid`), the reads below as GETs with `_sid`, `logout`. Only `(API, method)` pairs in `allowed()` are sent.
Fixtures: `testdata/synology/7.2/` (synthetic, shaped after py-synologydsm-api's recorded DSM answers).

| API · method | Raw file | Gives | When |
|---|---|---|---|
| `SYNO.API.Info` query | `apis.json` | paths + versions (the newest both sides know is used) | every run |
| `SYNO.DSM.Info` getinfo | `dsm-info.json` | model, serial, DSM version (required) | every run |
| `SYNO.DSM.Network` list | `network.json` | hostname, NICs (MAC), addresses | every run |
| `SYNO.Core.System` info (`type="network"`) | `system-network.json` | physical NICs from `nif` | only when advertised, and the first read yields no usable Ethernet port MAC or lists a bond (it leaves out the ports in it) |
| `SYNO.Core.Network.Bond` list (v1) | `bonds.json` | members of each bond, link state and speed | only when advertised and `SYNO.DSM.Network` lists a bond |
| `SYNO.Core.Package` list | `packages.json` | installed packages → guests of kind `app` (DSM's own left out) | every run |
| `SYNO.Docker.Container` list | `containers.json` | containers → guests; published TCP host ports → service hints | every run, if installed |
| `SYNO.Virtualization.Guest` list | `vms.json` | VMM guests → guests | every run, if installed |
| `SYNO.Storage.CGI.Storage` load_info | `storage.json` | storage pools, volumes, drives; each volume also a `StorageArea` (decision 0046) | health due |
| `SYNO.Core.Share` list (`share_quota`) | `shares.json` | shared folders as `StorageArea`s: `share_quota_used` MiB (btrfs), else unsized. A failure for now (`_shares_failed.txt`) reports no storage; its failure never drops health | health due |
| `SYNO.Backup.Task` list / status | `backup-tasks.json`, `backup-status-<id>.json` | Hyper Backup tasks: last result and time; also a `BackupInfo` with one job per task (M18) | health due, if installed |

## Notes
- Both network views may show only `bond0`. The [DS1019+ example](https://github.com/Bestbow35/rackward/issues/147#issuecomment-8291552666)
  shows how the optional bond list identifies physical ports in `slaves`. Match each unambiguous `ethN`
  to its reported bond by name. Keep any physical MAC read separately. Retain an aggregate MAC only
  for a complete 802.3ad group when both views confirm it on that group alone. Never copy a bond's MAC to a member
  or guess which switch port it uses. If this read is unavailable, the other network views still apply.
- A name in the HTTPS URL may point to a proxy. The collector reports interface identities from DSM and leaves
  cable matching to `internal/correlate`. The optional system view can supply a unique physical `ethN`.
  On DSM with Open vSwitch, both network views must agree on type `ovseth`, ID `ovs_ethN` and a unique
  usable MAC, without a competing `ethN`. The latter becomes the port name and `ovs_ethN` its alias.
  Open vSwitch can report an aggregate as `ovs_bond0` with type `ovsbond`. Keep that interface
  and its IP under the DSM name. Require both the name and type to distinguish it from a bridge
  or VLAN. Bridges, bonds and VLANs do not get a LAN number. The v1 request and
  fields follow [this DSM client](https://github.com/babarot/syno/blob/v0.7.0/internal/dsm/network.go).
  Tests use synthetic responses. A missing or unreadable network view does not discard storage readings.
- A `{"success": false}` answer: 105/160 (no permission) and 102 (not on this NAS) are permanent and go in
  `_missing.txt`. A temporary failure of a health read drops the cycle's health (stored items stay).
- If an authenticated read returns DSM error 119, the collector logs out, discards that session's data and
  repeats the reads once with a fresh login, within the original deadline. Only API discovery is reused.
  A second 119 fails the collection. Authentication failures, transport errors and other DSM errors
  never trigger a new login.
- Errors never include URLs (they carry the session ID); httpx strips them from transport errors.
- Container Manager and Hyper Backup answers are the least certain shapes: both `port_bindings` and
  `profile.port_bindings`, both `task_list` and `tasks`, are accepted.
