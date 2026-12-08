#!/usr/bin/env bash
# java-maven.sh - Maven offline on Burrow (W45-S06, make java-maven-smoke):
# serves scripts/maven-repo.sh's pinned repository ($JAVA_CACHE/m2) with
# Python's http.server on a free loopback port, puts the port into the keys
# file, and boots <img> on QEMU's user network, where the host is 10.0.2.2
# ("host" in /etc/hosts): burrow builds and tests tests/java/demo with
# Maven from that repository alone, runs its jar, and builds again offline
# from the local cache. Needs nothing beyond the host: no internet.
#
# Usage: tests/smoke/java-maven.sh <timeout>   (QEMU_EXTRA names the disks)
set -euo pipefail
TIMEOUT="${1:-900}"
B=build
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
M2="${JAVA_CACHE:-$HOME/.cache/burrow-java}/m2"
[ -d "$M2" ] || { echo "JAVA MAVEN FAIL: no $M2 (make maven-repo)"; exit 1; }
PORT=$(free_port)
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$M2" > "$W/java-maven-repo.log" 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null || true' EXIT
for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $PORT))" 2>/dev/null && break; sleep 0.1; done
# The host's build of the demo from the same repository, into a local cache
# of its own, so the pinned copy is never written: its surefire report is
# what Burrow's must match (tests/java/surefire-compare.py, the Makefile).
H="$W/java-maven-host"; rm -rf "$H" && mkdir -p "$H" && cp -R tests/java/demo "$H/demo"
sed "s#http://host:@PORT@/#http://127.0.0.1:$PORT/#" tests/java/settings.xml > "$H/settings.xml"
HA=$(cd "$H" && pwd)
if ! JAVA_HOME="$PWD/$B/runtimes-root/jdk" "${JAVA_CACHE:-$HOME/.cache/burrow-java}/maven/bin/mvn" -B -q \
    -s "$H/settings.xml" -Dmaven.repo.local="$HA/m2" -f "$HA/demo/pom.xml" package > "$H/mvn.txt" 2>&1; then
  tail -20 "$H/mvn.txt"; echo "JAVA MAVEN FAIL: the host's build failed"; exit 1
fi
HOSTGETS=$(grep -c '" 200 ' "$W/java-maven-repo.log" || true)
sed "s/@PORT@/$PORT/g" tests/smoke/keys/java-maven.keys > "$W/java-maven.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} $(nic_args "")" \
  tests/smoke/smoke.sh "$B/go-unix.img" tests/smoke/expect/java-maven.txt "$TIMEOUT" "$W/java-maven.keys"
echo "JAVA MAVEN: $(( $(grep -c '" 200 ' "$W/java-maven-repo.log") - HOSTGETS )) files fetched by Burrow (the host's build: $HOSTGETS) from the host's repository"
