# 0092 — SABnzbd on the Media page

Date: 2026-12-20
Status: accepted
Amends: 0012 (the app kinds, GET only), 0046 (the download counts), 0086 (the download card)

## Context

The Media page knew one download client, qBittorrent. On a Usenet stack its card said "not set up", and a request being
downloaded had no progress and no reason when it waited.

## Decision

- **A new kind, `sabnzbd`,** in qBittorrent's place or beside it. The card shows whichever there is; with both it is
  called *Download clients* and adds them up. Detection uses `mode=auth`, which answers without a key.
- **A list of allowed reads.** Every call of SABnzbd's API is a GET, also the ones that pause, delete or shut down, so
  "GET only" protects nothing here. Its client refuses any request but `mode=queue`, `history` and `fullstatus` with the
  few parameters Rackward sends. There is no read-only key: the NZB Key can't read the queue.
- **The key goes in the address** (`apikey=`), the only place SABnzbd reads it. `httpx` leaves queries out of its errors.
- **Matching** is as for torrents: Sonarr's and Radarr's queue names the download by SABnzbd's `nzo_id`. Their queue also
  says torrent or Usenet, so a download no client lists is put at the right one.
- **Downloading includes unpacking.** Checking, repairing and unpacking happen after the last byte and before Sonarr or
  Radarr can import; the request says which.
- **A failed or paused download is held up, not stuck** until `stuck_after.downloading`: Sonarr and Radarr usually drop a
  failed one within a minute and look for another release, and an alert each time would be noise.
- **One job downloads at a time.** SABnzbd calls every waiting job "Downloading"; only the first one is counted so.
- **News servers:** one that fails is a warning, all of them an error. Only its message is kept, not its name.
- **A refused key is tried again after 30 minutes,** because SABnzbd logs a warning for each try.
- **Its factory folder isn't a NAS folder.** `~/Downloads/complete` is on SABnzbd's own machine; matching it by name gave
  a fresh install the size of a NAS folder called Downloads. It isn't used to find the storage.
- **Port 7777** joined the scanned ports: the Proxmox community script installs SABnzbd there.
- **Privacy:** release names, archive passwords, warnings and file paths of its own settings are dropped at fetch time.

## Not done, and why

- **Pausing from Rackward** (as `download_pause` does for qBittorrent): not asked for.
- **SABnzbd's own warnings:** they can hold an indexer's address with its key.
- **NZBGet:** another API; later if asked for.
- **The demo** keeps qBittorrent.

## Consequences

- Detection, a refused key, the key, the version and an empty queue were checked on a real SABnzbd 5.2. Downloads, unpacking and
  failures were only checked against a stand-in (`lab/pending-live-checks.md`).
