# collector/storwize (kind `storwize`)
See ../README.md for the contract, docs/setup-guide.md §6f for access setup and decision 0197.
An IBM Storwize over SSH with a user of the Monitor role. Fixture: `testdata/storwize/synthetic-v5000/`, hand-written after IBM's CLI
guide.

Each command's output is `<command>.txt`: `lssystem`, `lsportip` every run; `lsenclosure`, `lsenclosurecanister`, `lsenclosurepsu`,
`lsenclosurebattery`, `lsenclosurestats`, `lsdrive`, `lsarray`, `lsmdiskgrp`, `lsvdisk` when health is due.

## Notes
- `-delim ,`, not the manual's `:`, because MAC and IPv6 addresses hold colons. A line with another number of values is skipped.
- The host key is checked before the login. Old algorithms are allowed, `ssh-dss` isn't.
- `lsenclosurestats` doesn't exist everywhere: then it's a warning, and the health is kept as partly read.
