# Installing Rackward: the details

The commands to start with are in the [README](../README.md#install). This page has the rest.

## The installer and the Proxmox script

Releases come with static binaries for linux/amd64 and linux/arm64 and a `SHA256SUMS` file, which
the installer checks, plus the license files. From v1.19.0 GitHub also signs who built them:
`gh attestation verify rackward-linux-amd64 --repo Bestbow35/rackward`.

The installer puts in `/usr/local/bin/rackward`, a `rackward` system user, `/etc/rackward/config.yaml`
(sources and settings), `/etc/rackward/rackward.env` (secrets) and the
[systemd unit](../deploy/rackward.service), whose data lives in `/var/lib/rackward`. Running it again
upgrades the binary and keeps your config and data. `--uninstall` removes it.

The Proxmox script creates an unprivileged Debian container (1 core, 512 MB, 4 GB, DHCP on `vmbr0`, nesting on,
starts on boot). Options: `--id`, `--storage`, `--bridge`, `--vlan`,
`--ip 10.0.0.50/24 --gw 10.0.0.1`, `--memory`, `--config FILE --env FILE` (start with your own config and
secrets) and more; see `--help`.

## Docker

The commands are in the [README](../README.md#with-docker).

- **Data** (database, `secret.key`) is in the volume. A folder of your own instead of a volume must belong to user 65532.
- **Your own `config.yaml`:** add `-v /path/to/config.yaml:/etc/rackward/config.yaml:ro`; user 65532 must be able to read it.
  Secrets it refers to go in with `--env-file`. `storage.path` in it is ignored: the database stays in the volume.
- **Ping checks** say "ICMP not permitted"? With `--network host` the host has to allow them, and `--cap-add NET_RAW` doesn't help. On the host,
  as root: `sysctl -w net.ipv4.ping_group_range="0 2147483647"` (in a file in `/etc/sysctl.d/` to keep it). Many distributions already do.
- **Commands** run as `docker exec rackward rackward check-config`.

## Your own build

To run what you built yourself (see [Build from source](../README.md#build-from-source)):

```sh
make build && sudo bash deploy/install.sh --binary ./rackward   # this host
bash deploy/proxmox-lxc.sh --binary ./rackward                  # on a Proxmox host, with deploy/ copied there
```
