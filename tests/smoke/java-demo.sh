#!/usr/bin/env bash
# java-demo.sh - the M45 demo (W45-S09, make java-demo-smoke): burrow logs
# in on go-unix.img (an ext2 root; the X, GTK, JAVADATA and JAVADEMO disks
# on virtio-blk; the tablet) and works in Java: Maven builds and tests
# tests/java/demo from the host's copy of the pinned repository (served
# here, as java-maven.sh does), then a dwm session runs the demo's
# burrow.demo.Report: it fetches big.bin over HTTPS from net-smoke.sh's TLS
# server with keytool's truststore of the test CA, counts primes on one
# thread and on every CPU, shows the results in a Swing window and serves
# a report that tests/smoke/javademo-host.py fetches through hostfwd and
# checks. Afterwards the host's logs must show what it served Burrow:
# Maven's files and big.bin over TLS. Needs nothing beyond the host.
#
# Usage: tests/smoke/java-demo.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-1800}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
M2="${JAVA_CACHE:-$HOME/.cache/burrow-java}/m2"
[ -d "$M2" ] || { echo "JAVA DEMO FAIL: no $M2 (make maven-repo)"; exit 1; }
MPORT=$(free_port)
python3 -m http.server "$MPORT" --bind 127.0.0.1 --directory "$M2" > "$W/java-demo-repo.log" 2>&1 &
REPO=$!
FWD=$(free_port)
# net-smoke.sh makes net-www (big.bin) before Burrow boots; the host side reads it after the report
python3 tests/smoke/javademo-host.py "$FWD" "$W/net-www" "${SMP:-4}" > "$W/java-demo-host.log" 2>&1 &
HOST=$!
trap 'kill $HOST $REPO 2>/dev/null || true' EXIT
NET_SED="s/@MPORT@/$MPORT/g" NIC_FWD=",hostfwd=tcp:127.0.0.1:$FWD-:8000" \
  tests/smoke/net-smoke.sh "$B" "$IMG" java-demo "$TIMEOUT"
status=0
wait $HOST || status=$?
cat "$W/java-demo-host.log"
[ "$status" -eq 0 ] || { echo "JAVA DEMO FAIL: the host's check of the report failed"; exit 1; }
gets=$(grep -c '" 200 ' "$W/java-demo-repo.log" || true)
[ "$gets" -gt 0 ] || { echo "JAVA DEMO FAIL: Maven fetched nothing from the host's repository"; exit 1; }
grep -q 'GET /big.bin HTTP/1.1" 200' "$W/net-tls.log" \
  || { echo "JAVA DEMO FAIL: the host's TLS server never served big.bin"; exit 1; }
echo "JAVA DEMO PASS (Maven built and tested the demo from $gets files of the host's repository; an HTTPS fetch, a pool on every CPU, a Swing view in dwm and a report the host checked)"
