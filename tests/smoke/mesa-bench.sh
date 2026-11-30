#!/usr/bin/env bash
# mesa-bench.sh - what OpenGL in software costs on Burrow (W40-S05, make
# mesa-bench): glxgears from build/emu-root for 22 s on the host's Xvfb
# through musl's loader, then the same in dwm on <img> (go-dev.img with the
# X and EMUDATA disks); tests/smoke/mesa-budgets.py compares the last frame
# rates. Not in make test.
# Usage: tests/smoke/mesa-bench.sh <build-dir> <img> <accel>
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" ACCEL_NAME="${3:-tcg}"
W="${SMOKE_OUT:-$B}"
E="$B/emu-root"
D=:56
Xvfb $D -screen 0 1024x768x24 > /dev/null 2>&1 &
XV=$!
trap 'kill $XV 2> /dev/null' EXIT
sleep 1
(cd /tmp && DISPLAY=$D LD_LIBRARY_PATH="$E/lib" MESA_SHADER_CACHE_DIR=/tmp/mesa-bench-cache "$E/bin/glxgears" > "$W/mesa-bench-host.log" 2>&1 & p=$!; sleep 22; kill $p)
cat "$W/mesa-bench-host.log"
tests/smoke/smoke.sh "$IMG" tests/smoke/expect/mesa-bench.txt 300 tests/smoke/keys/mesa-bench.keys
python3 tests/smoke/mesa-budgets.py "$W/mesa-bench-host.log" "$W/smoke-mesa-bench.log" "$ACCEL_NAME"
