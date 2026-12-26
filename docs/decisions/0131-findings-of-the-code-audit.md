# 0131 — What the code audit changed

Status: accepted
Date: 2026-12-25
Amends: 0001 (login), 0009 (auth), 0015 (stored credentials), 0021 (logs), 0027 (first run), 0034 (upgrades), M6 (alerts)

## Context
An audit of the whole code found 19 problems, none of them a way in for someone who isn't signed in to a normal install. Most came
from a few habits: a panic in one goroutine ended the program, an alert lived only in memory until it was written, and a request was
trusted for where it said it came from.

## Decision
- **A panic stays where it happens.** `internal/safe` guards every goroutine and loop: one widget, check, source or message fails, the
  rest goes on, a loop starts again. Parsers are tested with damaged answers for every source and widget.
- **Alerts read events from the store** after a saved cursor instead of taking them from memory, and an undelivered message is tried
  again while its incident is open (24 h for recoveries and notices). Events older than a day are skipped: after a long
  downtime nobody wants last week's.
- **Rollback asks the older binary which schema it knows** and restores the copy only if it must. The database it replaces is kept. A binary refuses a
  newer schema. As root, files in the data folder are only touched as that folder's owner.
- **Own records and received messages are apart** in the queue and in the cap, so the audit trail can't be flooded out. `max_entries` counts for each.
- **A stored secret goes only to the server it was entered for** (scheme, host and port). Another address needs it again, also in Home as YAML
  and when testing. A login inside an address is refused, because addresses are stored and shown in the clear; in `config.yaml` it is a warning.
- **Host names are checked where no login stands in between** (`auth: none`, and creating the account), against DNS rebinding. IP addresses, names without a
  dot, local endings, `base_url` and `server.allowed_hosts` pass. With a login every name works, since the browser holds no session for the website's name.
- **`X-Forwarded-For` is read from the right** and only from `trusted_proxies`, now in every auth mode (default: this host). Sign-in attempts
  count per client and before the password is checked.
- **The admin account is created only from nearby** (private addresses and this host's networks).
- **CI** runs the race detector on pull requests and before a release (until v1.20.0 also on every push to main, which ran it twice per release), the rollback once as root, and attests the release files.

## Consequences
- With `auth: none` behind a public name, Rackward has to be told that name once. The refusal says how.
- A reverse proxy on another host has to be in `trusted_proxies`, or everybody behind it shares one sign-in limit, as before.
- Going back to v1.18.0 or older from a later schema needs `rackward rollback`; those versions don't check the schema themselves.
- Rackward still listens on every interface with plain HTTP by default: a first visit from another machine has to work (0027).
- A release waits for the race tests.
