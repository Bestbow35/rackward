# 0013 — M6: alert rules, one message per root cause, recovery and cooldown
Status: accepted
Date: 2026-11-21
Amends: plan §4 (`alert_rule` / `alert` tables), §10 (`/api/alerts` shape)

## Context
M6 asks for rules on event kind plus a device/service filter, shoutrrr targets with a test-send button,
dependency suppression ("walk service → guest → host → uplink port → switch; if an ancestor is down, send
nothing"), a recovery message when the root cause clears, and a cooldown per rule (plan §8, §12). The
Done-when: one stopped service sends one message; a host with ten services going away sends one, not eleven;
recovery sends one.

Two facts from the lab shape the design:
- **Timing.** A stopped service is reported down by its check in about 1–2 minutes (decision 0011). The
  inventory that would explain it (guest stopped, switch port down) only changes on the next collection
  cycle: 5 minutes by default. Walking the graph when `service_down` arrives would see a healthy host.
- **What a dead host looks like.** When the Proxmox host goes away, its own collector fails. Diff then
  keeps its guests as last seen, and doesn't count them missing (decision 0008). The live evidence is
  elsewhere: the switch reports the host's ports down, and every check on the host's guests fails.

## Decision

### Rules and targets live in the config
- `alerts.targets`: name → shoutrrr URL. The URLs hold tokens, so they stay in env vars. They're never
  stored in the DB and never sent to the UI or API: those show the target's name and service (`ntfy`,
  `telegram`) only. Errors from shoutrrr are redacted (the URL and anything URL-shaped is removed) before
  they're logged or stored. At startup each URL's service must be one shoutrrr knows. It isn't initialised
  then, because some services connect while initialising. A full check is the test button.
- `alerts.rules`: `match.kind` (+ optional `match.device` / `match.service` globs; a guest also matches its
  host's name), `notify`, `cooldown` (default 10 m). No rule editor in the UI: the Alerts page shows the
  rules, the targets (with **Send test**) and the history. The plan's API lists only `GET /api/alerts`.
- Kinds: **problems** `service_down guest_stopped device_down device_gone link_down` open an incident and get
  a recovery message. **Notices** `device_new ip_changed link_moved` are one-off messages. Recovery kinds
  (`service_up`…) in a rule are ignored with a warning, because the recovery message is automatic.
  `health_degraded` joins with M7.

### One incident per root cause
1. A matched problem becomes a **pending alert**. Rackward triggers a collection cycle and re-runs every
   check on the same host and its guests (`CheckLoop.Recheck`). The root cause is decided once that cycle
   finished and 15 s passed (re-runs done), or after `collector_timeout + 45 s` at most.
2. **The walk:** subject → its device → (guest) host → (other devices) the uplink towards the router →
   the next switch … → router. The tree is a breadth-first search from the routers over links that are up or
   were seen in the last 24 h. The walk continues only through a device with a single parent. **The topmost
   thing that is down is the root cause.** "Down" means:
   - a service: its check is `down`;
   - a device: not present (`device_gone`), or reported down (`guest_stopped`, `device_down`), or
     **cut off**: every link to its parent is down now. That's either debounced (`status = down`) or because
     a port at one end is reported down right now. A single port down, as with one cable of a bond, doesn't
     count while another link is up. Or **not answering**: every check on it and on its running guests is
     failing, with at least 2 checks, and for a host at least 2 devices with checks, so one guest's crash is
     blamed on that guest, not its host;
   - a link: down now (same test).
3. The alert joins an open incident that **covers** its root (the root, plus the links that cut it off, plus
   a group device). Otherwise, it joins an incident opened in the last 5 minutes under the same **group**: a
   service's device, or a guest's host. A host shutting down cleanly stops its guests one by one before it
   disappears, and that is still one incident. Otherwise it opens a new incident. An alert that isn't the root
   is stored as `suppressed` with `suppressed_by_device_id`. A pending alert whose subject is healthy again
   by then is `dropped`: nothing is sent.
4. The incident's title follows what it learns (e.g. "LXC app stopped" → "pve-01: 2 guests down" →
   "pve-01 unreachable"). If the title changed after the problem message went out, the recovery message
   says what it was first reported as.

