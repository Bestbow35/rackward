# internal/alert — M6
Rules, dependency suppression and notifications (plan §8, decision 0013). Reads and writes only
through `store` methods (`Store` interface); the scheduler and check loop feed it.

- `Rule` (from `alerts.rules`): event kinds + optional device/service globs → target names. Problem kinds
  (`service_down guest_stopped device_down device_gone link_down`) open incidents with a recovery message;
  notice kinds (`device_new ip_changed link_moved ip_conflict ip_conflict_cleared own_blocked own_unblocked exposure_new exposure_gone backup_failed backup_missing restore_test_due version_changed config_changed warranty_ending wifi_roamed login_failures port_up port_down port_speed port_flapping source_failing source_answers update_available security_issue`) are one-off messages.
- `Graph` (`graph.go`): the stored inventory as dependencies. `chain` = subject → device → (guest) host, or (USB device, `attachedTo`) its machine →
  uplink towards the router (BFS from routers, single parent only) → … `Check(key)` says whether a thing is
  down now: service check down; device gone / reported down / **cut off** (every link to its parent down,
  debounced or a port reported down now) / **not answering** (all its and its running guests' checks, and those of what runs in them,
  failing, ≥ 2 checks, a host in ≥ 2 places: itself or a guest with all that runs in it) / **probably down** (`darkBehind`); link down. Ports added by hand have no state and never count as down. `Root(key)` = topmost down thing in the chain.
- Events come from the store, not from the `Publish` call (that only wakes the loop): `Begin` sets the cursor (setting
  `alerts.last_event`) before discovery starts, `AddAlertsThrough` saves the alerts and the cursor in one transaction. An
  event survives a failed write or a restart; events older than a day are skipped (decision 0131).
- `Loop` (`engine.go`), one `Step` per event/cycle/check round and every 5 s:
  1. match → pending `alert` rows; ask for a cycle (`Trigger`) and re-run the host's checks (`Recheck`);
  2. assign (after the fresh cycle + 15 s, at most `CycleWait`): root cause → join an incident that covers
     it, or one opened < 5 min ago under the same group (service's device / guest's host) or anywhere below the root, or open one;
     a subject that is healthy again is dropped; one on a guest its system no longer lists (`Graph.Unlisted`, decision 0124)
     waits up to 5 min, asking for cycles, and is dropped once the guest is removed;
  3. track: roots up → `recovering`; everything back (or `RecoveryWait`) → `resolved` + one recovery
     message per target that got the problem message; what's still down is re-alerted on its own;
  4. deliver: problem messages `GroupWait` after the incident opened, once per target; a rule's cooldown
     postpones (never drops) a repeat; 15 s per attempt, tried again after 1, 1, 2, 4 … 30 min (`retryIn`) while the incident is
     open, recoveries and notices for 24 h (`giveUpAfter`). Notices are dropped during a cooldown.
  `Rule.Immediate` (critical services) skips the wait in 2 and the group wait in 4.
- Media (M6b): `app:<name>` and `request:<seerr>/<id>` are graph nodes too: request → the app at its stage
  (or blocking it) → that app's checked service → its guest → …; requests stuck at one stage group under it.
- Warnings, reminders, acknowledging (decision 0173, `warning.go`, `remind.go`): `health_warning` opens an incident of its own with `Warning` set, told at once and
  closed when the item was fine for `RecoveryWait`; `place` and `Graph` never mix it with problems. After `track`, `worse` compares each root with `Incident.Told` (the worst that was
  told) and sends one more message (`AgainWorse`), which also ends the acknowledgement; `remind` sends `AgainReminder` when `Rule.Remind` has passed since the last message that arrived at
  that target, unless the incident is acknowledged. `Store.Acknowledge` alone writes who acknowledged: `UpdateIncident` leaves it, so a step can't undo a click.
- Health (M7): `health:<device>/<kind>/<name>` is a graph node: down when the item is **degraded** (a warning
  is no root cause); its chain is its device's; it groups under its device (`<host>: N health problems`).
  `health_degraded` is a problem kind, `health_warning` opens a warning, `health_ok` is a recovery kind.
