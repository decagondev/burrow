#!/usr/bin/env bash
# x11-gl-smoke.sh - make x11-gl-smoke (W61-S05): Xorg on a graphics card
# (tests/smoke/keys/x11-gl.keys) twice: a virtio-vga, where Mesa draws with
# the CPU, and a virtio-vga-gl, whose commands QEMU draws with this machine's
# OpenGL (the CPU's); and x11-smoke's own keys and pixels (terminals, dwm,
# Doom) on each of them, as they are on fbdev. The card that draws is skipped where QEMU cannot (gl-can.sh).
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md, DESKTOP.md.
set -euo pipefail
IMG=$1 X11=$2 EMU=$3 OUT=$4
S=tests/smoke
DRIVES="-drive file=$X11,format=raw,if=ide,index=1,media=disk,snapshot=on -drive file=$EMU,format=raw,if=ide,index=2,media=disk,snapshot=on"
SMOKE_VNC=$(mktemp -u "${TMPDIR:-/tmp}/burrow-vnc.XXXXXX")
export SMOKE_VNC GBM_ALWAYS_SOFTWARE=1
trap 'rm -f "${SMOKE_VNC:?}"' EXIT
boot() { # NAME EXPECT KEYS QEMU-ARGUMENTS
  mkdir -p "$OUT/$1"
  rm -f "$OUT/$1"/*.ppm
  SMOKE_OUT="$OUT/$1" SMOKE_NAME="$1" QEMU_EXTRA="$DRIVES -audiodev none,id=snd0 -device AC97,audiodev=snd0 -vga none $4" \
    $S/smoke.sh "$IMG" "$S/expect/$2.txt" 360 "$S/keys/$3.keys"
}
both() { # NAME DEVICE
  boot "$1" "$1" x11-gl "-device $2"
  python3 $S/gearscheck.py "$OUT/$1/x11-gl-wide.ppm" 1280 720
  python3 $S/gearscheck.py "$OUT/$1/x11-gl-small.ppm" 800 600
  boot "$1-x11" x11 x11 "-device $2,xres=1024,yres=768"
}
both x11-gl-cpu virtio-vga
if ! $S/gl-can.sh; then
  echo "X11 GL SMOKE SKIP the card that draws (no virtio-vga-gl, or no /dev/dri here)"
  exit 0
fi
export QEMU_DISPLAY=egl-headless SCREEN_OFF=1 # glyphs are blended by the card
both x11-gl-card virtio-vga-gl
echo "X11 GL SMOKE PASS"
