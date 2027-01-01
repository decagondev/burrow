#!/usr/bin/env bash
# real-gl-tests.sh - make gl-tests (W61-S07): Khronos' OpenGL ES tests
# (scripts/glcts.sh) under Burrow on the PC's own Intel graphics chip, each
# ending as it did under Linux on the same chip (tests/gl/uhd630-*.txt.gz).
# Needs the chip lent (scripts/realhw.sh gpu ...); skips without. Hours on a
# slow chip: TIMEOUT says how many seconds at most. Never in make test.
# Docs: docs/05-testing/REAL_HARDWARE_BENCH.md.
# Usage: real-gl-tests.sh DEV_IMG EMU_DATA_IMG GLCTS_IMG
set -euo pipefail
[ -n "${REALHW:-}" ] || { echo "GL TESTS SKIP (no chip lent: scripts/realhw.sh gpu ...)"; exit 0; }
SMP=4 MEM=3G SMOKE_NAME=real-gl-tests \
  QEMU_EXTRA="-drive file=$2,format=raw,if=ide,index=2,media=disk,snapshot=on -drive file=$3,format=raw,if=ide,index=1,media=disk,snapshot=on -device vfio-pci,host=$REALHW,rombar=0" \
  tests/smoke/smoke.sh "$1" tests/smoke/expect/real-gl-tests.txt "${TIMEOUT:-5400}" tests/smoke/keys/real-gl-tests.keys
