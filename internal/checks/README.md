# internal/checks — M5
Service checks and service discovery (plan §8, decision 0011). **No store access**: the scheduler's
`CheckLoop` loads checks, calls `Run`/`Probe`, and saves results through `internal/store`.

- `Run(ctx, Check) Result`: `tcp` (connect), `http` (GET, redirects not followed, `Expect` = status
  codes/ranges, default 200-499, `Insecure` skips TLS verify), `icmp` (pro-bing; unprivileged first,
  raw socket if refused). Always bounded by the check's timeout. Fresh connection every time, never
  through a proxy.
- `Next(State, Result, now)`: `FailAfter` (3) failures in a row → `WentDown`; one success after
  that → `CameBackUp`. `Due(...)`: a failing, not-yet-down check is retried after `retry` instead of
  the interval. Together they report a stopped service down in about interval + 2×retry.
- `Targets(*diff.State)`: running, present guests with an IPv4 address, plus their collectors'
  port hints (`State.Services`). A device that isn't a guest is a target only for the ports a source names for
  it (`HintsOnly` on its own addresses: a DNS server's port 53 and web UI, M15, decision 0030). A container or host app (a TrueNAS app) with no address of its own but hints is probed on its host's
  addresses at those ports only (`HintsOnly`, decision 0026), and its host, when the host is a target too (a
  Docker VM), skips those ports (`Skip`); its finds carry `Claim` = the host, so a port the host already held moves
  to the container (decision 0029). `Target.Key()` changes when IPs, hints or skipped ports change → probe again.
  A container with neither hints nor an address is no target; Services lists it with the reason
  (`internal/api/unchecked.go`, decision 0125).
  `IPs` are in the order they are preferred: VPN addresses (100.64.0.0/10, or on `tailscale0`, `wg0` and the like) last, as they work only for who is in the VPN; `Probe` reports a port at the first that answers.
- A hint with `Addr` (decision 0143: a cluster app's port, on a node or its load balancer's address) is asked there only; `Claim` is then the device that has the address,
  and its own probe skips the port.
- `Names(*diff.State, Lead)` (`names.go`, decisions 0143, 0169): the domain names that lead to a cluster's apps, one per app and host, and those of a reverse proxy that lead to something
  without a check of its own (`Lead` says what is behind a route; kept with the proxy when that isn't known). `Discoverer.ProbeName` resolves one and asks it, only when
  every address is one's own (`OwnAddresses`: private, or reported by a source); the check loop saves those that answer as services (`store.SaveNames`).
- `InternalIPs(*diff.State)`: addresses on a device's own container / VM plumbing (docker0). Never a target; the check loop deletes services
  found there before (decision 0135). Ports of services removed by hand come in as `Skip`.
- `Discoverer.Probe(ctx, Target)`: TCP connect to `DefaultPorts` (+ hints) on every IP, then for
  each open port HTTPS → HTTP → plain TCP. HTTPS whose cert doesn't verify is `Insecure`. Names are
  `HTTP :<port>` / `SSH` / `TCP :<port>`. Nothing is guessed from a port number.
- `P95`: nearest-rank 95th percentile (rollups).