### Messages
- The problem message goes out `alerts.group_wait` (30 s) after the incident opened. It goes **once per
  target per incident**, whichever rules matched its alerts. With one target, the host Done-when therefore
  gives exactly one message, even though `link_down` (infra rule) joins the same incident two cycles later.
- **Recovery:** an incident whose roots are all up again is `recovering`. It's resolved when everything it
  took down is back. Targets that got its problem message get one recovery message. If something is still
  down after `alerts.recovery_wait` (10 m), the incident closes anyway, its recovery message lists what's
  still down, and those alerts are decided again on their own (a service that didn't come back with its host
  does get its own message).
- **Cooldown** delays a repeat instead of dropping it: a rule's next problem message about the same thing
  (same incident key) waits until `cooldown` after its last one. If the problem clears first, nothing is
  sent, and its recovery isn't either. A dropped repeat would leave the user believing a service is up after
  its "RESOLVED" message, so dropping is worse. Notices are dropped during a cooldown (a late "new device"
  message is pointless).
- Failed sends are retried twice, a minute apart, then marked `failed`. Each send has a 15 s deadline.

### Immediate rules (critical services) — added 2026-11-21 at the owner's request
A rule with `immediate: true` skips the fresh look and `group_wait`. Its problems are decided and sent in
the same step in which the event is recorded. That's still after the check's 3 failures, so ~1–2 min
after a stop rather than ~2.5–3 min. The walk still runs on the stored state, so an ancestor that is
already known to be down is still the root. A host dying at the same moment can give two messages: the
critical service's, then the host's. The owner accepted this for the services they mark critical. If a
default rule matches the same event, the incident still gets one message per target, pulled forward to
"now". The cooldown still applies. Chosen as a config option (not a per-service UI toggle) so all rules
stay in one place.

### Storage (migration `00006`)
00002's `alert_rule` and `alert` were never written. They're replaced by `incident` (key, title, cause,
roots, covers, state open | recovering | resolved), `alert` (rule **name**, event, subject key, state
pending | root | suppressed | dropped, `suppressed_by_device_id`, recovered_at) and `notification` (target
**name**, problem | recovery | test, queued | sent | failed | cancelled, attempts, error, the text sent).
There's no `alert_rule` table, because rules live in the config, and history keeps the rule's name.

### Code
`internal/alert`: `Graph` (dependency walk), `Rule`, `Loop` (the engine: match → assign → track →
deliver, every 5 s and on every event, cycle and check round), shoutrrr sender. It reads and writes through
`store` methods. The scheduler and check loop feed it events. It gets `Trigger` and `Recheck` hooks, and SSE
gets an `alerts` message. API: `GET /api/alerts`, `GET /api/alerts/{id}`, `POST /api/alerts/test`. CLI:
`rackward alerts [list]`, `rackward alerts test <target>`.

New dependency: `github.com/nicholas-fedor/shoutrrr` **v0.23.0** (2026-11-03). v0.25.0/v0.24.0 were under
14 days old. It adds ~5.4 MB to the binary (15.5 → 20.9 MB), because every notification service is
compiled in.

## Consequences
- A notification takes about check detection (≤ ~105 s) + the fresh look (15–60 s) + `group_wait` (30 s):
  roughly 2.5–3 minutes after a service stops. That's the price of not alerting on stale inventory.
- Grouping by host can fold an unrelated problem on the same host into an incident opened in the last
  5 minutes. It's still listed in that incident (UI and recovery message), but doesn't get its own message.
- A host whose only path to Rackward is through an unmanaged switch has no port evidence. It is found by
  "every check on it and its guests failing". If it has fewer than two checks, its services alert on their
  own.
- Multi-homed devices (two parents) stop the upward walk. They're only "cut off" when every parent link is
  down.
