# Updating Rackward: every way

The short version is in the [README](../README.md#updating).

Rackward never updates by itself. It asks once, in the app, whether to tell you about new releases; say yes and a
banner appears on every page when there is one, and your alert targets get a message. The same steps as below are
in the app, under **About → How to update**.

**With a button** (installed with the installer or the Proxmox script): run this once, as root on the machine or in
the container Rackward runs in. It updates Rackward, and from then on the banner has an **Update** button:

```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash -s -- --allow-upgrades
```

Any admin can then install a newer official release, and nothing else; view-only users can't. To turn it off, run it with
`--no-allow-upgrades` instead.

**Installed with the installer** (a Linux host or LXC): on the machine Rackward runs on, as root:

```sh
curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
```

`curl: command not found`? Run `apt-get update && apt-get install -y curl` first.

**Installed with the Proxmox script:** in the Proxmox host's shell, find the container's number and go into it
(100 here), then run the installer inside it:

```sh
pct list
pct enter 100
apt-get update && apt-get install -y curl && curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
exit
```

**Running in Docker:** with Compose, in the folder of your `compose.yaml`:

```sh
docker compose pull && docker compose up -d
```

Without it, get the new image, then make the container again with the options you made it with:

```sh
docker pull ghcr.io/bestbow35/rackward:latest
docker stop rackward && docker rm rackward
docker run -d --name rackward --restart unless-stopped --network host \
  -v rackward-data:/var/lib/rackward ghcr.io/bestbow35/rackward:latest
```

The volume keeps your data.

**With a button in Docker:** add this to `rackward` in your `compose.yaml` and run `docker compose up -d` (without Compose: `-e RACKWARD_CONTAINER_UPDATES=true`):

```yaml
    environment:
      RACKWARD_CONTAINER_UPDATES: "true"
```

From then on any admin can install a newer official release with the **Update** button; view-only users can't. Rackward downloads it into the volume, checks it and
restarts on it, in the same container and without access to Docker. Docker keeps showing the image's version; **About** shows both. When you get another
image, that image's version runs. It is still worth getting one now and then: it has newer certificates and time zones too.

**Built from source:** in your checkout:

```sh
git pull && make build && sudo bash deploy/install.sh --binary ./rackward
```

**What an update does.** Your config, secrets and data are kept. The version that ran is kept too, the database is
copied before the new version changes it, and if the new version doesn't start the previous one
is put back by itself.

In Docker that works the same way, with the last version that worked kept in the volume (about 40 MB) and 5 minutes to start. The
app then says on every page which version failed, and `docker logs rackward` says why. The next release is tried by itself; to try the
failed one again: `docker exec rackward rackward container retry && docker restart rackward`. Nothing is put back when the cause isn't the new
version: a port in use, or a config the version before refuses too. If the volume forbids running programs (`noexec`), no version can be kept: the About page says so.

**Check it worked:** the app's **About** page shows the new version, or `rackward version` on the host (`docker exec rackward rackward version`
says which image you have).

**Go back in Docker:** use the older version's number in place of `latest`, for example `ghcr.io/bestbow35/rackward:v1.25.0` (the first with an
image), and make the container again. If the newer version had changed the database, the older one stops and its log says so. Then stop
Rackward, put the copy from before the update back (anything recorded since is lost there), and start the older version again:

```sh
docker stop rackward
docker run --rm -v rackward-data:/var/lib/rackward ghcr.io/bestbow35/rackward:latest container restore -yes
```

Updated with the button? `docker exec rackward rackward container image && docker restart rackward` goes back to the image's own version. If that one says that it can't
read the database, do the two steps above and start it again.

**Go back** without Docker: as root on the host (it asks first; anything recorded since the update is lost):

```sh
rackward rollback -config /etc/rackward/config.yaml
```

On v1.2.0 and earlier, if your `config.yaml` uses `${RACKWARD_…}` secrets, load them first:
`set -a; . /etc/rackward/rackward.env; set +a`

**A particular release:** add `-s -- --version v1.2.0` after `bash` in the installer command; in Docker, use its number in place of `latest`.

On **v1.1.0 or earlier** the app doesn't ask about updates: tick *Tell me when a new Rackward is released* on its
About page, or on GitHub choose **Watch → Custom → Releases** for this repository.
