#!/usr/bin/env bash
# dotnet-smoke.sh - .NET on Burrow (W48-S02, make dotnet-smoke): serves
# scripts/nuget-packages.sh's pinned packages with tests/smoke/nuget-feed.py
# on a free loopback port, puts the port into the keys file, and boots
# go-unix.img on QEMU's user network, where the host is 10.0.2.2: burrow
# runs tests/dotnet/check.sh from the DOTNETTESTS disk with that feed as
# NuGet's only source (feed URLs name 10.0.2.2; the host's own run of
# check.sh, made by the Makefile, used 127.0.0.1). Needs nothing beyond
# the host: no internet. W48-S09: <name> picks another smoke that builds
# from the feed (avalonia: keys/avalonia.keys, expect/avalonia.txt).
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S02, S09).
#
# Usage: tests/smoke/dotnet-smoke.sh <timeout> [name]   (QEMU_EXTRA names the disks)
set -euo pipefail
TIMEOUT="${1:-900}"
NAME="${2:-dotnet}"
B=build
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
FEED_DIR="${DOTNET_CACHE:-$HOME/.cache/burrow-dotnet}/feed"
[ -d "$FEED_DIR" ] || { echo "DOTNET SMOKE FAIL: no $FEED_DIR (make nuget-packages)"; exit 1; }
PORT=$(free_port)
python3 tests/smoke/nuget-feed.py "$PORT" "$FEED_DIR" "http://10.0.2.2:$PORT" > "$W/$NAME-feed.log" 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null || true' EXIT
for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $PORT))" 2>/dev/null && break; sleep 0.1; done
sed "s/@PORT@/$PORT/g" "tests/smoke/keys/$NAME.keys" > "$W/$NAME.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} $(nic_args "")" \
  tests/smoke/smoke.sh "$B/go-unix.img" "tests/smoke/expect/$NAME.txt" "$TIMEOUT" "$W/$NAME.keys"
echo "${NAME^^} SMOKE: $(grep -c '" 200 ' "$W/$NAME-feed.log" || true) files fetched by Burrow from the host's feed"
