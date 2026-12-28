#!/usr/bin/env bash
# Rackward installer (M9): a native binary under systemd (decision 0002).
#
# Run as root on a systemd Linux host or LXC (Debian, Ubuntu, …):
#
#   curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash
#   bash install.sh --binary ./rackward          # use a binary you built (make build)
#   bash install.sh --help
#
# With --allow-upgrades it also installs the helper that lets admins update Rackward
# from the app (decisions 0042 and 0164).
#
# It installs /usr/local/bin/rackward, a `rackward` system user, /etc/rackward/config.yaml
# (kept if it exists), /etc/rackward/rackward.env (secrets) and the systemd unit, then
# starts the service and waits until it answers. Running it again upgrades the binary
# and the unit and keeps your config, secrets and data.
set -euo pipefail

REPO="${RACKWARD_REPO:-Bestbow35/rackward}"
VERSION="${RACKWARD_VERSION:-latest}"
BINARY="${RACKWARD_BINARY:-}"
CONFIG_SRC=""
ENV_SRC=""
LISTEN=":8080"
PASSWORD="${RACKWARD_PASSWORD:-}"
START=1
UNINSTALL=0
PURGE=0
ALLOW_UPGRADES="" # "" = keep what's there
RUN_REQUEST=0

BIN=/usr/local/bin/rackward
ETC=/etc/rackward
DATA=/var/lib/rackward
UNIT=/etc/systemd/system/rackward.service
DROPIN_DIR=/etc/systemd/system/rackward.service.d
HELPER=/usr/local/lib/rackward/install.sh
UP_PATH=/etc/systemd/system/rackward-upgrade.path
UP_SERVICE=/etc/systemd/system/rackward-upgrade.service

usage() {
	cat <<'EOF'
Usage: install.sh [options]

  --binary PATH     install this binary instead of downloading a release
  --version TAG     release to download (default: latest), e.g. v0.1.0
  --config FILE     use this config.yaml (only when /etc/rackward/config.yaml doesn't exist yet)
  --env FILE        add these RACKWARD_* secrets to /etc/rackward/rackward.env
  --listen ADDR     listen address for a new config (default :8080)
  --password PW     preset the admin password (user "admin"); default: none, and the first
                    visit to the web page creates the admin account. Other users of this
                    host can see it while this runs: RACKWARD_PASSWORD they can't
  --no-start        install, but don't start the service
  --allow-upgrades  let admins update Rackward from the app, with a button:
                    a root helper that installs newer official releases only, and only when
                    someone asks; kept on later runs
  --no-allow-upgrades  remove that helper
  --uninstall       remove the service, unit and binary (keeps config and data)
  --purge           with --uninstall: also remove /etc/rackward, /var/lib/rackward and the user
  -h, --help        this help

Environment: RACKWARD_REPO, RACKWARD_VERSION, RACKWARD_BINARY, RACKWARD_PASSWORD.
EOF
}

say() { printf '\033[1m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33mwarning:\033[0m %s\n' "$*" >&2; }
die() {
	printf '\033[31merror:\033[0m %s\n' "$*" >&2
	exit 1
}

while [ $# -gt 0 ]; do
	case "$1" in
	--binary) BINARY="${2:?--binary needs a path}"; shift 2 ;;
	--version) VERSION="${2:?--version needs a tag}"; shift 2 ;;
	--config) CONFIG_SRC="${2:?--config needs a file}"; shift 2 ;;
	--env) ENV_SRC="${2:?--env needs a file}"; shift 2 ;;
	--listen) LISTEN="${2:?--listen needs an address}"; shift 2 ;;
	--password) PASSWORD="${2:?--password needs a value}"; shift 2 ;;
	--no-start) START=0; shift ;;
	--allow-upgrades) ALLOW_UPGRADES=1; shift ;;
	--no-allow-upgrades) ALLOW_UPGRADES=0; shift ;;
	--run-upgrade-request) RUN_REQUEST=1; shift ;; # rackward-upgrade.service
	--uninstall) UNINSTALL=1; shift ;;
	--purge) PURGE=1; shift ;;
	-h | --help) usage; exit 0 ;;
	*) usage >&2; die "unknown option: $1" ;;
	esac
