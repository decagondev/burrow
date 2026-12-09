#!/usr/bin/env bash
# browser-smoke.sh - NetSurf on Burrow (W24-S04, S05; make browser-smoke):
# writes the test pages (tests/smoke/browser-pages.py) and serves them from
# the host: python3's http.server on a free loopback port (10.0.2.2, "host"
# in Burrow's /etc/hosts), and since S05 two TLS servers (tls-server.py) on
# the same pages, one with a certificate for "host" (made here, served as
# ca.pem for NetSurf's --ca_bundle) and one whose certificate names another
# host and is signed by nothing NetSurf trusts. The ports go into the keys
# file, and <img> (go-dev.img) boots with the X disk as hdb, the NETDATA
# disk as hdc, QEMU's user network and its tablet. Needs nothing beyond the
# host: no internet.
#
# Usage: tests/smoke/browser-smoke.sh <build-dir> <img> <name> [timeout]
set -euo pipefail
B="$1" IMG="$2" NAME="$3" TIMEOUT="${4:-300}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"   # E32.F01: what this run writes (its own folder under tests/parallel.py)
. tests/smoke/ports.sh
WWW="$W/browser-www"
rm -rf "$WWW"
python3 tests/smoke/browser-pages.py "$WWW"
PORT=$(free_port) TLSPORT=$(free_port) BADPORT=$(free_port)
cert() { # name file-stem
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=$1" -addext "subjectAltName=DNS:$1" \
    -keyout "$2.key" -out "$2.pem" 2> /dev/null
}
cert host "$W/browser-tls"
cert elsewhere "$W/browser-bad"
cp "$W/browser-tls.pem" "$WWW/ca.pem"
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$WWW" > "$W/browser-www.log" 2>&1 &
PIDS=$!
python3 tests/smoke/tls-server.py "$TLSPORT" "$WWW" "$W/browser-tls.pem" "$W/browser-tls.key" > "$W/browser-tls.log" 2>&1 &
PIDS="$PIDS $!"
python3 tests/smoke/tls-server.py "$BADPORT" "$WWW" "$W/browser-bad.pem" "$W/browser-bad.key" > "$W/browser-bad.log" 2>&1 &
PIDS="$PIDS $!"
trap 'kill $PIDS 2>/dev/null || true' EXIT
for p in $PORT $TLSPORT $BADPORT; do
  for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $p))" 2>/dev/null && break; sleep 0.1; done
done
sed "s/@PORT@/$PORT/g; s/@TLSPORT@/$TLSPORT/g; s/@BADPORT@/$BADPORT/g" "tests/smoke/keys/$NAME.keys" > "$W/$NAME.keys"
QEMU_EXTRA="-drive file=$B/x11-data.img,format=raw,if=ide,index=1,media=disk -drive file=$B/net-data.img,format=raw,if=ide,index=2,media=disk -nic user,model=${NIC_MODEL:-e1000} -device virtio-tablet-pci" \
  tests/smoke/smoke.sh "$IMG" "tests/smoke/expect/$NAME.txt" "$TIMEOUT" "$W/$NAME.keys"
echo "browser: the host served $(grep -c 'GET ' "$W/browser-www.log") requests over HTTP," \
  "$(grep -c . "$W/browser-tls.log") lines of TLS log, $(grep -c . "$W/browser-bad.log") on the bad server"
