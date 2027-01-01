#!/usr/bin/env bash
# gl-smoke.sh - make gl-smoke (W61-S04): Mesa's OpenGL ES on go-dev.img with
# no X. On a virtio-vga-gl, whose commands QEMU draws with this machine's
# OpenGL (the CPU's, so that a run does not hang on a graphics card here),
# and on QEMU's plain VGA, where Mesa must fall back to the CPU by itself.
# The screens are compared. Skips where QEMU has no OpenGL: it needs the
# virtio-vga-gl device and a /dev/dri on this machine (CI has none).
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md, ADR-0023.
set -euo pipefail
IMG=$1 DISK=$2 OUT=$3
S=tests/smoke
DRIVE="-drive file=$DISK,format=raw,if=ide,index=2,media=disk,snapshot=on"
export GBM_ALWAYS_SOFTWARE=1
boot() { # NAME TIMEOUT QEMU-ARGUMENTS
  mkdir -p "$OUT/$1"
  rm -f "$OUT/$1"/*.ppm
  SMOKE_OUT="$OUT/$1" SMOKE_NAME="$1" QEMU_EXTRA="$DRIVE $3" $S/smoke.sh "$IMG" "$S/expect/$1.txt" "$2" "$S/keys/$1.keys"
}
boot gl-none 120 ""
# three seconds of an empty machine say whether QEMU can
can=0
timeout 3 "$QEMU" -machine pc -vga none -device virtio-vga-gl -display egl-headless -serial none -monitor none -S 2> /dev/null || can=$?
if [ "$can" -ne 124 ]; then
  echo "GL SMOKE SKIP the card that draws (no virtio-vga-gl, or no /dev/dri here)"
  exit 0
fi
SMOKE_VNC=$(mktemp -u "${TMPDIR:-/tmp}/burrow-vnc.XXXXXX")
export SMOKE_VNC
trap 'rm -f "${SMOKE_VNC:?}"' EXIT
QEMU_DISPLAY=egl-headless boot gl 180 "-vga none -device virtio-vga-gl"
python3 $S/glcheck.py "$OUT/gl/gl-card.ppm" "$OUT/gl/gl-cpu.ppm"
echo "GL SMOKE PASS"
