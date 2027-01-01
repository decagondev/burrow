#!/usr/bin/env bash
# real-gpu.sh - make real-gpu-smoke (W61-S06): go.img drives the PC's own
# Intel graphics chip. Needs the chip lent:
#   scripts/realhw.sh gpu <in the build's container> make real-gpu-smoke
# (REALHW names it); skips without. Nothing is drawn on a screen. Never run
# beside other smokes. Docs: docs/05-testing/REAL_HARDWARE_BENCH.md.
set -euo pipefail
IMG=$1
[ -n "${REALHW:-}" ] || { echo "REAL GPU SMOKE SKIP (no chip lent: scripts/realhw.sh gpu ...)"; exit 0; }
SMOKE_NAME=real-gpu QEMU_EXTRA="-device vfio-pci,host=$REALHW,rombar=0" \
  tests/smoke/smoke.sh "$IMG" tests/smoke/expect/real-gpu.txt 120 tests/smoke/keys/real-gpu.keys
