# internal/scheduler — M2 (collectors), M5 (checks)
**Collector loop** (`Scheduler`, `schedule.collectors`, 5 m): one cycle = run all collectors in
parallel (each under `collector_timeout`, panics recovered) → correlate → load stored state → diff →
`store.SaveCycle` (state + events + `collector_run`, one tx) → `Publish(events)` + `Done(cycle)`
(SSE `/api/stream`, M3). Cycles never overlap; `Trigger()` queues one extra cycle (the alert loop's fresh look, a saved source). It doesn't move
the schedule and what it doesn't see isn't counted towards `gone_after_cycles`. `Scan()` (`POST /api/scan`) runs that
many cycles in a row, and they all count.
When `serve` starts before the machine's network is up, sources fail with "network is unreachable": that first cycle is repeated after 5, 10, 20, 40 and
80 s instead of an interval later, until one finds the network.
A cycle cut short by shutdown is discarded, not half-recorded. With `Sources` set (serve, `rackward
cycle`), the collectors come from the sources catalog every cycle (decision 0015), so sources added in the UI
apply without a restart. `rackward cycle` runs one by hand.

**Check loop** (`CheckLoop`, M5, decision 0011): every `Tick` (5 s) run the checks that are due
(`checks.Due`: interval, or `retry` while failing), up to 16 at once. Then one
`store.SaveCheckResults` per round (results + check state + hourly rollups + `service_down/up`
events) → `Publish(events)` + `Done(round)` (SSE `checks`). Disabled checks and checks of gone
devices are set `paused`. Every 30 s a discovery pass (`Discover`, in the background, one at a time)
syncs `services.manual` and probes guests that are new, changed IPs/hints, or weren't probed for
`rescan` (5 min in a guest's first day: its app is usually installed after it's made). `Rediscover` probes all of them now. Hourly: retention (`PruneChecks`). `rackward checks` runs a discovery pass + one round by
hand. `Recheck(ids)` makes checks due on the next tick (the alert loop's fresh look, M6).
With `services.checks: false` (M30) `serve` never
runs the loop: `PauseAll` pauses every stored check once at start (alerts and Home skip paused checks), and turning
checks on again resumes them like re-enabled ones (no `service_up`). `RunCheck` (nil = `checks.Run`) and `Discoverer` (a `Prober`: `*checks.Discoverer`, nil = off) are
swappable: the demo lab (M9) answers both without touching the network.

**Health** (M7, decision 0016) rides on the collector cycle: a collector whose last health read is
`HealthEvery` (`schedule.health`) old, less up to 30 s slack, gets a ctx marked with
`collector.WithHealth`; 0 = every cycle (`rackward cycle`). Each snapshot's items are graded with
`health.Grade(HealthRules)` before correlation.

**Traffic** (decision 0185): `meter` turns the bytes a FortiSwitch's trunk ports counted since the switch started into what went through since earlier
scans (`model.Traffic.Since`), before correlation. Two or three starting points, up to two hours back, in memory only.

**Alerts** (M6): `serve` feeds both loops' saved events to `alert.Loop.Events`, cycles to `CycleDone`, check
rounds to `ChecksDone`; the alert loop calls back `Trigger` and `Recheck` (decision 0013).
