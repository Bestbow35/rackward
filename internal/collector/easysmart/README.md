# collector/easysmart — TP-Link Easy Smart (decision 0171)

TL-SG108E and TL-SG108PE, hardware V3, through their web page. Written from the pages in TP-Link's V3 firmware; recorded from a real SG108PE, not yet from an SG108E.
See ../README.md for the contract and docs/setup-guide.md §5h for access.

- **A GET can change settings here** (`qvlanSet.cgi?…`), so httpx's guard isn't enough. Only the paths in `pages`, `logon.cgi` (POST) and
  `Logout.htm` are ever asked for; `TestCollect` compares every request.
- Sign in, read, sign out. V3 sets no cookie, so a session is most likely the client's address. A page that comes back as the sign-in page
  (`logonInfo`) means the session is gone.
- The SG108E refuses with **401** and the sign-in page, the SG108PE with 200 and the same page (seen on real ones, 2026-12-28): `logonInfo`
  counts, not the status. The form goes out as the switch's own page sends it. That page takes 16 characters of a password: a longer one that is
  refused is tried once more, cut off there.
- Fetch keeps each page's variables as JSON (`system.json`, `ports.json`, `vlans.json`, `pvids.json`); `jsvar.go` reads them. The switch
  doesn't escape quotes in names, so a quote ends a text only at a line end or before the next item.
- `spd_act`: 0 no link, 1 auto, 2–3 10M, 4–5 100M, 6 1000M; else the speed is unknown. The arrays have two extra zeros at the end.
- `trunk_info`: 0 none, n = `LAG<n>`. `tagMbrs`: bit 0 = port 1. The PVID is the untagged VLAN.
- No MAC table and no neighbours: `correlate.aroundTableless` places the switch.