done

[ "$(id -u)" -eq 0 ] || die "run as root"
command -v systemctl >/dev/null || die "systemd is required (systemctl not found)"

remove_upgrade_helper() {
	systemctl disable --now rackward-upgrade.path 2>/dev/null || true
	rm -f "$UP_PATH" "$UP_SERVICE" "$HELPER" "$DATA/upgrade.request" "$DATA/upgrade.result"
	rmdir "$(dirname "$HELPER")" 2>/dev/null || true
}

if [ "$UNINSTALL" -eq 1 ]; then
	say "Removing the Rackward service"
	systemctl disable --now rackward.service 2>/dev/null || true
	remove_upgrade_helper
	rm -f "$UNIT" "$BIN" "$BIN.prev" "$BIN.failed"
	rm -rf "$DROPIN_DIR"
	systemctl daemon-reload
	if [ "$PURGE" -eq 1 ]; then
		rm -rf "$ETC" "$DATA"
		userdel rackward 2>/dev/null || true
		say "Removed config, data and the rackward user"
	else
		say "Kept $ETC and $DATA (use --purge to remove them)"
	fi
	exit 0
fi

# --- downloads --------------------------------------------------------------------
fetch() { # url dest
	if command -v curl >/dev/null; then
		curl -fsSL --retry 3 --connect-timeout 10 --max-time 300 -o "$2" "$1"
	elif command -v wget >/dev/null; then
		wget -q --tries=3 --timeout=30 -O "$2" "$1"
	else
		return 127
	fi
}

need_fetcher() {
	command -v curl >/dev/null || command -v wget >/dev/null && return 0
	if command -v apt-get >/dev/null; then
		say "Installing curl"
		DEBIAN_FRONTEND=noninteractive apt-get update -qq
		DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl ca-certificates >/dev/null
	else
		die "need curl or wget to download a release (or use --binary)"
	fi
}

release_base() { # version
	if [ "$1" = latest ]; then
		echo "https://github.com/$REPO/releases/latest/download"
	else
		echo "https://github.com/$REPO/releases/download/$1"
	fi
}

# fetch_installer VERSION: that release's install.sh into $TMP, checked against its
# SHA256SUMS. On failure WHY says what went wrong.
WHY=""
fetch_installer() {
	local base
	base="$(release_base "$1")"
	need_fetcher
	if ! fetch "$base/install.sh" "$TMP/install.sh" || ! fetch "$base/SHA256SUMS" "$TMP/SHA256SUMS"; then
		WHY="the release couldn't be downloaded"
		return 1
	fi
	if ! (cd "$TMP" && grep ' install.sh$' SHA256SUMS | sha256sum -c --quiet -); then
		WHY="checksum mismatch for install.sh"
		return 1
	fi
}

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# --- the upgrade helper's run (decision 0042) -----------------------------------------
# Started by rackward-upgrade.service when the app asks for a release. The app is
# unprivileged and what it wrote is not trusted here: its files are read and written
# as the rackward user, and only a newer vX.Y.Z from the official release is installed.
answer() { # the line the app logs
	printf '%s\n' "$*" | runuser -u rackward -- tee "$DATA/upgrade.result" >/dev/null || warn "couldn't write the result"
}

refuse() { # version reason
	answer "failed $1 $2"
	die "upgrade request: $2"
}

