#!/usr/bin/env bash
# net-serve.sh - servers inside Burrow (W17-S05): boots <img> with a fresh
# home disk and two ports forwarded from the host (QEMU's hostfwd, on free
# loopback ports) to busybox httpd (8080) and goserve (8081) in Burrow,
# runs tests/smoke/fetch.py against them while the keys file starts,
# restarts and stops the servers, and fails unless both sides pass.
#
# Usage: tests/smoke/net-serve.sh <build-dir> <img> <home-img> [timeout]
set -euo pipefail
B="$1" IMG="$2" HOME_DISK="$3" TIMEOUT="${4:-240}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
# Two free loopback ports, taken while both are held, so they differ (BUG-0037).
free2() { python3 -c 'import socket; s = [socket.socket() for _ in "ab"]; [x.bind(("127.0.0.1", 0)) for x in s]; print(*[x.getsockname()[1] for x in s])'; }
if [ -n "${PORT_BASE:-}" ]; then P1=$(free_port); P2=$(free_port); else read -r P1 P2 < <(free2); fi
python3 tests/smoke/fetch.py "$P1" "$P2" workbench hello.c 50 > "$W/net-serve-fetch.log" 2>&1 &
FETCH=$!
trap 'kill $FETCH 2>/dev/null || true' EXIT
NIC="-nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$P1-:8080,hostfwd=tcp:127.0.0.1:$P2-:8081"
QEMU_EXTRA="-drive file=$HOME_DISK,format=raw,if=ide,index=1,media=disk $NIC" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/net-serve.txt "$TIMEOUT" tests/smoke/keys/net-serve.keys
status=0
wait $FETCH || status=$?
cat "$W/net-serve-fetch.log"
[ "$status" -eq 0 ] || { echo "NET SERVE FAIL: the host's fetches failed"; exit 1; }
echo "NET SERVE PASS (the host fetched from httpd, a restarted httpd and goserve)"
