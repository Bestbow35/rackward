# 0145 — HolyArrs on the Media page

Status: accepted
Date: 2026-12-26
Amends: 0012 (the apps of the pipeline), 0046 (the libraries compared), 0094 (which cards the diagram has), 0127 (requests made outside Seerr)

## Context
[HolyArrs](https://github.com/HolyArrs/HolyArrs) is one app for what Seerr, Radarr, Sonarr, and Lidarr do apart: people ask in it, and it searches, has things downloaded, and keeps the library. Someone who
moves to it loses the whole Media page but the media server and the download client. Its API isn't the one Radarr and Sonarr share, and it can give a read-only key.

## Decision
- **A kind `holyarrs`**, read with a fixed list of GETs. A key made on its settings page can do everything, so the list is enforced before a request leaves.
- **Its word is taken for where a request is.** Rackward pieces a Seerr request together from Seerr, Radarr, the queue, and the media server. HolyArrs follows its own requests to
  the end and says which step each is at and why, so there is nothing to work out, and a second opinion could only disagree. Only the names of the stages are Rackward's.
- **What it needs a person for is stuck at once** (a decision, an approved title that was deleted since or never added), as a blocked import in Radarr is. A title that isn't kept
  up to date *waits*: nothing looks for it, and that may be meant.
- **Downloads nobody asked for** are listed as those of Radarr and Sonarr are. They have HolyArrs' download number, below zero, so they can't be taken for a request.
- **Music goes by album.** An artist can have a request for each album and downloads nobody asked for, so a request has the downloads and decisions of its own albums only, and names them.
- **It stands on several cards**: where people ask, and where movies, shows, and (when it keeps music) artists are found. Decision 0127 did the same for Tofa. The diagram keeps one shape
  whichever apps are used, and someone who moves over bit by bit has both on a card.
- **Its library is compared** with the media server as Radarr's and Sonarr's are. A show's TMDB ID that is the same number as its TVDB or TVmaze ID isn't used:
  HolyArrs doesn't trust it either.
- **Who asked, who decided, and their notes are dropped** as they are read (0127), also from its reasons ("stopped looking (name)"), and only host and port are kept of the other apps' addresses, which may hold keys.
- **It is identified** by what its sign-in page asks before anyone is signed in, together with the page's title. Port 6262 is looked at.

## Not done, and why
- **One wide card for all it does**: it would need its own drawing in each of the three, and couldn't show a Radarr that is still there.
- **Its subtitles**: it has no count of what is missing in one read.
- **An entry in the demo**: the demo shows the separate apps, which say more about the page.

## Consequences
- It reads only the newest requests, as many as `media.requests` says. An older one that is downloading shows as a download nobody asked for.
- Read-only keys are made with its API, not on its page: the setup guide has the commands.
- Built from its source, with hand-written fixtures, and then run against a real server (1.4.16); the setup guide's table says what that showed.
