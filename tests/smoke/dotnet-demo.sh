#!/usr/bin/env bash
# dotnet-demo.sh - the M48 demo (W48-S10, make dotnet-demo-smoke): serves
# the pinned NuGet packages with tests/smoke/nuget-feed.py, starts
# tests/smoke/dotnetdemo-host.py on a forwarded port, and boots <img>
# through net-smoke.sh (its HTTP and TLS servers, big.bin and the test CA
# as ca.pem; QEMU_EXTRA names the disks): burrow builds and tests
# tests/dotnet/demo from the feed, then in dwm Demo.Web fetches big.bin over
# HTTPS and counts primes on every CPU, demo.ps1 checks its report and
# Demo.View shows it, and the host checks the report through hostfwd.
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
#
# Usage: tests/smoke/dotnet-demo.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-1800}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
FEED_DIR="${DOTNET_CACHE:-$HOME/.cache/burrow-dotnet}/feed"
[ -d "$FEED_DIR" ] || { echo "DOTNET DEMO FAIL: no $FEED_DIR (make nuget-packages)"; exit 1; }
FPORT=$(free_port)
python3 tests/smoke/nuget-feed.py "$FPORT" "$FEED_DIR" "http://10.0.2.2:$FPORT" > "$W/dotnet-demo-feed.log" 2>&1 &
FEED=$!
FWD=$(free_port)
python3 tests/smoke/dotnetdemo-host.py "$FWD" "$W/net-www" "${SMP:-4}" > "$W/dotnet-demo-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST $FEED 2>/dev/null || true' EXIT
for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $FPORT))" 2>/dev/null && break; sleep 0.1; done
NET_SED="s/@FPORT@/$FPORT/g" NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000" \
  tests/smoke/net-smoke.sh "$B" "$IMG" dotnet-demo "$TIMEOUT"
status=0
wait $HOST || status=$?
cat "$W/dotnet-demo-host.log"
[ "$status" -eq 0 ] || { echo "DOTNET DEMO FAIL: the host's check of the report failed"; exit 1; }
gets=$(grep -c '" 200 ' "$W/dotnet-demo-feed.log" || true)
[ "$gets" -gt 0 ] || { echo "DOTNET DEMO FAIL: NuGet fetched nothing from the host's feed"; exit 1; }
grep -q 'GET /big.bin HTTP/1.1" 200' "$W/net-tls.log" \
  || { echo "DOTNET DEMO FAIL: the host's TLS server never served big.bin"; exit 1; }
echo "DOTNET DEMO PASS (the demo built and tested from $gets files of the host's feed; an HTTPS fetch, primes on every CPU, PowerShell's checks, an Avalonia view in dwm and a report the host checked)"