run_upgrade_request() {
	local req="$DATA/upgrade.request" want have reason
	want="$(runuser -u rackward -- head -c 64 "$req" 2>/dev/null)" || want=""
	rm -f "$req" # first, or the path unit starts this again
	[[ "$want" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || refuse - "the request isn't a release version"
	have="$("$BIN" version | awk '{print $2}')"
	have="${have#v}"
	if [ "$have" = "${want#v}" ] || [ "$(printf '%s\n%s\n' "$have" "${want#v}" | sort -V | tail -n 1)" != "${want#v}" ]; then
		refuse "$want" "not newer than the installed $have"
	fi
	fetch_installer "$want" || refuse "$want" "$WHY"
	say "Upgrading to $want"
	if RACKWARD_REPO="$REPO" RACKWARD_VERSION="$want" RACKWARD_BINARY="" RACKWARD_PASSWORD="" \
		bash "$TMP/install.sh" --version "$want" --allow-upgrades >"$TMP/log" 2>&1; then
		cat "$TMP/log"
		answer "ok $want"
	else
		cat "$TMP/log" >&2
		reason="$(sed 's/\x1b\[[0-9;]*m//g' "$TMP/log" | grep '^error:' | tail -n 1 | cut -c 8-200)"
		answer "failed $want ${reason:-see journalctl -u rackward-upgrade}"
		exit 1
	fi
}

if [ "$RUN_REQUEST" -eq 1 ]; then
	run_upgrade_request
	exit 0
fi

# --- 1. the binary ---------------------------------------------------------------

if [ -n "$BINARY" ]; then
	[ -f "$BINARY" ] || die "--binary $BINARY: no such file"
	cp "$BINARY" "$TMP/rackward"
else
	case "$(uname -m)" in
	x86_64 | amd64) ARCH=amd64 ;;
	aarch64 | arm64) ARCH=arm64 ;;
	*) die "no release binary for $(uname -m); build one with 'make build' and use --binary" ;;
	esac
	BASE="$(release_base "$VERSION")"
	need_fetcher
	say "Downloading rackward-linux-$ARCH ($VERSION)"
	fetch "$BASE/rackward-linux-$ARCH" "$TMP/rackward-linux-$ARCH" ||
		die "download failed: $BASE/rackward-linux-$ARCH (is the repo public? otherwise use --binary)"
	fetch "$BASE/SHA256SUMS" "$TMP/SHA256SUMS" || die "download failed: $BASE/SHA256SUMS"
	(cd "$TMP" && grep " rackward-linux-$ARCH\$" SHA256SUMS | sha256sum -c --quiet -) ||
		die "checksum mismatch for rackward-linux-$ARCH"
	mv "$TMP/rackward-linux-$ARCH" "$TMP/rackward"
fi
chmod 0755 "$TMP/rackward"
"$TMP/rackward" version >/dev/null 2>&1 || die "the binary doesn't run on this machine ($(uname -m))"

# --- 2. user, directories, binary ---------------------------------------------------
if ! id rackward >/dev/null 2>&1; then
	say "Creating the rackward system user"
	useradd --system --home-dir "$DATA" --no-create-home --shell /usr/sbin/nologin rackward
fi
install -d -m 0750 -o rackward -g rackward "$DATA"
install -d -m 0750 -o root -g rackward "$ETC"
UPGRADE=0
NEWBIN=0
[ -x "$BIN" ] && UPGRADE=1
if [ "$UPGRADE" -eq 1 ] && ! cmp -s "$TMP/rackward" "$BIN"; then
	# The version that runs now is kept: `rackward rollback` (or a failed start below) puts it back.
	cp -p "$BIN" "$BIN.prev"
	NEWBIN=1
	say "Kept the previous version as $BIN.prev ($("$BIN.prev" version 2>/dev/null | awk '{print $2}'))"
fi
install -m 0755 "$TMP/rackward" "$BIN"
say "Installed $("$BIN" version)"

# --- 3. config and secrets -----------------------------------------------------------
ENVF="$ETC/rackward.env"
if [ ! -f "$ENVF" ]; then
	install -m 0640 -o root -g rackward /dev/null "$ENVF"
	printf '# Rackward secrets (RACKWARD_* variables), read by the systemd unit.\n# Single-quote values that contain $.\n' >"$ENVF"
fi
if [ -n "$ENV_SRC" ]; then
	[ -f "$ENV_SRC" ] || die "--env $ENV_SRC: no such file"
	say "Adding secrets from $ENV_SRC"
	{
		printf '\n# from %s (%s)\n' "$(basename "$ENV_SRC")" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
		grep -E '^[[:space:]]*(export[[:space:]]+)?RACKWARD_[A-Z0-9_]+=' "$ENV_SRC" | sed -E 's/^[[:space:]]*export[[:space:]]+//'
	} >>"$ENVF"
fi

CFG="$ETC/config.yaml"
NEWCFG=0
if [ -f "$CFG" ]; then
	[ -n "$CONFIG_SRC" ] && warn "$CFG exists; --config ignored (remove it first to replace it)"
elif [ -n "$CONFIG_SRC" ]; then
	[ -f "$CONFIG_SRC" ] || die "--config $CONFIG_SRC: no such file"
	install -m 0640 -o root -g rackward "$CONFIG_SRC" "$CFG"
	NEWCFG=1
	say "Installed $CFG from $CONFIG_SRC"
else
	install -m 0640 -o root -g rackward /dev/null "$CFG"
	cat >"$CFG" <<EOF
# Rackward config, written by install.sh on $(date -u +%Y-%m-%d).
# Add sources on the Sources page in the app (credentials are stored encrypted), or list them
# here; the full reference is config.example.yaml in the repository. Secrets go in
# /etc/rackward/rackward.env as RACKWARD_* variables, never in this file.
server:
  listen: "$LISTEN"
  auth: password        # the first visit to the web page creates the admin account
storage:
  path: $DATA/rackward.db
EOF
	NEWCFG=1
	say "Wrote $CFG"
fi
# What the service will see: the config read with the secrets loaded, from its working directory.
# shellcheck source=/dev/null
run_bin() { (set -a && . "$ENVF" && set +a && cd "$DATA" && "$BIN" "$@"); } # with the service's environment
check() { run_bin check-config -config "$CFG" "$@"; }
INFO="$(check)" || die "$CFG is not valid (see above); fix it and run install.sh again"
field() { printf '%s\n' "$INFO" | awk -v k="$1" '$1 == k { print $2; exit }'; }

# Admin account: by default none is set here, and the first visit to the web page creates it
# (decision 0027). --password presets one instead (user "admin", hash in the env file).
SETUP=0
if [ "$(field auth)" = password ] && [ -z "$PASSWORD" ] && [ "$(field password)" = missing ]; then
	SETUP=1
fi
if [ "$(field auth)" = password ] && [ -n "$PASSWORD" ]; then
	[ "${#PASSWORD}" -ge 8 ] || die "--password: at least 8 characters"
	HASH="$(printf '%s\n' "$PASSWORD" | "$BIN" hash-password)"
	sed -i -E '/^[[:space:]]*RACKWARD_SERVER_ADMIN_PASSWORD_HASH=/d' "$ENVF"
	printf "RACKWARD_SERVER_ADMIN_PASSWORD_HASH='%s'\n" "$HASH" >>"$ENVF"
	say "Admin password set (hash in $ENVF)"
fi
chown root:rackward "$ENVF" "$CFG"
chmod 0640 "$ENVF" "$CFG"
INFO="$(check -ready)" || die "$CFG can't be served yet (see above)"
printf '%s\n' "$INFO" | sed 's/^/    /'

# --- 4. the unit ---------------------------------------------------------------------
# Kept identical to deploy/rackward.service (a test checks it).
cat >"$UNIT" <<'UNIT_EOF'
# Rackward — systemd unit (M9). Installed by deploy/install.sh as
# /etc/systemd/system/rackward.service. Runs the native binary (decision 0002).
#
#   config   /etc/rackward/config.yaml   (root:rackward 0640)
#   secrets  /etc/rackward/rackward.env  (root:rackward 0640, RACKWARD_* variables)
#   data     /var/lib/rackward           (database, secret.key, faceplates/, catalog/)
#
# Local changes go in a drop-in (systemctl edit rackward), not in this file:
# install.sh overwrites it on upgrade.
[Unit]
Description=Rackward homelab discovery, topology and alerts
Documentation=https://github.com/Bestbow35/rackward
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
User=rackward
Group=rackward
EnvironmentFile=-/etc/rackward/rackward.env
ExecStart=/usr/local/bin/rackward serve -config /etc/rackward/config.yaml
WorkingDirectory=/var/lib/rackward
StateDirectory=rackward
StateDirectoryMode=0750
UMask=0027
Restart=on-failure
RestartSec=5s
TimeoutStopSec=30s

# ICMP service checks: raw sockets when unprivileged ping is refused.
AmbientCapabilities=CAP_NET_RAW
CapabilityBoundingSet=CAP_NET_RAW
NoNewPrivileges=true

# Sandboxing. These need mount namespaces; in an unprivileged LXC turn on
# "nesting" (the LXC helper does). install.sh adds a drop-in that relaxes them
# if the service can't start because of them (status 226/NAMESPACE).
ProtectSystem=strict
ReadWritePaths=/var/lib/rackward
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictNamespaces=true
RestrictRealtime=true
RestrictSUIDSGID=true
LockPersonality=true
MemoryDenyWriteExecute=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
UNIT_EOF
systemctl daemon-reload

# The upgrade helper (decision 0042): only root can put it there. Once there, later
# runs keep it in step with this script.
if [ -z "$ALLOW_UPGRADES" ] && [ -f "$HELPER" ]; then
	ALLOW_UPGRADES=1
fi
if [ "$ALLOW_UPGRADES" = 1 ]; then
	SELF="${BASH_SOURCE[0]:-}"
	if [ -n "$SELF" ] && [ -f "$SELF" ]; then
		cp "$SELF" "$TMP/helper.sh"
	else # piped into bash: the same release's installer
		fetch_installer "$VERSION" || die "--allow-upgrades: $WHY"
		cp "$TMP/install.sh" "$TMP/helper.sh"
	fi
	install -d -m 0755 "$(dirname "$HELPER")"
	install -m 0755 "$TMP/helper.sh" "$HELPER"
	cat >"$UP_SERVICE" <<EOF
# Written by install.sh --allow-upgrades: installs the newer release Rackward asked for.
[Unit]
Description=Upgrade Rackward to the release asked for in the app
Wants=network-online.target
After=network-online.target

[Service]
Type=oneshot
Environment=RACKWARD_REPO=$REPO
ExecStart=$HELPER --run-upgrade-request
TimeoutStartSec=15min
EOF
	cat >"$UP_PATH" <<EOF
# Written by install.sh --allow-upgrades: watches for a request from Rackward.
[Unit]
Description=Watch for an upgrade asked for in Rackward

[Path]
PathExists=$DATA/upgrade.request

[Install]
WantedBy=multi-user.target
EOF
	systemctl daemon-reload
	systemctl enable --now rackward-upgrade.path >/dev/null 2>&1 || warn "couldn't start rackward-upgrade.path"
	say "Newer releases can be installed from the app, with its Update button (--no-allow-upgrades turns that off)"
elif [ "$ALLOW_UPGRADES" = 0 ]; then
	remove_upgrade_helper
	systemctl daemon-reload
fi

if [ "$START" -eq 0 ]; then
	systemctl enable rackward.service >/dev/null 2>&1
	say "Installed; start it with: systemctl start rackward"
	exit 0
fi

# --- 5. start and wait ---------------------------------------------------------------
LISTEN_ADDR="$(field listen)"
PORT="${LISTEN_ADDR##*:}"
HOST="${LISTEN_ADDR%:*}"
HOST="${HOST#[}"
HOST="${HOST%]}"
case "$HOST" in "" | 0.0.0.0 | ::) HOST=127.0.0.1 ;; esac

