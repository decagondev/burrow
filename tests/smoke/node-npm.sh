#!/usr/bin/env bash
# node-npm.sh - npm and a native addon on Burrow (W31-S05, make
# node-npm-smoke): a registry on the host (tests/smoke/npm-registry.py) over
# the tarballs scripts/npm-packages.sh pinned and burrow-addon (tests/node/
# addon, packed here with Burrow's own npm), its port written into the keys
# file, then <img> on QEMU's user network, where burrow npm-installs them
# into a home, npx runs semver, node-gyp builds the addon with Burrow's g++
# and tests/node/npm_check.js loads all of it. Fails unless the boot passes
# and the registry served every tarball. Needs nothing beyond the host: no
# internet.
#
# Usage: tests/smoke/node-npm.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-1800}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
REG="$W/npm-registry"
rm -rf "$REG" && mkdir -p "$REG"
cp "${NPM_CACHE:-$HOME/.cache/burrow-node/npm}"/*.tgz "$REG"/
"$B/node-root/bin/npm" pack --silent --pack-destination "$REG" tests/node/addon > /dev/null
PORT=$(free_port)
python3 tests/smoke/npm-registry.py "$PORT" "$REG" "http://host:$PORT" > "$W/npm-registry.log" 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null || true' EXIT
for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $PORT))" 2>/dev/null && break; sleep 0.1; done
sed "s/@PORT@/$PORT/g" tests/smoke/keys/node-npm.keys > "$W/node-npm.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/node-npm.txt "$TIMEOUT" "$W/node-npm.keys"
for t in "$REG"/*.tgz; do
  grep -q "GET /[^ ]*/-/$(basename "$t") HTTP/1.1\" 200" "$W/npm-registry.log" \
    || { echo "NODE NPM FAIL: the registry never served $(basename "$t")"; exit 1; }
done
echo "NODE NPM PASS (npm installed $(ls "$REG" | wc -l) packages from the host's registry; npx ran semver; the addon built on Burrow loaded)"
