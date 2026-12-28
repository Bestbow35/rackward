# 0150 — A failed update in a container is undone by itself
Status: accepted
Date: 2026-12-27
Amends: 0149 (the container image)

## Context
`install.sh` keeps the version that ran, waits for the new one to answer, and puts the old one and its database back when it doesn't (0034, 0131).
In a container nobody does: Docker only starts the same image again. The database's copy from before the update was already made there too, but the
old program is gone with the old image.

## Decision
- **The image runs `rackward container`**, which runs `serve` and watches it (`internal/container`). `serve` can still be given instead.
- **A version that keeps answering for 30 seconds is kept**: its program is copied to `versions/` in the data folder, with its checksum. Only the last one.
- **A new version that ends or doesn't answer within 5 minutes has failed.** (`install.sh` waits 30 seconds, with somebody watching; here a large database may be
  changed on a slow disk.) The database goes back to its copy when the version before can't read it as it is, and that version runs in its place. The app says so on every page.
- **The failed one isn't tried again** at each restart, only a different image is, or after `rackward container retry`.
- **Nothing is put back when the version isn't to blame**: the port is taken, or the version before refuses the config too. When the version before doesn't start
  either, the failed one gets another chance.
- **Stopping the container during the start says nothing** about the version. Being killed three times while it starts (out of memory) does.
- **Going back on purpose** is an older tag. When the database is too new for it, it stops and says how to put the copy back (`rackward container restore -yes`):
  that loses what was recorded since, so it isn't done unasked. The replaced database is kept, as `rackward rollback` does.
- **One container per data folder**: a lock.

## Consequences
- The volume holds one more program, about 40 MB. A volume that forbids running programs (`noexec`) can't: Rackward runs, warns, and the About page says so.
- While it is held back, the image's tag and the version that runs differ. The banner and the About page have the one that runs.
- The watcher is the new image's. An image so broken that it doesn't run at all can't undo itself: CI starts the image, and updates to a broken one, before a release.
- `RACKWARD_CONTAINER_READY` and `RACKWARD_CONTAINER_SETTLE` change the two times.
