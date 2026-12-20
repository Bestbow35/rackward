# 0098 — Music on the Media page: Lidarr and Navidrome

Status: accepted
Date: 2026-12-20
Amends: 0012 (the app kinds), 0046 (library and storage), 0094 (the diagram)

## Context
The Media page followed films and series only. Music has the same route: Lidarr finds an album, the same indexers and download
client fetch it, Lidarr moves it into a folder, and Navidrome, Plex, Emby or Jellyfin plays it.

## Decision
- **Lidarr (`lidarr`)** is read like Radarr and Sonarr, over its API v1. Each download is followed as "Artist · Album"; several albums
  in one download are one entry. Seerr has no music, so everything is "found by Lidarr" and ends when its file is moved.
- **Navidrome (`navidrome`)** gives its number of songs, its folder scan, and how many are playing. A scan that failed or found no
  songs is a warning. While it scans, the number isn't shown: it only counts what it has seen so far.
- **Its login** is a user and password, or an API key (Navidrome 0.65 and newer). Both are kept in the one encrypted key field, as
  `user:password` or the key alone. The password is never sent: each request has a fresh salted code, as the Subsonic API defines.
- **Only three reads can leave** (`ping`, `getScanStatus`, `getNowPlaying`): this API changes things with GET too. A refused
  login isn't sent again for 30 minutes, because Navidrome blocks an address that keeps failing.
- **Library & storage** has a Music category once an app has to do with music: artists, tracks and size from Lidarr, and the NAS
  folder found from Lidarr's root folder, else the media server's music library.
- **In the diagram** music has a lane of its own. With one other lane it is drawn in full. As the third lane it is below TV, and
  its lines run straight up through the TV lane to the same Prowlarr, download client and Downloads: the only lines that cross others.
  First built as one line with words instead; the owner looked for the lines three times. What Lidarr says it has none of gets no line.
- **A search has an arrow at both ends,** for Radarr, Sonarr and Lidarr: the releases found come back to the app, which picks one and
  sends it to the download client.
- **A line claims only what happens.** None is drawn from Seerr to an app it doesn't send to, to Prowlarr for an app that gets no indexers
  from it, to a download client the app says it doesn't have, or to a media server without a library of that kind. An app without a
  library folder has a faint line that says so. A link Rackward can't work out (the same app at another address) is still drawn:
  only what an app says, or what the others have and it doesn't, counts. Labels name who does it ("Plex scans"), and torrents are copied, Usenet
  downloads moved.
- **Privacy:** who listens to what is dropped at fetch time.

## Not done, and why
- **Comparing Lidarr with Navidrome or Plex:** they count and name albums differently; a list of differences would mostly be wrong.
- **Albums as a figure:** Lidarr counts the albums it knows of, not those it holds.
- **The demo** doesn't have it.
