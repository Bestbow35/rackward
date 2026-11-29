# Synthetic TrueNAS backup tasks (M18)

The lab's NAS has snapshot tasks only, so replication, cloud sync and rsync
answers are written by hand from the TrueNAS 25.10 API reference
(`replication.query`, `cloudsync.query`, `rsynctask.query`,
`pool.snapshottask.query`, `pool.dataset.query`). The test reads
`../25.10` and lays these files over it. Not verified on real hardware.

- `tank/media`: replicated (recursive) to a second NAS, last run finished.
- `tank/photos`: cloud sync to a bucket, last job failed.
- `tank/docs`: covered by a pull replication only (it copies *another* NAS
  here), so it counts as unprotected; a recursive snapshot task keeps local
  snapshots of `tank`.
- `tank/scratch`: nothing.
- `.system`, `ix-apps`: TrueNAS's own, never listed.
