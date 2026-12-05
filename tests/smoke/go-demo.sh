#!/usr/bin/env bash
# go-demo.sh - the M43 demo's first boot (W43-S07, make go-demo-smoke): the
# module proxy on the host (tests/smoke/go-proxy.py over make go-modules'
# tree, on a free loopback port written into the keys file), then <img> on
# QEMU's user network, where burrow runs tests/go/demo.sh from the GODEMO
# disk (tests/smoke/keys/go-demo.keys). Fails unless the boot passes and the
# proxy served every module's zip. The comparison with the host's lines,
# the kernel Burrow built and its boot are the Makefile's.
#
# Usage: tests/smoke/go-demo.sh <proxy-dir> <img> [timeout]
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S07).
set -euo pipefail
PROXY="$1" IMG="$2" TIMEOUT="${3:-1800}"
W="${SMOKE_OUT:-build}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
PORT=$(free_port)
python3 tests/smoke/go-proxy.py "$PORT" "$PROXY" > "$W/go-demo-proxy.log" 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null || true' EXIT
for _ in $(seq 100); do
  python3 -c "import socket; socket.create_connection(('127.0.0.1', $PORT))" 2>/dev/null && break
  sleep 0.1
done
sed "s/@PORT@/$PORT/g" tests/smoke/keys/go-demo.keys > "$W/go-demo.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/go-demo.txt "$TIMEOUT" "$W/go-demo.keys"
n=0
for z in $(cd "$PROXY" && find . -name '*.zip' | sed 's|^\./||'); do
  grep -q "\"GET /$z HTTP/1.1\" 200" "$W/go-demo-proxy.log" || { echo "GO DEMO FAIL: the proxy never served $z (see $W/go-demo-proxy.log)"; exit 1; }
  n=$((n + 1))
done
echo "GO DEMO PROXY PASS (Burrow fetched $n modules from the host's proxy)"
