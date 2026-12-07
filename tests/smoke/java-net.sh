#!/usr/bin/env bash
# java-net.sh - Java on the network (W45-S05, make java-net-smoke):
# net-smoke.sh's host servers (http.server, the TLS server and its test CA)
# for tests/java/NetCheck.java in Burrow, which keytool's truststore of the
# CA lets fetch over HTTPS, plus a host port forwarded (hostfwd) to
# tests/java/Serve.java on 8000 in Burrow, which serves the JAVANET disk;
# tests/smoke/fetch.py's sha form fetches NetCheck.java through it, checks
# its sha256 against tests/java/NetCheck.java and asks for /javanet-done.
# Fails unless both sides pass. Needs nothing beyond the host: no internet.
#
# Usage: tests/smoke/java-net.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-600}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
FWD=$(free_port)
python3 tests/smoke/fetch.py sha "$FWD" NetCheck.java tests/java/NetCheck.java javanet-done > "$W/java-net-fetch.log" 2>&1 &
FETCH=$!
trap 'kill $FETCH 2>/dev/null || true' EXIT
NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000" tests/smoke/net-smoke.sh "$B" "$IMG" java-net "$TIMEOUT"
status=0
wait $FETCH || status=$?
cat "$W/java-net-fetch.log"
[ "$status" -eq 0 ] || { echo "JAVA NET FAIL: the host's fetch from Serve.java failed"; exit 1; }
echo "JAVA NET PASS (HttpClient over HTTP and HTTPS, refusals, echo servers and names in Burrow; the host fetched from Java's server)"
