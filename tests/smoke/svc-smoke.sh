#!/usr/bin/env bash
# svc-smoke.sh - the service supervisor (W38-S06, make svc-smoke): boots
# <img> (go-svc.img: kargs svc login) on <root> (an ext2 root disk, as hdb)
# with the NETDATA disk as hdc, free host ports forwarded to dropbear's 22
# and httpd's 80. The console's keys (tests/smoke/keys/svc.keys) read every
# service's sandbox and drive svc; meanwhile tests/smoke/svc-host.py fetches
# httpd's page and logs in over ssh, and leaves the file the keys wait for.
# The host's ssh work directory is on Linux's file system (ssh-smoke.sh).
#
# Usage: tests/smoke/svc-smoke.sh <build-dir> <img> <root.img> [timeout]
set -euo pipefail
B="$1" IMG="$2" ROOT="$3" TIMEOUT="${4:-300}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/svc-smoke"
[ -n "${SMOKE_OUT:-}" ] && WORK="${NET_CACHE:-$HOME/.cache/burrow-net}/par/$(echo "$SMOKE_OUT" | tr / _)/svc-smoke"
P=$(free_port)
Q=$(free_port)
python3 tests/smoke/svc-host.py "$P" "$Q" "$WORK" > "$W/svc-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST 2>/dev/null || true' EXIT
QEMU_EXTRA="-drive file=$ROOT,format=raw,if=ide,index=1,media=disk -drive file=$B/net-data.img,format=raw,if=ide,index=2,media=disk -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$P-:22,hostfwd=tcp:127.0.0.1:$Q-:80" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/svc.txt "$TIMEOUT" tests/smoke/keys/svc.keys
status=0
wait $HOST || status=$?
cat "$W/svc-host.log"
exit $status
