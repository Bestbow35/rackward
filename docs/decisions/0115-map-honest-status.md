# 0115 — Map: a device whose source stopped answering has no data

Status: accepted
Date: 2026-12-22
Amends: 0112 (the map), 0009 (the UI)

## Context
A source that fails keeps its devices as they were: `diff` doesn't count them as missing, so nothing is reported gone because of a
failed login. The map then showed them green for as long as the source stayed away. A cable added by hand had no status of its own
either, and was drawn as up with both ports dark.

## Decision
- **No data after two failed scans in a row.** `store.LastRuns` gives each source `SilentFrom`, the start of the first of the last two
  runs when both failed. A device, a guest or a cable that such a source reports, and that nothing has seen since, carries
  `no_data: {since, source}` in the API. One failed scan says nothing yet.
- **It is amber and says since when**: "no data since 14:05". It is not down, and there is no new event or alert: the alert for a
  source that fails exists already. What is known to be down stays down.
- **One problem per source**, however many devices it reported, so going through the problems stays short.
- **A cable added by hand is down when a port it is plugged into has no link**, if that device reports link state at all: at least one of
  its ports is up. This is worked out for each answer. The stored status, the events and the alerts don't change.
- **`statusOf` in `web/src/status.ts` is the one place** that turns a device into a status for the map, the racks and the panels.

## Consequences
- `LastRuns` looks each source's last run up in the index. It no longer slows down as `collector_run` grows.
- Public showcase links don't say `no_data`: they show the inventory as stored.
