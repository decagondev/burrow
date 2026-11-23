#!/usr/bin/env bash
# python-demo.sh - the M29 demo (W29-S06, make python-demo-smoke): burrow
# logs in on go-unix.img (an ext2 root on virtio-blk, the PYDATA and PYTESTS
# disks on virtio-blk, NETDATA on IDE) and works in Python: the REPL, a venv
# on the ext2 home that pip fills with the host's wheel (mkwheel.py, served
# by net-smoke.sh's http.server), and tests/py/demo.py, which fetches over
# HTTPS from the host's TLS server, runs a pool on every CPU and serves a
# report that tests/smoke/pydemo-host.py fetches through hostfwd and checks.
# Afterwards the host's own logs must show what it served Burrow: the
# wheel, and big.bin over TLS. Fails unless every side passes. Needs nothing
# beyond the host: no internet.
#
# Usage: tests/smoke/python-demo.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-1500}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
rm -rf "$W/py-wheels" && python3 tests/smoke/mkwheel.py "$W/py-wheels/wheels" > /dev/null
export NET_WWW_MORE="$W/py-wheels"
FWD=$(free_port)
# net-smoke.sh makes net-www (big.bin) before Burrow boots; the host side reads it after the report
python3 tests/smoke/pydemo-host.py "$FWD" "$W/net-www" "${SMP:-4}" > "$W/python-demo-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST 2>/dev/null || true' EXIT
NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000" tests/smoke/net-smoke.sh "$B" "$IMG" python-demo "$TIMEOUT"
status=0
wait $HOST || status=$?
cat "$W/python-demo-host.log"
[ "$status" -eq 0 ] || { echo "PYTHON DEMO FAIL: the host's check of the report failed"; exit 1; }
grep -q 'GET /wheels/burrowhello-1.0-py3-none-any.whl HTTP/1.1" 200' "$W/net-www.log" \
  || { echo "PYTHON DEMO FAIL: the host's http.server never served the wheel"; exit 1; }
grep -q 'GET /big.bin HTTP/1.1" 200' "$W/net-tls.log" \
  || { echo "PYTHON DEMO FAIL: the host's TLS server never served big.bin"; exit 1; }
echo "PYTHON DEMO PASS (burrow's REPL, a venv with the host's wheel, an HTTPS fetch, a pool and a report the host checked)"
