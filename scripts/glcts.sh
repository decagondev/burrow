#!/usr/bin/env bash
# glcts.sh - Khronos' OpenGL ES conformance tests (dEQP's deqp-gles2 and
# deqp-gles3, W61-S07), which Mesa's own CI runs, cross-built for musl
# against make mesa's libraries and with no window system, into <out>: one
# tree for Burrow and for Linux on the same chip (tests/gl/, make gl-tests).
# The suite is fetched once into $EMU_CACHE/src/gl-cts at a pinned commit,
# and it pins its own sources. Never run inside make test.
# Docs: docs/05-testing/REAL_HARDWARE_BENCH.md.
#
# Usage: scripts/glcts.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: glcts.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
JOBS="${JOBS:-$(nproc)}"
TAG=opengl-es-cts-3.2.14.1
COMMIT=067e8832315e79817ede1c4863804e440f5d1c80
SRC="$CACHE/src/gl-cts"
B="$CACHE/build/gl-cts"
GPU="$CACHE/gpu-stage"
fail() { echo "glcts: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }

[ -f "$GPU/opt/emu/lib/libEGL.so" ] || { echo "glcts: no EGL in $GPU (make mesa first)"; exit 1; }
[ -d "$SRC" ] || git clone -q --depth 1 -b "$TAG" https://github.com/KhronosGroup/VK-GL-CTS "$SRC"
[ "$(git -C "$SRC" rev-parse HEAD)" = "$COMMIT" ] || { echo "glcts: $SRC is not $COMMIT"; exit 1; }
if [ ! -f "$CACHE/stamp/glcts-sources" ]; then
  python3 "$SRC/external/fetch_sources.py" > "$CACHE/build/glcts-fetch.log" 2>&1 || fail fetching "$CACHE/build/glcts-fetch.log"
  touch "$CACHE/stamp/glcts-sources"
fi
mkdir -p "$B"
sed "s#^set(CMAKE_FIND_ROOT_PATH .*#set(CMAKE_FIND_ROOT_PATH $GPU $CACHE/emu-stage)#" "$CACHE/build/emu-toolchain.cmake" > "$B/toolchain.cmake"
export PKG_CONFIG_LIBDIR="$GPU/opt/emu/lib/pkgconfig:$CACHE/emu-stage/opt/emu/lib/pkgconfig:$CACHE/emu-stage/opt/emu/share/pkgconfig"
export PKG_CONFIG_SYSROOT_DIR="$GPU" PKG_CONFIG_PATH=
cmake -S "$SRC" -B "$B" -G Ninja -DCMAKE_TOOLCHAIN_FILE="$B/toolchain.cmake" -DCMAKE_BUILD_TYPE=Release -DDEQP_TARGET=surfaceless \
  -DCMAKE_C_FLAGS="-I$GPU/opt/emu/include" -DCMAKE_CXX_FLAGS="-I$GPU/opt/emu/include" \
  -DCMAKE_EXE_LINKER_FLAGS="-L$GPU/opt/emu/lib -Wl,-rpath-link,$GPU/opt/emu/lib:$CACHE/emu-stage/opt/emu/lib" \
  -DSELECTED_BUILD_TARGETS="deqp-gles2 deqp-gles3" > "$B/configure.log" 2>&1 || fail configure "$B/configure.log"
ninja -C "$B" -j"$JOBS" deqp-gles2 deqp-gles3 > "$B/build.log" 2>&1 || fail build "$B/build.log"
for m in gles2 gles3; do
  mkdir -p "$OUT/$m"
  "$T-strip" -o "$OUT/$m/deqp-$m" "$B/modules/$m/deqp-$m"
  cp -r "$B/modules/$m/$m" "$OUT/$m/"
done
du -sh "$OUT"
