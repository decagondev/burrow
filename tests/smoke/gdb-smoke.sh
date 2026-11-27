#!/usr/bin/env bash
# gdb-smoke.sh - make gdb-smoke's run (W35-S06): first tests/gdb/run.sh on
# the host with the same gdb and W30's GCC 14 for musl (the expected
# lines), then tests/smoke/gdb-remote.py in the background against a free
# host port forwarded to Burrow's 1234, then the boot of go-unix.img with
# the caller's QEMU_EXTRA (the disks) plus QEMU's user network, typing
# tests/smoke/keys/gdb.keys; then tests/gdb/compare.py wants Burrow's
# "gd:" lines as the host's, and the host's gdb must have passed. Writes
# only under SMOKE_OUT (or <build-dir>) and a temporary directory.
# Docs: docs/04-plan/waves/WAVE-35-debugging.md (S06).
#
# Usage: tests/smoke/gdb-smoke.sh <build-dir> <timeout>
set -euo pipefail
B="$1" TIMEOUT="$2"
W="${SMOKE_OUT:-$B}"; mkdir -p "$W"
. tests/smoke/ports.sh
CC="${GCC_CROSS:-$HOME/.cache/burrow-gcc/build/cross/bin/x86_64-linux-musl-gcc}"
TMP="$(mktemp -d /tmp/burrow-gdb-smoke.XXXXXX)"
trap 'rm -rf "$TMP"; [ -n "${HOST:-}" ] && kill $HOST 2>/dev/null || true' EXIT
sh tests/gdb/run.sh "$CC" "$PWD/$B/dev-root/bin/gdb" "$PWD/tests/gdb" "$TMP/work" > "$W/gdb-host.out"
grep -q '^gd: ran$' "$W/gdb-host.out" || { echo "GDB SMOKE FAIL: run.sh did not finish on the host"; exit 1; }
if grep -q 'FAIL' "$W/gdb-host.out"; then echo "GDB SMOKE FAIL: run.sh failed on the host"; cat "$W/gdb-host.out"; exit 1; fi
LOG="$W/smoke-gdb.log"
rm -f "$LOG"
PORT=$(free_port)
python3 tests/smoke/gdb-remote.py "$PORT" "$LOG" "$B/gdb-tests/crash-host" tests/gdb/remote.gdb > "$W/gdb-remote.log" 2>&1 &
HOST=$!
QEMU_EXTRA="${QEMU_EXTRA:-} -nic user,model=${NIC_MODEL:-e1000},hostfwd=tcp:127.0.0.1:$PORT-:1234" \
  tests/smoke/smoke.sh "$B/go-unix.img" tests/smoke/expect/gdb.txt "$TIMEOUT" tests/smoke/keys/gdb.keys
status=0
wait $HOST || status=$?
HOST=
cat "$W/gdb-remote.log"
python3 tests/gdb/compare.py "$W/gdb-host.out" "$LOG"
exit $status
