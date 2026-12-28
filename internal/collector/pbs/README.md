# internal/collector/pbs — M18 (decision 0033)
A Proxmox Backup Server, read with an API token that has the **Audit** role (`PBSAPIToken=<id>:<secret>`). GET only,
20 s per call, 4 at a time. Written from the PBS 4 API reference; synthetic fixtures in `testdata/pbs/synthetic-4`
(no PBS in the lab).

| Call | Raw file | Needed |
|---|---|---|
| `/version` | `version.json` | yes (login check) |
| `/admin/datastore` | `admin/datastore.json` | yes |
| `/admin/datastore/<s>/namespace` | `stores/<s>/namespaces.json` | no (root only) |
| `/admin/datastore/<s>/groups[?ns=]` | `stores/<s>/groups[@<ns>].json` | yes |
| `/admin/datastore/<s>/snapshots[?ns=]` | `stores/<s>/snapshots[@<ns>].json`, cut at fetch to each group's newest | no |
| `/status/datastore-usage` | `status/datastore-usage.json` | no |
| `/admin/verify`, `/admin/prune`, `/admin/sync?sync-direction=all`, `/admin/gc` | `admin/*.json` | no |
| `/nodes/localhost/tasks?typefilter=backup&limit=500` | `tasks-backup.json` | no |

Parts that don't answer are listed in `_missing.txt` and as `BackupInfo.Missing`. One `BackupInfo` (kind `pbs`, no
device: the PBS is found on the network by other sources): a copy per group (target `vm/<id>`, `ct/<id>`,
`host/<id>`, name = the group's comment, count, size and verify state of the newest snapshot; a backup task that
failed after the last good copy makes it failed), stores (usage, when the server reckons they are full (`estimated-full-date`, in the past
when they aren't filling up), groups, copies, unverified / failed verification,
last GC), and every verify / prune / sync / GC job. Without `sync-direction=all` PBS lists only the pull jobs; a PBS before 3.3 refuses the
parameter and has only those, so it is asked again without. A sync job with a remote also needs `Remote.Audit` on `/remote` (role RemoteAudit): without it the
server leaves the job out, with no error. PBS knows nothing about what *should* be backed up: that comes
from the Proxmox source.
