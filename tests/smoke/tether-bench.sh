#!/usr/bin/env bash
# tether-bench.sh - how fast a USB network card is beside a wired one
# (W42-S07, make tether-bench, not in make test): <img> boots with an e1000e
# (QEMU's netdev "wired", eth0) and QEMU's usb-net (in RNDIS mode with
# go-dev-rndis.img, eth1) on user networks of their own. The host serves
# 10 MB for gofetch to download and tests/smoke/tether-sink.py takes 10 MB
# from busybox nc, through the wired card and then, with its link cut,
# through the USB one; tests/smoke/tether-budgets.py checks the rates.
# Needs nothing beyond the host.
#
# Usage: tests/smoke/tether-bench.sh <build-dir> <img> [timeout]
set -euo pipefail
B="$1" IMG="$2" TIMEOUT="${3:-300}"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
WWW="$W/tether-www"
rm -rf "$WWW" && mkdir -p "$WWW"
python3 -c 'import random, sys; random.seed(10); sys.stdout.buffer.write(random.randbytes(10 << 20))' > "$WWW/ten.bin"
PORT=$(free_port) SINK=$(free_port)
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$WWW" > "$W/tether-www.log" 2>&1 &
SERVER=$!
python3 tests/smoke/tether-sink.py "$SINK" $((10 << 20)) 2 > "$W/tether-sink.log" 2>&1 &
SINKPID=$!
trap 'kill $SERVER $SINKPID 2>/dev/null || true' EXIT
for p in $PORT $SINK; do
  for _ in $(seq 100); do python3 -c "import socket; socket.create_connection(('127.0.0.1', $p))" 2>/dev/null && break; sleep 0.1; done
done
sed "s/@PORT@/$PORT/g; s/@SINK@/$SINK/g" tests/smoke/keys/tether-bench.keys > "$W/tether-bench.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} $(NIC_MODEL=usb-net nic_args "")" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/tether-bench.txt "$TIMEOUT" "$W/tether-bench.keys"
wait $SINKPID || true
cat "$W/tether-sink.log"
python3 tests/smoke/tether-budgets.py "$W/smoke-tether-bench.log" "$W/tether-sink.log"