- Rules made in the app (decision 0027, `userrules.go`): `RuleStore` (`alert_rule`), merged with `Loop.Rules`
  (config wins a name) at every step that has events (`loadRules`); `RuleList` / `SaveRule` (kinds must be
  problem/notice kinds, targets must exist, cooldown ≤ 24 h) / `RemoveRule`. `RemoveTarget` refuses a target an
  app rule still sends to (`ErrTargetInUse`).
- Targets: `config.yaml` `alerts.targets` + targets added in the app (`TargetStore`, URL sealed with `Box`;
  `SaveTarget`, `RemoveTarget`, `TestURL`). `TargetList` gives name, service and origin, never a URL.
- `notify.go`: shoutrrr (`nicholas-fedor/shoutrrr`). Target URLs carry tokens: they never leave this
  package. Errors are passed through `Redact`, and the UI only gets `TargetList()` (name + service).
- `native.go`: the group robots shoutrrr does not cover — WeCom (`wecom://<key>`), Feishu
  (`feishu://<token>[?secret=…]`) and DingTalk (`dingtalk://<token>[?secret=…]`), sent natively as one
  text message (title + body), with each service's HMAC signing when a secret is given. A non-zero
  `errcode`/`code` reply is an error; errors never contain the key. `Send`/`ValidateURL` route these
  schemes here, everything else to shoutrrr.
- M21 (decision 0036): `ups_on_battery` and `ups_low_battery` are problem kinds (recoveries `ups_on_mains`,
  `ups_battery_ok`). Their subject is the UPS's health item, so the walk and recovery treat them like health; the
  finding's title says "on battery" / "battery low".
- M22 (decision 0037, `impact.go`): **blast radius**. `Graph.Impact(key)` walks the graph *down* from a device or
  service: a guest dies with its host, a USB device without a network path of its own with its machine (`attached`; its warnings wait while that machine is down (`mustWait`) and are told when it is back, after its own alert has closed (`closing`), if they still hold, a machine that is gone takes nothing with it, and it is quiet while that machine is off on purpose), a device whose parents are all dead is cut off, a device whose power feeds
  (`SetPower`, from `PowerFeeders(power_feed rows)`) all come from dead devices loses power; repeated until nothing
  changes. Devices with only some parents / feeds dead are `Degraded` (lose redundancy). Then the services on dead
  devices and the media apps on them. Lists are `[]`, never nil. `Hops` and `Parents` expose the tree for the DR doc.
  Power feeds are used only here, not for root causes.
- **Probably down** (`darkBehind`): nothing reports on a device added by hand (an unmanaged switch), so what is behind it has to tell. All of: every
  check behind it fails; ≥ 2 of its cables went dark within 5 min of each other; a check beside it, on or behind the nearest device above it that
  has any, answered since. A failing name through a proxy counts only while the proxy, or another name through it, answers. `related` re-runs those checks first. When it stops counting as down while nothing behind it answers (`lostSight`: the
  devices left the inventory), the last message says so instead of "back". Limits: it needs a cable path to a router and one way up; devices
  switched off together look the same as a dead switch; it can't work when Rackward itself runs behind the switch; and a message that went
  out before the others failed (an `Immediate` rule) isn't merged.
- Topics and choices (decision 0122): `topics.go` lists everything one can be told about, by category; `(*Topic).Covers` says whether
  an event is that topic's (kind, the health item's kind, the device's class). **A new event kind needs a topic**:
  `TestEveryKindIsATopic` fails without one. `choices.go`: `Choices` / `Choose` keep the switches in the setting `alerts.choices`
  (`ChoiceStore`); each one that is on is a `Rule` named `topic:<id>`, added in `loadRules`. Empty `Notify` = every target. Untouched
  ready-made rules of older versions become choices once (`adoptPresets`). `RemoveTarget` also refuses a target a topic names.
- A target whose problem message failed gets the recovery message too (0122), so an outage that kept it from leaving is still told.
- A cluster's names (decision 0143): a check of a name depends on the app that answers for all of them (`doorOf`: the port 443 at one of the cluster's entrances) and its machine, then on
  its own app. Names failing together are grouped under the cluster. A reverse proxy's names (0169) do the same with the proxy's device (`via`) and the port 443 there.
