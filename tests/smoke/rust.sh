#!/usr/bin/env bash
# rust.sh - Rust's lists on the host and on Burrow (W54, make rust-smoke):
# a crate registry on the host (tests/smoke/crate-registry.py over the tree
# scripts/rust-crates.py made, on a free loopback port written into the keys
# file); tests/rust's three lists on the host with scripts/rust-host.sh into
# rust-list-host.txt; then <img> on QEMU's user network, where burrow runs
# them too (tests/smoke/keys/rust.keys). Fails unless the boot passes, the
# "rs: " lines are the same and Burrow fetched every crate. No internet.
# Works in a new directory under /tmp, which it leaves.
#
# Usage: tests/smoke/rust.sh <build-dir> <registry-dir> <img> [timeout]
# Docs: docs/04-plan/waves/WAVE-54-rust.md.
set -euo pipefail
B="$1" REG="$2" IMG="$3" TIMEOUT="${4:-1800}"
W="${SMOKE_OUT:-build}"; mkdir -p "$W"   # E32.F01: what this run writes
. tests/smoke/ports.sh
PORT=$(free_port)
python3 tests/smoke/crate-registry.py "$PORT" "$REG" > "$W/crate-registry.log" 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null || true' EXIT
for _ in $(seq 100); do
  python3 -c "import socket; socket.create_connection(('127.0.0.1', $PORT))" 2>/dev/null && break
  sleep 0.1
done

H="$(mktemp -d /tmp/burrow-rust.XXXXXX)" T="$PWD/tests/rust"
{ scripts/rust-host.sh "$B" sh tests/rust/list.sh "$T" "$H/list" &&
  scripts/rust-host.sh "$B" sh tests/rust/cargo.sh "$T" "$H/cargo" &&
  scripts/rust-host.sh "$B" sh tests/rust/crates.sh "$T" "$H/crates" "http://127.0.0.1:$PORT"; } > "$W/rust-list-host.txt" 2>&1 \
  || { echo "RUST SMOKE FAIL: the lists failed on the host:"; tail -30 "$W/rust-list-host.txt"; exit 1; }
before=$(wc -l < "$W/crate-registry.log")

sed "s/@PORT@/$PORT/g" tests/smoke/keys/rust.keys > "$W/rust.keys"
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000}" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/rust.txt "$TIMEOUT" "$W/rust.keys"
python3 tests/go/compare.py -prefix rs -label RUST "$W/rust-list-host.txt" "$W/smoke-rust.log"
n=0
while read -r c; do
  tail -n "+$((before + 1))" "$W/crate-registry.log" | grep -q "\"GET /${c#./} HTTP/1.1\" 200" \
    || { echo "RUST SMOKE FAIL: Burrow never fetched $c (see $W/crate-registry.log)"; exit 1; }
  n=$((n + 1))
done < <(cd "$REG" && find ./crates -name download)
echo "RUST REGISTRY PASS (Burrow fetched $n crates from the host's registry)"
