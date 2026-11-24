#!/usr/bin/env bash
# node-net.sh - Node on the network (W31-S04, make node-net-smoke):
# net-smoke.sh's host servers (http.server, the TLS server and its test CA)
# for tests/node/net_check.js in Burrow, plus a host port forwarded
# (hostfwd) to tests/node/serve.js on 8000 in Burrow, which serves the
# NODETESTS disk; tests/smoke/fetch.py's sha form fetches net_check.js
# through it, checks its sha256 against tests/node/net_check.js and asks
# for /nodenet-done. Fails unless both sides pass. Needs nothing beyond the
# host: no internet.
#
# Usage: tests/smoke/node-net.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-600}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
FWD=$(free_port)
python3 tests/smoke/fetch.py sha "$FWD" net_check.js tests/node/net_check.js nodenet-done > "$W/node-net-fetch.log" 2>&1 &
FETCH=$!
trap 'kill $FETCH 2>/dev/null || true' EXIT
NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000" tests/smoke/net-smoke.sh "$B" "$IMG" node-net "$TIMEOUT"
status=0
wait $FETCH || status=$?
cat "$W/node-net-fetch.log"
[ "$status" -eq 0 ] || { echo "NODE NET FAIL: the host's fetch from serve.js failed"; exit 1; }
echo "NODE NET PASS (http, https, fetch, net echo servers and names in Burrow; the host fetched from Node's server)"
