#!/usr/bin/env bash
# mesa.sh - OpenGL in software for Burrow (W40-S05): LLVM 22's X86 back
# end as static libraries for musl (its llvm-config too, which the build
# runs through musl's loader), then Mesa 26.2 with gallium's llvmpipe and
# softpipe behind GLX over Xlib (no DRI, no DRM, no EGL, no Vulkan: the X
# server stays as it is), and mesa-demos' glxinfo and glxgears, cross-built
# with W30's GCC against make sdl's X libraries, into <out>, the tree for
# /opt/emu. Since W61-S04 Mesa is built a second time for graphics cards
# (mesa-gpu.sh). (lib/libGL.so.1 and its gallium library, libGLU, bin/). Downloads go
# once into $EMU_CACHE/dl (~/.cache/burrow-emu) and are refused unless
# their sha256 matches the pin (as first downloaded on 2026-11-29). Never
# run inside make test.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S05), PORTING.md.
#
# Usage: scripts/mesa.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: mesa.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"
VENV="$CACHE/venv"

SOURCES="
llvm-project-22.1.6.src.tar.xz 6e0b376a1f6d9873e7dfb09ae6e04b9c7024400f01733fa4c29be69d5c138bc2 https://github.com/llvm/llvm-project/releases/download/llvmorg-22.1.6/llvm-project-22.1.6.src.tar.xz
mesa-26.2.8.tar.xz 58878dbad3a4bf7ec29639f5db8e2905631a52169729282a2f2614adf3cecbcf https://archive.mesa3d.org/mesa-26.2.8.tar.xz
mesa-demos-9.0.0.tar.xz 3046a3d26a7b051af7ebdd257a5f23bfeb160cad6ed952329cdff1e9f1ed496b https://archive.mesa3d.org/demos/mesa-demos-9.0.0.tar.xz
libxshmfence-1.3.3.tar.xz d4a4df096aba96fea02c029ee3a44e11a47eb7f7213c1a729be83e85ec3fde10 https://www.x.org/releases/individual/lib/libxshmfence-1.3.3.tar.xz
libdrm-2.4.134.tar.xz ac5e74d157830eb8bee44c6a6bf3ad49774ef0dd2a72bdad74a8f20308b52a95 https://dri.freedesktop.org/libdrm/libdrm-2.4.134.tar.xz
libXxf86vm-1.1.7.tar.xz ae50c0f669e0af5a67cc4cd0f54f21d64a64d2660af883e80e95d3fe51b945d8 https://www.x.org/releases/individual/lib/libXxf86vm-1.1.7.tar.xz
glu-9.0.3.tar.xz bd43fe12f374b1192eb15fe20e45ff456b9bc26ab57f0eee919f96ca0f8a330f https://archive.mesa3d.org/glu/glu-9.0.3.tar.xz
"

fail() { echo "mesa: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libX11.so" ] || { echo "mesa: no X libraries in $STAGE (make sdl first)"; exit 1; }
while read -r file sum url; do
  [ -n "$file" ] || continue
  src="$CACHE/dl/$file"
  if [ ! -f "$src" ]; then
    echo "mesa: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "mesa: $file does not match the pinned sha256"; exit 1; }
  d="${file%.tar.xz}"
  [ -d "$CACHE/src/$d" ] || tar -xJf "$src" -C "$CACHE/src" --no-same-owner
done <<< "$SOURCES"
# meson, and Mesa's generators' modules, for the host
[ -x "$VENV/bin/meson" ] && "$VENV/bin/python" -c 'import mako, yaml, packaging' 2> /dev/null ||
  { python3 -m venv "$VENV" && "$VENV/bin/pip" -q install meson==1.12.1 mako pyyaml packaging; }
export PATH="$VENV/bin:$PATH"

. "$ROOT/scripts/emu-build.sh"
. "$ROOT/scripts/mesa-build.sh"
. "$ROOT/scripts/mesa-gpu.sh"
