# collector/proxmox
See ../README.md for the contract and docs/setup-guide.md §2 for setting up access
(PVEAuditor token, read-only). GET only. M1: inventory. M5: guest IPs + port hints. M7 adds disks, SMART,
storage and backups.

## Endpoints (verified on PVE 9.2.21)
| Call | Raw file | Gives |
|---|---|---|
| `/version` | `version.json` | PVE version |
| `/cluster/status` | `cluster/status.json` | node IPs (the node's mgmt IP) |
| `/nodes` | `nodes.json` | nodes + online status (offline nodes: no further calls). No node online, or a guest on an online node with no name and an unknown state (Proxmox restarting its services), fails the read: nothing changes |
| `/cluster/resources?type=vm` | `cluster/resources.json` | every VM/LXC: node, vmid, name, status, template |
| `/nodes/<n>/qemu`; `/nodes/<n>/qemu/<vmid>/status/current` of a VM locked by `backup` (decision 0140, optional) | `nodes/<n>/qemu.json`; `nodes/<n>/qemu/<vmid>/status.json` | a VM that is off but started paused by its backup (`prelaunch`), or stopped since the cluster last heard, is stopped |
| `/nodes/<n>/network` | `nodes/<n>/network.json` | NICs, bonds (`slaves`), bridges (`bridge_ports`), VLANs, addresses, `altnames` |
| `/nodes/<n>/{qemu,lxc}/<vmid>/config` | `nodes/<n>/<type>/<vmid>/config.json` | `netN` lines → guest NIC MAC, bridge, VLAN tag |
| `/nodes/<n>/lxc/<vmid>/interfaces` (running LXC, M5) | `nodes/<n>/lxc/<vmid>/interfaces.json` | the container's IPs (on the NIC with the same MAC) |
| `/nodes/<n>/qemu/<vmid>/agent/network-get-interfaces` (running VM with `agent` on, M5) | `nodes/<n>/qemu/<vmid>/agent-interfaces.json` | the VM's IPs, if the guest agent runs in it |
| health (M7, when due) `/nodes/<n>/disks/list`, `/disks/smart?disk=`, `/disks/zfs[/<pool>]`, `/storage`, `/tasks?typefilter=vzdump`, `/time`; `/cluster/backup`, `/cluster/backup-info/not-backed-up` | `nodes/<n>/disks/list.json`, `disks/smart/<dev>.json`, `disks/zfs.json`, `disks/zfs/<pool>.json`, `storage.json`, `tasks-vzdump.json`, `time.json`; `cluster/backup.json`, `cluster/not-backed-up.json` | disks (SMART verdict, wearout, temperature, bad sectors), ZFS pools (state, scrub, vdev errors), storage usage/active, backup runs, node timezone |
| storage history (decision 0133, with health, once a day, at most 40 storages) `/nodes/<n>/storage/<s>/rrddata?timeframe=month&cf=AVERAGE` | `nodes/<n>/rrd/<s>.json` (**cut at fetch** to the last point of each day) | `StorageDays`: how full each storage was; one that fails is skipped |
| backups (M18, with health) `/nodes/<n>/tasks/<upid>/log` of the 6 newest finished vzdump tasks | `nodes/<n>/vzdump-runs/<start>.json` (**summarised at fetch**: per guest VMID, type, name, times, ok / error without the command line, size) | `BackupInfo` per node: jobs (coverage from `all` / `vmid` / `exclude` / `pool` + not-backed-up), each guest's newest copy (only under its current name: VMIDs get reused), what to protect (decision 0033) |
| updates (M19, with health) `/nodes/<n>/apt/update` (optional: a refusal is a warning) | `nodes/<n>/apt-update.json` | `UpdateInfo` per node: Proxmox VE's newer version (`pve-manager`), pending package count (decision 0034) |
Guest configs are fetched four at a time. One that fails becomes a warning, not an error. A failed
interfaces/agent call is only logged at debug (HTTP 500 = no agent in the VM: common).

## Notes
- **Health (M7, decision 0016)** runs alongside the guest reads with its own deadline (3 s before the
  collector's) and 40 s per call (`/storage` can take ~20 s). If it runs late only health is skipped
  (`_health_missing.txt` → a warning). A node's health counts as read when its disk list, pools,
  storage, tasks and time all answered; one SMART or pool-detail read failing only loses that detail.
- Backups: one item per node (`vzdump`) from the newest finished run (tasks don't name their job).
  A task for one guest counts as a job's run when a job selects just that guest. If it failed before
  its log named the guest (storage didn't activate), the task's VMID and status stand in.
- zpool scrub times are local to the node: parsed in `/nodes/<n>/time`'s timezone.
- ZFS leaf names (by-id, they hold the serial) are scrubbed as serials; vdev names aren't.
- **NIC MACs**: the network API has no MAC field. They come from systemd's `enx<mac>`
  altname (listed on PVE 9.2). NICs without one have no MAC; it is never guessed
  (decision 0006). Bonds and bridges have no MAC either: correlation links LACP to the bond
  through its member's MAC.
- Templates are skipped. A guest's parent is its node; guests are never physical devices.
- Guest IPs (M5): running containers' `interfaces`, running VMs' guest agent (only when the config has
  `agent` on), and static `ip=` in an LXC's `netN`. Loopback and link-local are dropped.
- Port hints (M5, decision 0011): URLs in a guest's notes that name a port or an IP host become
  `Service{Port, Protocol: http|https}` hints. Only those `scheme:port` pairs are read (the wire type
  keeps nothing else of the notes). Discovery confirms them on the guest's real IP before checking.

## Config history (M20, decision 0035)
`config.go`: every guest config Fetch reads anyway becomes a `model.ConfigFile` (*VM config* / *Container config*):
`key: value` sorted, without `digest`, secrets masked (Proxmox already hides `cipassword`). Scrubbed fixtures keep
only the fields the wire type has.
