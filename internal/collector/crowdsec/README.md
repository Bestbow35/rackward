# collector/crowdsec — decision 0211
What CrowdSec blocks. Setup guide §11e.

| Call | Raw file | Gives |
|---|---|---|
| `GET /v1/decisions?origins=crowdsec,cscli,console,appsec,remediation_sync` | `decisions.json` | its own decisions and those by hand (needed, every cycle) |
| `GET /v1/decisions?origins=CAPI,lists,cscli-import` | `lists.json` | the blocklists, kept as counts only (with health) |
| — | `_server.json` | the address read, and when |

- The key is a bouncer's: `X-Api-Key`. Alerts, allowlists and every change answer 401 to it; a wrong key gets 403.
- "Nothing blocked" is `null`. `duration` is what is left, so `Until` = read + duration, to the minute.
- `Snapshot.Blockers`, never devices. One address blocked twice counts once, with the longer block.
- Tried on 1.8.3 in Docker, with a ban from a replayed SSH log and 20,000 imported addresses.
