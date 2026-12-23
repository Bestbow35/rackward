# 0122 — Choose notifications by category

Date: 2026-12-22
Status: accepted
Amends: 0013 (rules), 0027 (rules made in the app), 0047 (release notices), 0081 (failed logins)

## Context

What Rackward tells you about was decided by rules. The app offered a dozen ready-made ones, made once during setup; after
that they were rows of event kinds. There was no place that showed everything Rackward can notice, and changing your mind
meant editing a rule. Some things it noticed couldn't be sent at all: a port that keeps going up and down, a source that can't
be read any more, an available update, a new security hole.

## Decision

- **A list of topics** (`internal/alert/topics.go`) says in plain words everything Rackward can tell you about, in ten
  categories. Each has a level (essential, recommended, optional) and says which event kinds it covers, narrowed where one
  kind is several things: a failing disk and a full one are both `health_degraded`. A test fails when an event kind is in
  no topic, so a new one can't be forgotten.
- **Each topic has a switch**, on *Alerts → Choose notifications*. A switch saves by itself and counts from the next event.
  Four quick choices (serious only, recommended, everything, nothing) set them all, and can be undone. An early warning is
  shown under the problem it warns of.
- **Where it goes**: everywhere, targets added later included, or only to the ones picked, per topic or per category. Shown
  only when there is more than one target.
- **What can't happen yet is folded away**, with the kind of source it needs. Each topic says how often it happened in the last
  30 days, so you know what switching it on brings.
- **Nothing is sent by topic until someone chose.** The recommended ones are switched on in the list, and one button turns
  them on. A topic added by a later version is off and marked as new.
- **Rules stay**, for special cases: one device, one service, a cooldown of its own, urgent. A topic is a rule with the
  name `topic:<id>`, so root causes, grouping and "once per target" work as before, and a rule for the same event doesn't
  send it twice.
- **Ready-made rules nobody edited become switches** the first time the new version starts, with their targets. An edited one
  stays a rule. Nothing is sent that wasn't sent before, and nothing stops.
- **New events**: `port_flapping` (was only a log line), `source_failing` after three failed scans in a row and
  `source_answers`, `update_available`, `security_issue` (a high or critical CVE). The last two compare what the Updates page
  knows with what it knew before; they look nothing up, and are never raised on first sight. More than three at once are one event.
- **A problem message that couldn't leave is told afterwards.** Without internet nothing can be sent. The recovery message
  now also goes to a target whose problem message failed, so you learn that it happened.

## Consequences

- The choices are one row in the `setting` table (`alerts.choices`); no migration.
- An older version ignores the choices, and the ready-made rules they replaced are gone: after going back, make rules again.
- The demo uses the recommended choices in place of its catch-all rule.
