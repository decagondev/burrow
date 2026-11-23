#!/usr/bin/env bash
# python-net.sh - Python on the network (W29-S04, make python-net-smoke):
# net-smoke.sh's host servers (http.server, the TLS server and its test CA)
# for tests/py/net_check.py in Burrow, plus a host port forwarded (hostfwd)
# to Python's http.server on 8000 in Burrow, which serves the PYTESTS disk;
# tests/smoke/fetch.py's sha form fetches census.py through it and checks
# its sha256 against tests/py/census.py. W29-S05: a venv in Burrow's /tmp
# installs a wheel the host makes (mkwheel.py) with pip from the host's
# http.server, and its console script runs. Fails unless both sides pass.
# Needs nothing beyond the host: no internet.
#
# Usage: tests/smoke/python-net.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-600}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
# W29-S05: a wheel for pip (tests/smoke/mkwheel.py), served at /wheels/
rm -rf "$W/py-wheels" && python3 tests/smoke/mkwheel.py "$W/py-wheels/wheels" > /dev/null
export NET_WWW_MORE="$W/py-wheels"
FWD=$(free_port)
python3 tests/smoke/fetch.py sha "$FWD" census.py tests/py/census.py > "$W/python-net-fetch.log" 2>&1 &
FETCH=$!
trap 'kill $FETCH 2>/dev/null || true' EXIT
NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000" tests/smoke/net-smoke.sh "$B" "$IMG" python-net "$TIMEOUT"
status=0
wait $FETCH || status=$?
cat "$W/python-net-fetch.log"
[ "$status" -eq 0 ] || { echo "PYTHON NET FAIL: the host's fetch from http.server failed"; exit 1; }
echo "PYTHON NET PASS (urllib, TLS, asyncio, names and pip in Burrow; the host fetched from its http.server)"
