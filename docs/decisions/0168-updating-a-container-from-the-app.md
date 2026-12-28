# 0168 — Updating a container from the app
Status: accepted
Date: 2026-12-27
Amends: 0164 (the Update button: now in the container image too), 0150 (what the image runs)

## Context
0164 gave installations by `install.sh` an *Update* button. In a container there was none: an app can't replace its own image. Giving Rackward access to Docker
would do it, but whoever breaks into Rackward would then own the machine, and a second container for updating needs the same access.

The image already starts a watcher (0150) that keeps the version that works in the data folder, and can run that one in place of the image's.

## Decision
- **The watcher does what the root helper does on other installs.** Rackward writes the release it wants (`versions/update.request`); the watcher downloads the
  release's program and `SHA256SUMS` from GitHub into the data folder, checks the checksum, that it runs there and that it is the version asked for, stops
  Rackward and runs the new one. The version before runs on while it downloads. The answer goes back in `versions/update.result`.
- **Off unless the container's owner sets `RACKWARD_CONTAINER_UPDATES=true`.** As with the helper, a web login can't turn it on. Only a newer `vX.Y.Z` is installed. Who may press
  the button is as in 0164: admins, never without a login.
- **One that doesn't start is undone as in 0150**, the database included. What ran before it runs again, as if it had never been asked for, and the banner says so.
- **Nothing is installed without a way back:** when the version that runs couldn't be kept (`noexec`), the button isn't there.
- **The installed release belongs to the image it was installed over.** The same image keeps running it, also when the container is made again. Another image, newer or
  older, takes over with its own version: whoever changes the image means that one.
- **`rackward container image`** goes back to the image's own version; `restore` does too.
- `RACKWARD_CONTAINER_RELEASES` is another address to download from, for a mirror and for the test in CI. The checksums then come from there too.

## Consequences
- Docker, Portainer and the like show the image's version, not the one that runs. *About* shows both.
- Only Rackward is updated, not the certificates and time zones in the image: getting a new image now and then is still worth it.
- The watcher stays the image's, so it can be older than the version it runs. The two files, their form and `RACKWARD_CONTAINER_HELPER` have to stay as they are.
- The watcher and Rackward are the same user, so this isn't a wall between them as the root helper is: somebody who has taken over Rackward could already change
  what is in the data folder (0150). It gives no access to anything outside the container.
