# collector/msa (kind `msa`)
See ../README.md for the contract, docs/setup-guide.md §6e for access setup and decision 0197.
An HP P2000 G3 / MSA over the XML API of a management port. Fixture: `testdata/msa/synthetic-p2000-g3/`, hand-written after HP's CLI
reference guide.

`GET /api/login/<hash of user_password>` (MD5, then SHA-256), `GET /api/show/<command>` with the `sessionKey` header, `GET /api/exit`.
Each command's answer is `<command>.xml`: `system`, `network-parameters`, `versions` every run; `controllers`, `enclosures`, `vdisks`,
`disks`, `volumes`, `power-supplies`, `fans`, `sensor-status`, `ports` when health is due.

## Notes
- This API writes with GET: `OnlyPaths` is what keeps the collector read-only on our side.
- The login's hash must never reach an error or a log.
- Sizes are 512-byte blocks. Voltages are reported only when wrong; a host port only when something is plugged in.
