# 0173 — Acknowledging an alert, reminders, and warnings that stay open

Status: accepted
Date: 2026-12-28
Amends: 0013 (one message per problem), 0122 (what to be told about)

## Context
Asked for in discussion 38. Somebody who knows about a worn disk doesn't want to hear about it again; somebody else wants to be reminded every day until it is replaced.
Until now a problem was one message and one when it was over. An early warning (`health_warning`: a disk with bad sectors, storage filling up) was a notice: told, and
closed at once. So nothing could be acknowledged, nobody was told when it was over, and a warning that came and went was sent each time.

## Decision
- **A warning stays open until it is over**, as an incident with `warning = 1`. It is still told at once, and never joins a problem or the other way round: something that works isn't a root
  cause. The page lists it apart, under *Needs a look*. Everything that counts open alerts (`open` in `/api/alerts`, `/api/summary`, metrics, Home, the map) keeps counting problems only;
  `warnings` is new beside it.
- **Over means fine for `alerts.recovery_wait`** (10 min) and at two readings in a row, or not reported for an hour; then one "fine again" message. Back within that time is the same warning, without a message. "Can't tell" isn't fine, and what
  a failed source reported stays as it was (as before).
- **Acknowledge** on an open alert: who and when is kept, its reminders stop, nothing else changes. It can be taken back.
- **Reminders**, off by default: per switch, per category, per rule (`remind` in config.yaml), 1 hour to 30 days. They run from the last message that arrived, so a restart neither
  repeats nor forgets one. Only for what lasts; news stays one message.
- **Told again when it gets worse**, without reminders too:
  - a disk or pool has another fault at once, and a higher count of broken things (sectors, errors, failed disks) at most once a day;
  - a warning became a problem and no switch or rule covers the problem itself (else that one says it);
  - something joined a problem somebody had acknowledged.
  Getting worse ends the acknowledgement: the word was for less, as with an accepted exposure (0141).
- `incident.told` keeps the worst that was told of each root, so a fault that comes and goes is told once.
- **Updating**: warnings that still hold are opened again from their notice, without a message.

## Not done, and why
- **Worse, for other health items.** The reasons of an app, a sensor or a certificate are other people's words, or numbers that go up and down. Going from warning to degraded is told for all.
- **Acknowledging news** (a failed backup run, a new exposure, a source that can't be read): it is told once and has no end that Rackward could wait for.
- **Acknowledging from the message itself.** It would need Rackward to be reachable from the chat, or a link that works without logging in.

## Consequences
- One message more than before for each early warning: when it is over.
- While only warnings are open, the loop looks after each scan and once a minute, not every few seconds.
