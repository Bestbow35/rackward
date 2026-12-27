# Synthetic Proxmox Backup Server answers (M18)

Written by hand from the Proxmox Backup Server 4.x API reference
(`/admin/datastore`, `…/groups`, `…/snapshots`, `…/namespace`,
`/status/datastore-usage`, `/admin/verify|prune|sync|gc`,
`/nodes/localhost/tasks`). No PBS in the lab: not verified on hardware.

- Store `main`: `ct/101` (web-01, verified), `vm/102` (media-vm, its newest
  snapshot failed verification), `ct/105` (db-01: the last backup task failed
  after its last good copy), `host/build-01` (proxmox-backup-client).
  Namespace `lab2` holds `ct/101` of another cluster (app-07).
- Store `offsite`: a sync job pulling `main` from a remote, last run failed.
- A sync job pushing `main` to another remote (ok).
- A verify job (ok), a prune job (never ran), GC on both stores.
