#!/usr/bin/env bash
# dotnet-net.sh - .NET on the network (W48-S06, make dotnet-net-smoke):
# net-smoke.sh's host servers (http.server, the TLS server and its test CA)
# for tests/dotnet/net/NetCheck, built and run on Burrow, plus two host
# ports forwarded (hostfwd) to tests/dotnet/net/Serve, a Kestrel server
# also built on Burrow, on 8000 (HTTP) and 8443 (HTTPS);
# tests/smoke/dotnet-net-host.py fetches Serve's Program.cs over both,
# checks its sha256 against the repository's and asks for /dotnetnet-done.
# Fails unless both sides pass. Needs nothing beyond the host: no internet.
#
# Usage: tests/smoke/dotnet-net.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-900}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
FWD=$(free_port) TLSFWD=$(free_port)
python3 tests/smoke/dotnet-net-host.py "$FWD" "$TLSFWD" net/Serve/Program.cs tests/dotnet/net/Serve/Program.cs \
  > "$W/dotnet-net-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST 2>/dev/null || true' EXIT
NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000,hostfwd=tcp:127.0.0.1:$TLSFWD-:8443" \
  tests/smoke/net-smoke.sh "$B" "$IMG" dotnet-net "$TIMEOUT"
status=0
wait $HOST || status=$?
cat "$W/dotnet-net-host.log"
[ "$status" -eq 0 ] || { echo "DOTNET NET FAIL: the host's fetches from Kestrel failed"; exit 1; }
echo "DOTNET NET PASS (HttpClient over HTTP and HTTPS, refusals, echo servers and names in Burrow; the host fetched from Kestrel built on Burrow)"
