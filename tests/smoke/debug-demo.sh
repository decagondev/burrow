#!/usr/bin/env bash
# debug-demo.sh - make debug-demo-smoke's run (W35-S07, the M35 demo):
# first the host's side of the comparison, the fixed tests/debugdemo/buggy.c
# built static by W30's cross GCC for musl and counted by the same strace -c
# Burrow runs; then the boot of go-unix.img with the caller's QEMU_EXTRA (the
# disks) typing tests/smoke/keys/debug-demo.keys; then
# tests/debugdemo/count.py wants Burrow's table as the host's. Writes only
# under SMOKE_OUT (or <build-dir>) and a temporary directory it removes.
# Docs: docs/04-plan/waves/WAVE-35-debugging.md (S07).
#
# Usage: tests/smoke/debug-demo.sh <build-dir> <timeout>
set -euo pipefail
B="$1" TIMEOUT="$2"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
STRACE="$(cd "$B" && pwd)/dev-root/bin/strace" OUT_ABS="$(cd "$W" && pwd)"
CC="${GCC_CROSS:-$HOME/.cache/burrow-gcc/build/cross/bin/x86_64-linux-musl-gcc}"
TMP="$(mktemp -d /tmp/burrow-debug-demo.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT
sed 's/i <= end/i < end/' tests/debugdemo/buggy.c > "$TMP/buggy.c"
(cd "$TMP" && "$CC" -g -O0 -static -pthread -o buggy buggy.c)
(cd "$TMP" && "$STRACE" -c -o "$OUT_ABS/debug-host-count.txt" ./buggy > /dev/null)
tests/smoke/smoke.sh "$B/go-unix.img" tests/smoke/expect/debug-demo.txt "$TIMEOUT" tests/smoke/keys/debug-demo.keys
python3 tests/debugdemo/count.py "$W/debug-host-count.txt" "$W/smoke-debug-demo.log"
