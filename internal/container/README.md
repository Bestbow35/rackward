# container — Rackward in its container image (decision 0150)

`Supervisor.Run` is what the image starts (`rackward container`): it runs `serve` as a child, passes a stop on to it, and

- keeps the version that works: `versions/rackward-<checksum>` and `versions/state.json` in the data folder, once it has answered `/healthz` for `Settle`;
- when a different image doesn't get that far, puts the kept version back (`goBack`), with the database's pre-upgrade copy (`store.Restore`) only when that version
  can't read the database as it is;
- first rules out what isn't the version's fault (`notItsFault`).

`StatusOf` is what `/api/about` shows, only under a Supervisor (`RACKWARD_CONTAINER`). `Retry` and `Restore` are `rackward container retry | restore`.
The tests run real processes: copies of the test program with what to do at the end of the file.
