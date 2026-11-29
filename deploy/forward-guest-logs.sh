#!/usr/bin/env bash
# Rackward — send every guest's syslog to Rackward (decision 0021).
#
# Run as root on a Proxmox VE host:
#   bash forward-guest-logs.sh 10.0.0.5:5514            # Rackward's address and syslog port
#   bash forward-guest-logs.sh 10.0.0.5:5514 --skip 108  # leave out guests (e.g. Rackward's own CT)
#
# For every running container (pct exec) and every running VM with a working
# QEMU guest agent (qm guest exec): Debian / Ubuntu get rsyslog (installed if
# missing), /etc/rsyslog.d/90-rackward.conf and an rsyslog restart (VMs also
# get the guest agent enabled at boot); OpenWrt gets its built-in remote log
# set with uci. Then SSH
# logins, sudo, failed services… reach Rackward's Logs page under each guest.
#
# A VM whose guest agent doesn't answer can't be reached from the host: the
# script turns the agent option on in Proxmox if it's off and prints what's
# left for that VM (install qemu-guest-agent inside it, then shut it down and
# start it — a reboot from inside isn't enough). Nothing is ever restarted.
#
# Safe to run again. Undo in a guest:
#   rm /etc/rsyslog.d/90-rackward.conf && systemctl restart rsyslog
set -u

usage() { sed -n '2,21p' "$0" | sed 's/^# \{0,1\}//'; }

TARGET=""
SKIP=","
while [ $# -gt 0 ]; do
	case "$1" in
	--skip) SKIP=",${2:?--skip needs guest IDs, e.g. 108 or 108,110},"; shift 2 ;;
	-h | --help) usage; exit 0 ;;
	-*) echo "unknown option $1" >&2; exit 2 ;;
	*) TARGET="$1"; shift ;;
	esac
done
case "$TARGET" in
*:[0-9]*) ;;
*) usage >&2; echo >&2; echo "give Rackward's syslog address as host:port, e.g. 10.0.0.5:5514" >&2; exit 2 ;;
esac
[ "$(id -u)" = 0 ] || { echo "run as root on the Proxmox host" >&2; exit 1; }
if ! command -v pct >/dev/null || ! command -v qm >/dev/null; then
	echo "pct / qm not found: run this on a Proxmox VE host" >&2
	exit 1
fi

# What runs inside each guest (POSIX sh). @TARGET@, @HOST@, @PORT@ and @MODE@ are filled in below.
INNER='if command -v uci >/dev/null 2>&1; then
	uci set system.@system[0].log_ip="@HOST@"; uci set system.@system[0].log_port="@PORT@"; uci set system.@system[0].log_proto=udp
	uci commit system && /etc/init.d/log restart >/dev/null 2>&1 && echo "forwarding (OpenWrt)"; exit 0
fi
command -v apt-get >/dev/null 2>&1 || { echo "not Debian/Ubuntu/OpenWrt: skipped"; exit 0; }
export DEBIAN_FRONTEND=noninteractive
if ! command -v rsyslogd >/dev/null 2>&1; then
	apt-get update -qq >/dev/null 2>&1 || { echo "FAILED: apt-get update (no internet in the guest?)"; exit 0; }
	apt-get install -y -qq rsyslog >/dev/null 2>&1 || { echo "FAILED: apt-get install rsyslog"; exit 0; }
fi
mkdir -p /etc/rsyslog.d
echo "*.info;auth,authpriv.*  @@@TARGET@" > /etc/rsyslog.d/90-rackward.conf
if [ "@MODE@" = vm ]; then systemctl enable qemu-guest-agent >/dev/null 2>&1 || true; fi
systemctl enable rsyslog >/dev/null 2>&1 || true
if systemctl restart rsyslog; then echo "forwarding"; else echo "FAILED: rsyslog did not restart"; fi'

inner() {
	local s="${INNER//@TARGET@/$TARGET}"
	s="${s//@HOST@/${TARGET%:*}}"
	s="${s//@PORT@/${TARGET##*:}}"
	printf '%s' "${s//@MODE@/$1}"
}

# qm guest exec answers JSON; print what the command wrote.
agent_out() {
	perl -MJSON::PP=decode_json -0e 'my $r = eval { decode_json(<STDIN>) } or exit;
		print $r->{"out-data"} // "", $r->{"err-data"} // ""'
}

skipped() { case "$SKIP" in *",$1,"*) return 0 ;; esac; return 1; }

ok=0
todo=()

echo "Sending guest logs to $TARGET"
echo
echo "Containers"
for id in $(pct list | awk 'NR>1 && $2=="running" {print $1}'); do
	printf '  CT %-5s %-22s ' "$id" "$(pct config "$id" | sed -n 's/^hostname: //p')"
	if skipped "$id"; then echo "skipped (--skip)"; continue; fi
	r=$(pct exec "$id" -- sh -c "$(inner ct)" 2>&1 | tail -n 1)
	echo "$r"
	case "$r" in forwarding*) ok=$((ok + 1)) ;; FAILED*) todo+=("CT $id: $r") ;; esac
done

echo
echo "VMs"
for id in $(qm list | awk 'NR>1 && $3=="running" {print $1}'); do
	printf '  VM %-5s %-22s ' "$id" "$(qm config "$id" | sed -n 's/^name: //p')"
	if skipped "$id"; then echo "skipped (--skip)"; continue; fi
	if ! qm agent "$id" ping >/dev/null 2>&1; then
		agent=$(qm config "$id" | sed -n 's/^agent: //p')
		case "$agent" in
		1* | *enabled=1*)
			echo "guest agent on in Proxmox but not answering"
			todo+=("VM $id: install the guest agent inside it (Debian/Ubuntu: apt install qemu-guest-agent; OpenWrt: opkg install qemu-ga or apk add qemu-ga) and start it; if it's installed, shut the VM down and start it; then run this again")
			;;
		*)
			if qm set "$id" --agent enabled=1 >/dev/null 2>&1; then
				echo "guest agent was off: turned on in Proxmox"
			else
				echo "guest agent off (couldn't turn it on)"
			fi
			todo+=("VM $id: install the guest agent inside it (Debian/Ubuntu: apt install qemu-guest-agent; OpenWrt: opkg install qemu-ga or apk add qemu-ga), then shut it down and start it from Proxmox (a reboot from inside isn't enough), then run this again")
			;;
		esac
		continue
	fi
	if qm guest cmd "$id" get-osinfo 2>/dev/null | grep -q mswindows; then echo "Windows: skipped"; continue; fi
	r=$(qm guest exec "$id" --timeout 300 -- sh -c "$(inner vm)" 2>&1 | agent_out | tail -n 1)
	echo "${r:-no answer from the guest agent}"
	case "$r" in forwarding*) ok=$((ok + 1)) ;; FAILED*) todo+=("VM $id: $r") ;; esac
done

echo
echo "$ok guest(s) forwarding to $TARGET."
if [ ${#todo[@]} -gt 0 ]; then
	echo
	echo "Still to do:"
	printf '  - %s\n' "${todo[@]}"
fi
