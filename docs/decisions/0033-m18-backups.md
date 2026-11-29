# 0033 — M18: backups
Status: accepted
Date: 2026-11-26
Amends: 0016 (backup health items stop raising health events), 0026 (Hyper Backup tasks are backup jobs too),
0013 (two notice kinds); continues past M13–M17 while their live checks wait (owner's call: "keep building")

## Context
M18: Proxmox Backup Server (datastores, last backup per guest, verify jobs, prune, usage); TrueNAS replication + cloud
sync; Synology Hyper Backup (M12); restic/Borg via a status file or REST server; "unprotected": every guest / dataset
without a recent backup; `backup_missing`, `backup_failed`. Done-when: a guest with no backup is flagged; a failed job
raises one alert.

Found while designing (live lab, 2026-11-26):
- The lab backs up with one vzdump job (`all`, weekly, to an NFS storage on the NAS). No PBS. The NAS has three
  snapshot tasks (not recursive, on the pool roots) and no replication, cloud sync or rsync task.
- **A PVEAuditor token can't list a storage's backup files**: `/storage/<s>/content` answers an empty list (Proxmox
  wants `VM.Backup` or `Datastore.AllocateSpace`, neither read-only). It does read vzdump **task logs**, which name
  every guest's result (`Starting Backup of VM 117 (qemu)`, `ERROR: Backup of VM 117 failed - …`, `Backup finished
  at …` in node time). A failed VM's error line carries its whole kvm command line (MACs, UUIDs).
- VMIDs get reused: the lab's ct/108 (rackward) has an old copy of the deleted ct/108 (jackett); vm/111 (Plex) is gone
  and 111 is now a container. Copies record the guest's name (log `CT Name:` / PBS's comment = Proxmox's notes
  template, `{{guestname}}` by default).
- Proxmox tasks don't name the job that started them (0016).
- TrueNAS's Read-only Administrator key reads `replication.query`, `cloudsync.query`, `rsynctask.query`,
  `pool.snapshottask.query`, `pool.dataset.query`.
- restic's REST server and Borg repositories hold only encrypted data: reading anything meaningful needs the
  repository password, which is the backups' key.

## Decision
- **Model** (`model/backup.go`): each source reports `BackupInfo` per system (`Snapshot.Backups`): `Jobs` (backup,
  replication, cloudsync, snapshot, verify, prune, gc, sync; schedule, last run / status / error / success, next run,
  what failed), `Copies` (the newest copy of each thing it holds: `vm/<id>`, `ct/<id>` as PBS names them,
  `host/<name>`, `dataset/<pool/name>`, `path/…`), `Protect` (what should have a copy, with whether an enabled job
  covers it and that job's last run), `Stores` (PBS datastores). Read with health (`schedule.health`); a run that
  doesn't read them reports none and diff keeps the last (also on failure); a source no longer configured loses them.
- **Sources**: Proxmox: jobs from `/cluster/backup` (`all`, `vmid`, `exclude`, `pool` + `not-backed-up`), the logs of
  the node's 6 newest finished vzdump tasks **summarised at fetch** (`vzdump-runs/<start>.json`: per guest VMID,
  type, name, times, ok/error with the command line cut out, size); the scheduled runs' result goes on the job when the
  node has exactly one, else on a "vzdump runs on <node>" entry. A copy is the guest's only under its current name.
  TrueNAS: the five queries above (all or nothing); protect = each pool's direct children (or the pool itself without
  any), never TrueNAS's own (`.system`, `ix-*`); covered by an enabled push replication / cloud sync / rsync, local
  only with an enabled snapshot task (recursive for children). Synology: Hyper Backup tasks as jobs. New **`pbs`**
  collector (Audit role, GET only): datastores + usage, namespaces, groups, each group's newest snapshot (cut at fetch)
  with its verify state, verify / prune / sync / GC jobs, failed backup tasks after the last good copy. New
  **`backup_status`** collector: a JSON file over HTTP(S) or `file://`: `restic snapshots --json`, `borg list|info
  --json`, or `{"rackward_backup_status": 1, "jobs": […]}` for a script that wants to report failures. **No REST-server
  reading** (it needs the repository password).
- **`internal/backup`** (pure, model only): `Assess` pairs protected things with copies: a guest counts copies from
  any system by device (same snapshot) or target + name (a PBS copy of `ct/101` named like the guest; names required
  when two clusters share a VMID); a dataset only its own NAS's. Status: `failed` (the newest attempt failed after the
  last good copy, or the newest copy failed verification) › `ok` (good copy within `health.backup_max_age`) › `stale` ›
  `missing` (in a job whose last run passed it by, or in no job) / `pending` (in a job, new: seen less than max age, no
  run since) › `local` (snapshots on the same pool only). Copies nothing claims are listed as others (hosts, old guests).
- **Events** (diff `backups.go`, never on the baseline or for a source read for the first time): `backup_failed` when a
  job's last run is failed and new (another run, or it was fine before); on a system without backup jobs (PBS) per
  copy. `backup_missing` when a protected thing turns missing or stale (not from failed). Both **notices**; a *Backups*
  preset (both) is on by default. State per thing in `backup_state` (status, since, first seen), reports in
  `backup_info` (migration `00026`). **Backup health items no longer raise health events** (they'd double
  `backup_failed`); they stay on the Health page.
- **`GET /api/backups`** + Monitoring → **Backups**: things needing a look first (with every copy on a click), jobs,
  datastores (graded with the storage thresholds, verify failures, GC), other copies, parts not read.
- **Demo**: vzdump job (win-test excluded: a standing "no backup"), a run failing for media-01 each period, NAS
  replication / cloud sync / local snapshots.

## Consequences
- Proxmox backups refresh every `schedule.health` (15 min) and look back 6 runs: a guest last backed up longer ago
  than that shows no copy (it's stale anyway with weekly jobs and the 8-day default).
- With two or more vzdump jobs on a node, their runs are reported together (tasks don't name the job).
- A manual "Backup now" of one guest updates its copy but raises no `backup_failed` (the job event covers scheduled
  runs only); its failure shows on the page.
- `backup_max_age` is global: a monthly job reads stale after 8 days unless the threshold is raised.
- PBS, TrueNAS replication / cloud sync, Hyper Backup jobs and status files are on synthetic fixtures (the lab has
  none); Proxmox per-guest copies and TrueNAS snapshot tasks are from the lab.
- Restic and Borg list only what worked: a failing script shows as its copy ageing, unless it writes Rackward's format.
- The fixture leak check's `allow` list now also covers addresses (Docker's default `172.17.0.1` turned up in a lab
  capture and collides with the synthetic Unraid fixture).
