# 0047 — Hearing about a new Rackward
Status: accepted (owner's choice, 2026-11-29: "ask once", and make sure people notice)
Date: 2026-11-29
Amends: 0034 (the release check was a switch on About only)

## Context
0034 built an opt-in daily release check, but only someone who opened About and ticked it would ever hear of an
update, and then only through a small badge beside the sidebar's version.

## Decision
- **Ask once, and wait for the answer.** While nobody has said yes or no (no stored `updates.rackward_releases`,
  and the config doesn't switch it on), a release build's web UI shows a dialog over everything that closes only by
  answering. It says what is sent (the request, nothing else) and what saying no means. New installs see it right
  after the first account is made; existing ones after upgrading. Not in the demo or on development builds, where
  there's nothing to check. `rackward_releases: false` in the config (the old example file had it) doesn't count
  as an answer: those people were never asked.
- **A banner on every page** while a newer release is known: the new and running versions, the install command to
  copy, a link to the release notes. *Hide until the next release* is stored on the server, per version. The open
  app looks again every 10 minutes and when its tab comes back. About and the sidebar badge stay.
- **A message to every alert target**, once per release, outside the alert rules (people who made no rule for it
  still hear). On by default with the check; a tick in the dialog and on About turns it off. With no target, or
  none reached, it's tried again on the hourly round. Recorded in Logs.
- A warning in the server's log once per start.

## Consequences
- Nothing contacts GitHub before someone says yes: 0034's opt-in stands.
- It can't reach everyone: those who say no, never open the UI, or run without internet access. And **v1.1.0 and
  earlier don't ask**: they hear of the first release with this only if the About switch is on or they watch the
  repository's releases (README says so).
- An existing install with the switch already on starts sending release messages to its alert targets.
- The command shown is the release installer's; an install from a checkout upgrades as its README says.