healthy() { # GET /healthz over bash's /dev/tcp: no curl needed
	local reply
	reply="$(timeout 3 bash -c "exec 3<>/dev/tcp/$HOST/$PORT && printf 'GET /healthz HTTP/1.0\r\nHost: localhost\r\n\r\n' >&3 && cat <&3" 2>/dev/null)" || return 1
	case "$reply" in *'"status":"ok"'*) return 0 ;; esac
	return 1
}

updating() { # the app is changing the database: its copy has no finished record yet (decision 0167)
	local f
	f="$(printf '%s\n' "$INFO" | sed -n 's/^storage //p' | head -n 1)" # the config may keep it in another folder
	case "${f:=$DATA/rackward.db}" in /*) ;; *) f="$DATA/$f" ;; esac
	f="$f.pre-upgrade"
	[ -f "$f" ] || return 1
	[ -f "$f.json" ] || return 0
	grep -q '"unfinished": true' "$f.json"
}

wait_healthy() { # tries, a second apart; not counted while the same process changes the database, up to 10 minutes
	local n=0 pid="" now end=$((SECONDS + 600))
	while [ "$n" -lt "$1" ]; do
		healthy && return 0
		systemctl is-failed --quiet rackward.service && return 1
		now=0
		if [ "$SECONDS" -lt "$end" ] && updating; then
			now="$(systemctl show -p MainPID --value rackward.service)" || now=0
			if [ -z "$pid" ] && [ "${now:-0}" != 0 ]; then
				pid="$now"
				say "It is updating the database; that can take a few minutes with a large one"
			fi
		fi
		# One that ended and was started again isn't getting anywhere: that counts.
		if [ "${now:-0}" = 0 ] || [ "$now" != "$pid" ]; then n=$((n + 1)); fi
		sleep 1
	done
	return 1
}

if [ "$UPGRADE" -eq 1 ]; then
	say "Restarting rackward"
	systemctl enable rackward.service >/dev/null 2>&1
	systemctl restart rackward.service
else
	say "Starting rackward"
	systemctl enable --now rackward.service >/dev/null 2>&1 || true
fi

if ! wait_healthy 30; then
	if [ "$(systemctl show -p ExecMainStatus --value rackward.service)" = 226 ]; then
		warn "the sandbox options need mount namespaces this container doesn't allow (enable 'nesting' on the LXC to keep them); relaxing them"
		install -d -m 0755 "$DROPIN_DIR"
		cat >"$DROPIN_DIR/10-no-namespaces.conf" <<'EOF'
# Written by install.sh: this container can't create mount namespaces, so the
# sandbox options that need them are off. Turn on LXC "nesting" and delete this file.
[Service]
ProtectSystem=no
ReadWritePaths=
ProtectHome=no
PrivateTmp=no
PrivateDevices=no
ProtectKernelTunables=no
ProtectKernelModules=no
ProtectKernelLogs=no
ProtectControlGroups=no
ProtectClock=no
ProtectHostname=no
RestrictNamespaces=no
EOF
		systemctl daemon-reload
		systemctl reset-failed rackward.service
		systemctl restart rackward.service
		wait_healthy 30 || true
	fi
fi
if ! healthy && [ "$NEWBIN" -eq 1 ] && [ -x "$BIN.prev" ]; then
	# An upgrade that doesn't start (a failed migration puts the database back
	# by itself): back to the previous version and its database.
	journalctl -u rackward.service -n 30 --no-pager >&2 || true
	warn "the new version did not start: rolling back to the previous one"
	systemctl stop rackward.service 2>/dev/null || true
	if ! run_bin rollback -config "$CFG" -binary "$BIN" -yes -no-service; then
		warn "rackward rollback failed; putting the previous binary back by hand"
		mv -f "$BIN" "$BIN.failed" && mv -f "$BIN.prev" "$BIN"
	fi
	chown -R rackward:rackward "$DATA"
	systemctl reset-failed rackward.service 2>/dev/null || true
	systemctl restart rackward.service
	if wait_healthy 30; then
		die "the upgrade failed and was rolled back: $("$BIN" version) is running again (the new binary is kept as $BIN.failed; log above)"
	fi
	die "the upgrade failed and the rollback did not start either (log: journalctl -u rackward; systemctl status rackward)"
fi
if ! healthy; then
	journalctl -u rackward.service -n 30 --no-pager >&2 || true
	die "rackward did not come up on port $PORT (log above; systemctl status rackward)"
fi

IP="$HOST"
if [ "$IP" = 127.0.0.1 ]; then
	IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
	[ -n "$IP" ] || IP="$(hostname)"
fi
echo
say "Rackward is running: http://$IP:$PORT"
if [ "$SETUP" -eq 1 ]; then
	echo "    next: open that address and create your admin account (the first visitor does,"
	echo "    so do it now). Forgot the password later? rackward reset-login, then open it again."
fi
if [ "$NEWCFG" -eq 1 ] && [ -z "$CONFIG_SRC" ]; then
	echo "    then: follow Get started in the app; each source has its own step-by-step guide"
fi
echo "    updates: the app asks once whether to tell you about new releases (say yes to hear of them)"
if [ -f "$HELPER" ]; then
	echo "    to update later: press Update in the app, or run this installer again"
else
	echo "    to update later: run this installer again (README, \"Updating\"), or once with --allow-upgrades to get an Update button in the app"
fi
echo "    logs: journalctl -u rackward -f    config: $CFG"
