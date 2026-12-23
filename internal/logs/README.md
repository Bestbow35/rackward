# internal/logs — log catalog (decision 0021)
Fills `log_entry` (through `store.SaveLogs` only) from every feed, and puts entries on devices. Raises one event
kind, `login_failures` (decision 0081).

- `Writer`: the one way in. `Record` queues without blocking (API audit trail, syslog); `Save` resolves devices,
  stores and publishes synchronously (event mirror, source reads). Batches of ≤ 500 every second; a full queue
  (20,000) drops and counts. `Refresh` after a cycle re-reads the inventory for the `Resolver`.
- `Resolver`: device of an entry by guest (host + `GuestID`), then `HostIP`, then host name (and short name);
  names or addresses two devices share are ignored.
- `Loop`: copies events into the log (`FromEvent`, cursor = `max(event_id)`), reads every `collector.LogReader`
  every `Interval` (first read after the first cycle, from `LatestLog` or `Backfill` ago, 2 min overlap), adds
  source failing/recovered entries, raises `port_flapping` (6 port up/downs in 30 min), `source_failing` (3 failed scans in a row) and `source_answers` events (0122, `raise.go`), prunes hourly. Every 30 s
  (`logins.go`, decision 0081): an address with 5 failed logins in 10 min (`store.FailedLogins`, by when they
  happened) raises a `login_failures` event through `store.SaveEventsOnce` (once an hour per address), published
  with `Publish`.
- `Listener`: syslog over UDP + TCP (octet counting or newlines), allow list, per-sender token bucket, debug
  lines dropped unless `KeepDebug`.
- `logparse/`: pure — `ParseSyslog` (RFC 5424, RFC 3164, RFC 3339-in-BSD), `Message.Entry`, `Classify(app, line)`
  (sshd, sudo, su, console login, Proxmox web auth, NIC/bond link state, RouterOS-style logins and links,
  iptables, OOM, segfault, failed units, SMART, generic sign-in phrases). Collectors may import it; it imports
  only `model`.
- Tests: `logs_test.go` (listener over real sockets, resolver, loop against a real store), `logparse_test.go`.
