# container — Rackward in its container image (decision 0150)

`Supervisor.Run` is what the image starts (`rackward container`): it runs `serve` as a child, passes a stop on to it, and

- keeps the version that works: `versions/rackward-<checksum>` and `versions/state.json` in the data folder, once it has answered `/healthz` for `Settle`;
- when a different image doesn't get that far, puts the kept version back (`goBack`), with the database's pre-upgrade copy (`store.Restore`) only when that version
  can't read the database as it is;
- first rules out what isn't the version's fault (`notItsFault`).

`update.go` (decision 0168) installs a release asked for in the app: with `Updates`, `watch` looks for `RequestFile`, `fetch` downloads and checks the program while Rackward
runs on, and `Run` goes round again with it (`choose`). `State.Installed` is what runs in place of the image's version while the image is the same, `State.Pending` that it
hasn't proved itself. The answer is in `ResultFile`; `internal/actions` writes the one and reads the other. `HelperEnv` tells Rackward whether it may ask.

`StatusOf` is what `/api/about` shows, only under a Supervisor (`RACKWARD_CONTAINER`). `Retry`, `UseImage` and `Restore` are `rackward container retry | image | restore`.
The tests run real processes: copies of the test program with what to do at the end of the file.
