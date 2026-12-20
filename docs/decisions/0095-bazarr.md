# 0095 — Bazarr on the Media page

Status: accepted
Date: 2026-12-20
Amends: 0012 (the app kinds), 0094 (the diagram)

## Context
Bazarr finds subtitles for what Radarr and Sonarr hold. When it stops finding them nobody notices until a film plays
without: a provider refuses the login, or Bazarr can't reach a folder.

## Decision
- **A new kind, `bazarr`:** how many movies and episodes miss subtitles, its providers, and its own health messages.
  Found on the network by its web page's title.
- **What is a problem:** a provider that refuses the login or fails is a warning. One that reached its limit is only
  said, because it comes back by itself and happens daily with free accounts. All of them waiting, none turned on, or no
  connection to Sonarr and Radarr is a warning, and the card then doesn't say "none missing". Missing subtitles never are: some don't exist.
- **Up means its badges answer.** Its status page asks Sonarr and Radarr for their versions and hangs when they do, so
  it is read last, and failing to read it says nothing. The last known version stays.
- **"DOWN" live connections** count only for an app Bazarr uses: it says the same for one it doesn't.
- **In the diagram** it sits between the folders and the media server, with a line into each folder. It isn't a step of
  a request: a title is ready to watch without subtitles.
- **Privacy:** the titles in its lists are dropped at fetch time.

## Not done, and why
- **Which titles miss subtitles:** Bazarr's own Wanted page lists them.
- **Its settings page** would tell more, but holds every password it has.
- **The demo** doesn't have it.
