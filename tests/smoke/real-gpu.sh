#!/usr/bin/env bash
# real-gpu.sh - make real-gpu-smoke (W61-S06, S07): Burrow drives the PC's
# own Intel graphics chip: the console's gputest on go.img, then, where make
# mesa was made, Mesa's pictures on go-dev.img, on one CPU and on four.
# Needs the chip lent:
#   scripts/realhw.sh gpu <in the build's container> make real-gpu-smoke
# (REALHW names it); skips without. Nothing is drawn on a screen. Never run
# beside other smokes. Docs: docs/05-testing/REAL_HARDWARE_BENCH.md.
# Usage: real-gpu.sh GO_IMG [DEV_IMG EMU_DATA_IMG]
set -euo pipefail
[ -n "${REALHW:-}" ] || { echo "REAL GPU SMOKE SKIP (no chip lent: scripts/realhw.sh gpu ...)"; exit 0; }
CHIP="-device vfio-pci,host=$REALHW,rombar=0"
SMOKE_NAME=real-gpu QEMU_EXTRA="$CHIP" \
  tests/smoke/smoke.sh "$1" tests/smoke/expect/real-gpu.txt 120 tests/smoke/keys/real-gpu.keys
[ $# -ge 3 ] || { echo "REAL GL SMOKE SKIP (make sdl mesa busybox)"; exit 0; }
for cpus in 4 1; do
  SMP=$cpus MEM=2G SMOKE_NAME=real-gl-$cpus QEMU_EXTRA="-drive file=$3,format=raw,if=ide,index=2,media=disk,snapshot=on $CHIP" \
    tests/smoke/smoke.sh "$2" tests/smoke/expect/real-gl.txt 240 tests/smoke/keys/real-gl.keys
  rate=$(grep -ao '[0-9]* a second: ok' "build/smoke-real-gl-$cpus.log" | head -1 | cut -d' ' -f1)
  echo "real-gl: $rate pictures of 512x512 a second on $cpus CPU(s)"
  # BUG-0346, BUG-0347: each wait for the chip used to last two ticks
  [ "$rate" -gt 1200 ] || { echo "REAL GL SMOKE FAIL: $rate pictures a second, want over 1200"; exit 1; }
done
