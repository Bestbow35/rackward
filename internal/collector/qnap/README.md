# collector/qnap — decision 0183
See ../README.md for the contract and docs/setup-guide.md §6d for access setup and the list of requests.
One session per collection: `authLogin.cgi` (the only POST), the reads in `allowed()` with `sid`, `authLogout.cgi`.
XML answers are decoded in `Fetch` into the wire types and kept as JSON (`system.json`, `volumes.json`, `disks.json`,
`pools.json`, `update.json`). Fixtures: `testdata/qnap/5.2/` (synthetic).

- `authPassed` 0 on a read after a good login: the account may not read it (`_missing.txt`; fatal for the system).
- A volume or drive read that fails for now drops the cycle's health (stored items stay). Pools and the update never do.
- Volume and drive status: 0 ready, negative an error, positive unexplained (a warning). Pool status is assumed alike.
