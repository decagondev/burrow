#!/usr/bin/env bash
# jail-smoke.sh - jails (W39-S07, make jail-smoke): two jail roots (busybox,
# a page for jail a) are written into a copy of <root> under /jails, with
# the host's web port in /etc/jail-host-port; <img> (go-svc.img) boots on it
# with a free host port forwarded to the guest's 8090, jail a's published
# port. The keys (tests/smoke/keys/jail.keys) run jail a's httpd and jail
# b's checks, exec into a, list and stop; meanwhile tests/smoke/jail-host.py
# serves the outside page and fetches jail a's page through the forward.
#
# Usage: tests/smoke/jail-smoke.sh <build-dir> <img> <root.img> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-300}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
P=$(free_port)
H=$(free_port)
D=$(mktemp -d)
trap 'rm -rf "$D"; kill $HOST 2>/dev/null || true' EXIT
echo "jail a page" > "$D/index.html"
echo "$H" > "$D/port"
cmds="mkdir /jails"
for j in a b; do
  cmds="$cmds
mkdir /jails/$j
mkdir /jails/$j/bin
mkdir /jails/$j/proc
mkdir /jails/$j/tmp
mkdir /jails/$j/dev
mkdir /jails/$j/etc
write $B/busybox /jails/$j/bin/busybox
sif /jails/$j/bin/busybox mode 0100755
symlink /jails/$j/bin/sh /bin/busybox"
done
cmds="$cmds
mkdir /jails/a/www
write $D/index.html /jails/a/www/index.html
write $D/port /etc/jail-host-port"
printf '%s\n' "$cmds" | PATH="$PATH:/usr/sbin:/sbin" debugfs -w "$ROOT" >/dev/null 2>&1
python3 tests/smoke/jail-host.py "$P" "$H" > "$W/jail-host.log" 2>&1 &
HOST=$!
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$P-:8090" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/jail.txt "$TIMEOUT" tests/smoke/keys/jail.keys
status=0
wait $HOST || status=$?
cat "$W/jail-host.log"
exit $status
