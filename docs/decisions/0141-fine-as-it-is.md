# 0141 — Fine as it is: accepted exposures, guests that may be off, and what other pages found on Home

Status: accepted
Date: 2026-12-26
Amends: 0032 (exposure), 0072 (Home's look), 0101 (what needs attention), 0135 (ignore)

## Context
A user knows about their two port forwards and their seven switched-off test VMs, and Rackward kept pointing at both. They also wanted to see on Home whether the
other pages found something: exposures, certificates, end of life.

## Decision
- **Accept an exposure**, with an optional comment. It turns green ("Accepted"), counts neither as something to fix nor to check, and sorts with what is fine. Its reasons stay
  readable. Who accepted it and when is kept.
- **The word holds for what was accepted**: the same way in, leading to the same address and port, graded no worse. Otherwise it is counted again and says that it had been accepted.
- **A VM, container or app can be "fine when it's off"**: a switch on its page, and one button on an open alert for all the guests in it. While such a guest is off, neither it nor
  anything that runs in it is a problem, its checks rest, and an open alert about it closes without a "resolved" message: it isn't back. The history still says that it stopped. A guest that
  disappears still alerts.
- **The line under Home's title also counts** exposures to check, certificates that run out within 14 days and assets near or past their end of life, each leading to its page. Only when there is
  something. One switch in Page settings (`pages`), on by default; the numbers are those of `/api/summary`, which now has `assets`.

## Not done, and why
- **When a domain's registration ends.** No source knows it; it would mean asking a registry on the internet about the user's names, and some publish no date.
- **End of life without typing it in.** It is what the user wrote under Assets.
- **"Nothing new" for each page.** A line that only says all is well hides the one that doesn't.

## Consequences
- A certificate that runs out shows twice on Home: here and among what needs attention. The first leads to Domains.
- Whoever changes where an accepted forward leads has to accept it again.
