#!/usr/bin/env bash
# node-demo.sh - the M31 demo (W31-S06, make node-demo-smoke): burrow logs
# in on go-unix.img (an ext2 root, NODEDATA, GCCDATA, PYDATA and NODETESTS on
# virtio-blk) and works in Node: npm installs semver, debug, chalk and
# burrow-addon from the host's registry (npm-serve.sh; node-gyp builds the
# addon with Burrow's g++), and tests/node/demo.js fetches over HTTPS from
# net-smoke.sh's TLS server, runs a worker pool on every CPU, uses what npm
# installed and serves a report that tests/smoke/nodedemo-host.py fetches
# through hostfwd and checks. Afterwards the host's logs must show what it
# served Burrow: every npm tarball, and big.bin over TLS. Fails unless every
# side passes. Needs nothing beyond the host: no internet.
#
# Usage: tests/smoke/node-demo.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-1500}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
. tests/smoke/npm-serve.sh
npm_serve "$B" "$W"
FWD=$(free_port)
# net-smoke.sh makes net-www (big.bin) before Burrow boots; the host side reads it after the report
python3 tests/smoke/nodedemo-host.py "$FWD" "$W/net-www" "${SMP:-4}" > "$W/node-demo-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST $NPM_SERVER 2>/dev/null || true' EXIT
NET_SED="s/@NPMPORT@/$NPM_PORT/g" NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000" \
  tests/smoke/net-smoke.sh "$B" "$IMG" node-demo "$TIMEOUT"
status=0
wait $HOST || status=$?
cat "$W/node-demo-host.log"
[ "$status" -eq 0 ] || { echo "NODE DEMO FAIL: the host's check of the report failed"; exit 1; }
npm_served "$W/npm-registry.log" || { echo "NODE DEMO FAIL: see $W/npm-registry.log"; exit 1; }
grep -q 'GET /big.bin HTTP/1.1" 200' "$W/net-tls.log" \
  || { echo "NODE DEMO FAIL: the host's TLS server never served big.bin"; exit 1; }
echo "NODE DEMO PASS (npm with an addon built on Burrow, an HTTPS fetch, a worker pool and a report the host checked)"
