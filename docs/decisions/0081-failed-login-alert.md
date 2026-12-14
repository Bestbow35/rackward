# 0081 — An alert for failed logins
Status: accepted
Date: 2026-12-13
Amends: 0013 (alert rules), 0021 (log catalog)

## Context
The log catalog already recognises failed sign-ins and SSH attempts (sshd's "Failed password", "Invalid user",
too many tries, console and web sign-ins) from syslog and from sources' own logs, and the Logs page counts them by
address. But alert rules match only events, and no event came from logs, so someone guessing passwords was only
seen by whoever opened the Logs page. The owner asked for an alert.

## Decision
- **A `login_failures` event**, a notice kind (a one-off message, no recovery). It is raised when one address
  has **5 failed logins within 10 minutes**: the same entries the Logs page's *Failed logins* box counts (outcome
  failure, category login or access, an address recorded), on any device, Rackward's own sign-in included.
- **Counted by when the attempts happened**, not when they were received, so the first read of a source's older
  log (backfill) doesn't raise one for yesterday.
- **At most once an hour per address** (subject `login:<address>`): a longer attack is one message an hour, not
  one per attempt. The rule's cooldown applies on top.
- The summary names the address, the count, what was tried (one device by name, or how many and the first
  three) and the user names tried. `DeviceID` is set when every attempt was on one device, so a rule's device
  filter can match it.
- **The logs loop raises it**: every 30 s it asks the store (`FailedLogins`) and saves through `SaveEventsOnce`
  (skips a subject with the same kind within the hour), then publishes like every other producer. The mirrored
  entry is category security, severity warning.
- The thresholds are fixed, like port flapping's (6 changes in 30 minutes). A setting can come later if someone
  needs one.
- **A preset**, *Someone keeps failing to log in*, ticked by default for a new setup. Existing installs see it
  unticked on the Alerts page.

## Consequences
- An internet-facing SSH server whose logs reach Rackward gets one message an hour per bot address. The preset's
  help says what it counts; a rule with a device filter, or no rule, keeps it quiet.
- A sender whose clock is far off can be missed: its attempts look older than 10 minutes.
- The logs package now saves events as well as log entries (through the store, as the rule on collectors
  requires).
