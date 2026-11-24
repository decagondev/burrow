#!/usr/bin/env bash
# node-npm.sh - npm and a native addon on Burrow (W31-S05, make
# node-npm-smoke): a registry on the host (tests/smoke/npm-serve.sh over
# npm-registry.py: the tarballs scripts/npm-packages.sh pinned and
# burrow-addon, packed here with the build's own npm), its port written into
# the keys file, then <img> on QEMU's user network, where burrow
# npm-installs them into a home, npx runs semver, node-gyp builds the addon
# with Burrow's g++ and tests/node/npm_check.js loads all of it. Fails unless
# the boot passes and the registry served every tarball. Needs nothing
# beyond the host: no internet.
#
# Usage: tests/smoke/node-npm.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-1800}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
. tests/smoke/npm-serve.sh
npm_serve "$B" "$W"
trap 'kill $NPM_SERVER 2>/dev/null || true' EXIT
sed "s/@PORT@/$NPM_PORT/g" tests/smoke/keys/node-npm.keys > "$W/node-npm.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/node-npm.txt "$TIMEOUT" "$W/node-npm.keys"
npm_served "$W/npm-registry.log" || { echo "NODE NPM FAIL: see $W/npm-registry.log"; exit 1; }
echo "NODE NPM PASS (npm installed $(ls "$NPM_REG" | wc -l) packages from the host's registry; npx ran semver; the addon built on Burrow loaded)"
