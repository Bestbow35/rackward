# 0101 — Home shows what Rackward already knows, and cards that need no app

Status: accepted
Date: 2026-12-20
Amends: 0065 (widgets), 0072 (the info strip), 0073 (editing Home), 0077 (adding a link)

## Context
Home's cards showed an app's status and, with a widget, its numbers. What Rackward already held about the app (a full disk, a failed
backup, Radarr's own warning) was only on other pages, and reached nobody who hadn't set up alerts: a warning never opens an alert.
A card also had to be an app, so the weather had no place but the info strip. And an OpenWrt router wasn't recognised by its address.

## Decision
- **Problems on cards** (`internal/home/live.go`) come from the stored state, never from alert rules: health warnings, what media apps
  report, stuck requests, sources that can't be read, and open alerts about something else. A full disk shows on every card of that
  guest, a certificate on the card that uses its name, the rest on the device's own page or its only card. What has no card is in the
  list behind "N need attention" at the top.
- **Live figures** come from the same place, with no extra call to any app: a media app's figures (left out when the card has a widget),
  guests, ports, Wi-Fi clients, leases, storage, temperature and power of a device's own page; and for any card its guest's disk, last
  backup, and version or update. Both can be switched off in *Page settings*.
- **A card without an address** is a hand-made link whose URL is empty (tile kind `card`), so the database needs no change. The API
  makes one only when asked (`card: true`), and a link can't be emptied into one.
- **Rackward's own widgets** (`Def.Own`): clock, note, needs attention and network overview. They send no request.
- **The weather may sit on a card**, as a forecast. `InfoOnly` is gone. Finding a place by name asks Open-Meteo, and only while internet
  widgets are allowed; *Add a card* offers to allow them and says what that means.
- **A page that only sends the browser on** (`<meta http-equiv="refresh">`, as LuCI's does) is followed like a redirect: same host only,
  within the same limit. A source's address also names the app there, even if its page can't be read.
- **The card's link lies over the card** instead of around it, so the calendar's buttons and a feed's links work by themselves.

## Not done, and why
- **A problem can't be dismissed on Home:** it goes when it is fixed. Hiding it would bring back what this is for.
- **Updates aren't problems:** they have their own count.
