# collector/unifidrive (kind `unifi_drive`)
See ../README.md for the contract, docs/setup-guide.md §6c for access setup and decision 0096.
A UniFi NAS (UNAS) through the API UniFi Drive's web app uses. Ubiquiti doesn't document it and may change it: every
field may be missing. A UNAS is its own UniFi OS console with its own accounts, apart from the `unifi` collector.
One session per collection: login and logout are the only POSTs. Fixtures: `testdata/unifi_drive/synthetic-unas/`
(hand-written, shaped after answers other projects recorded from real units).

| GET | Raw file | Gives | When |
|---|---|---|---|
| `/proxy/drive/api/v2/systems/device-info` | `device-info.json` | name, model code, versions, NICs (required) | every run |
| `/api/system` | `system.json` | MAC; UniFi OS and Drive updates | every run |
| `/proxy/drive/api/v2/storage` | `storage.json` | pools, RAID groups, disks, SSD cache slots; each pool a `StorageArea` | health due |
| `/proxy/drive/api/v2/drives` | `drives.json` | shared drives as `StorageArea`s | health due |

## Notes
- **Cut at fetch time:** `/api/system` also holds the owner's account, public address and location; `drives` also lists
  personal drives, named after people. Neither reaches a recording.
- An API key can't read `drives` (HTTP 500), so only a username and password are offered.
- While Drive starts, or isn't installed, UniFi OS answers with its web page (200 HTML or a redirect): said as such.
- `drives` refused (401, 403, 404, 500): pools are still reported. Any other failure reports no storage at all, so the last
  reading stays whole.
- Quotas are decimal GB, `-1` = none. A shared drive's path is its NFS export, `/var/nfs/shared/<name>`.
- `configLevel` above `currentLevel` is a plan for when disks are added, not a fault. `healthScore` isn't read: only
  5 = healthy is known.
- A scrub's age is graded only when a schedule is on.
