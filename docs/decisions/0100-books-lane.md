# 0100 — Books on the Media page: Audiobookshelf and Chaptarr

Status: accepted
Date: 2026-12-20
Amends: 0012 (the app kinds), 0046 (library and storage), 0098 (the lanes of the diagram)

## Context
Audiobooks take the same route as music. Audiobookshelf is what most homelabs play them with. Readarr, which found and downloaded
books, was retired in 2025; Chaptarr carries its code on, and is still a beta.

## Decision
- **Audiobookshelf (`audiobookshelf`)** gives its books, podcasts, hours, folder scan, how many people listen, and the items that
  have lost their files. No library, a scan that found no books, and lost files are warnings.
- **Its key** is one made under Settings → API Keys (Audiobookshelf 2.26 and newer), sent as a bearer token. Only an administrator's key
  may ask who listens; with another user's key that figure is left out and everything else works.
- **Listening means now:** Audiobookshelf keeps a session open for hours after the app is closed, so only one that was updated in the
  last 3 minutes counts.
- **Only known reads can leave** (`absReads`): some of its GET requests change things (applying a backup, matching a whole library).
- **Chaptarr (`chaptarr`)** is read like Lidarr, over its API v1. Each download is followed as "Author · Book", and ends when its file
  is moved. An audiobook and an e-book of one title are two books there.
- **Library & storage** has a Books category once an app has to do with books: authors, books and size from Chaptarr, books and size
  from Audiobookshelf, and the NAS folder found from Chaptarr's root folder, else Audiobookshelf's libraries.
- **In the diagram** books are the fourth lane, above Movies, a mirror of music below TV: the lines run straight down through the Movies
  lane. With fewer lanes they take a free place. Without Chaptarr it is only the folder and Audiobookshelf.
- **Privacy:** who listens to what is dropped at fetch time, and so are the names of items that lost their files.

## Not done, and why
- **Comparing Chaptarr with Audiobookshelf:** they count differently (formats, series, files of one book); a list of differences
  would mostly be wrong.
- **Audiobooks kept in a Plex, Emby or Jellyfin library:** to them it is a music or mixed library, so it is shown as that.
- **LazyLibrarian, Readarr and other finders:** Readarr is retired; the others can follow when someone asks.
- **The demo** doesn't have it.
