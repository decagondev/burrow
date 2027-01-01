#!/usr/bin/env bash
# drm-smoke.sh - make drm-smoke (W61-S03): /dev/dri on go.img. On QEMU's VGA
# (the firmware's framebuffer) and on a virtio-vga /bin/drmtest lists, is
# refused what it may not do, flips 300 pictures of which every one seen is
# whole, shares a buffer between two processes and is killed, and the text
# console is back each time; on the virtio-vga the window then changes its
# size under it, and libdrm's modetest (make libdrm; skipped without) sets
# modes both ways. Docs: docs/04-plan/waves/WAVE-61-bare-metal.md, ADR-0023.
set -euo pipefail
IMG=$1 OUT=$2 TOOLS=$3
VIRTIO="-vga none -device virtio-vga"
S=tests/smoke
boot() { # NAME KEYS TIMEOUT QEMU-ARGUMENTS
  mkdir -p "$OUT/$1"
  rm -f "$OUT/$1"/*.ppm
  SMOKE_OUT="$OUT/$1" SMOKE_NAME="drm-$1" QEMU_EXTRA="$4" $S/smoke.sh "$IMG" "$S/expect/$2.txt" "$3" "$S/keys/$2.keys"
}
boot vga drm 120 ""
python3 $S/drmcheck.py "$OUT/vga" 1024x768
boot virtio drm 120 "$VIRTIO"
python3 $S/drmcheck.py "$OUT/virtio" 1280x800 whole

SOCKET=$(mktemp -u "${TMPDIR:-/tmp}/burrow-vnc.XXXXXX")
trap 'rm -f "${SOCKET:?}"' EXIT
mkdir -p "$OUT/resize"
rm -f "$OUT/resize/smoke-drm-resize.log"
python3 $S/vncsize.py "$SOCKET" 1152 700 "$OUT/resize/smoke-drm-resize.log" "1280x800, waiting" &
boot resize drm-resize 90 "$VIRTIO -vnc unix:$SOCKET"
kill %1 2> /dev/null || true
python3 $S/drmcheck.py "$OUT/resize" 1152x700

if [ -x "$TOOLS/modetest" ]; then
  mkdir -p "$OUT/tools"
  cp "$TOOLS/modetest" "$OUT/tools/"
  D=$(realpath "$OUT")
  (cd kernel && "${GO:-go}" run ./cmd/mkfat -o "$D/tools.img" -label DRMTOOLS "$D/tools")
  boot modetest drm-modetest 120 "$VIRTIO -drive file=$OUT/tools.img,format=raw,if=ide,index=1,media=disk"
  python3 $S/drmcheck.py "$OUT/modetest" 1280x800
else
  echo "DRM SMOKE: modetest skipped (make libdrm)"
fi
echo "DRM SMOKE PASS"
