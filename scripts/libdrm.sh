#!/usr/bin/env bash
# libdrm.sh - libdrm's test program for Burrow (W61-S03): libdrm 2.4.134,
# static for musl with W30's GCC, and its modetest in <out>,
# which make drm-smoke runs. The library Mesa links is scripts/mesa.sh's.
# The source is downloaded once into $EMU_CACHE/dl and refused unless its
# sha256 is the pin (as first downloaded on 2027-01-01). Never run inside
# make test. Docs: ADR-0023, docs/04-plan/waves/WAVE-61-bare-metal.md.
#
# Usage: scripts/libdrm.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: libdrm.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
T="${GCC_CACHE:-$HOME/.cache/burrow-gcc}/build/cross/bin/x86_64-linux-musl"
V=2.4.134
SUM=ac5e74d157830eb8bee44c6a6bf3ad49774ef0dd2a72bdad74a8f20308b52a95
URL=https://dri.freedesktop.org/libdrm/libdrm-$V.tar.xz

[ -x "$T-gcc" ] || { echo "libdrm: no cross compiler (make gcc first)"; exit 1; }
mkdir -p "$CACHE/dl" "$CACHE/src" "$CACHE/build"
src="$CACHE/dl/libdrm-$V.tar.xz"
if [ ! -f "$src" ]; then
  echo "libdrm: downloading $URL"
  curl -fsSL -o "$src.part" "$URL" && mv "$src.part" "$src"
fi
echo "$SUM  $src" | sha256sum -c --quiet - || { echo "libdrm: it does not match the pinned sha256"; exit 1; }
[ -d "$CACHE/src/libdrm-$V" ] || tar -xJf "$src" -C "$CACHE/src" --no-same-owner
VENV="$CACHE/venv"
[ -x "$VENV/bin/meson" ] || { python3 -m venv "$VENV" && "$VENV/bin/pip" -q install meson==1.12.1; }

B="$CACHE/build/libdrm-static" LOG="$CACHE/build/libdrm-static.log"
cat > "$CACHE/build/libdrm-cross.ini" <<EOF
[binaries]
c = '$T-gcc'
ar = '$T-ar'
strip = '$T-strip'
[built-in options]
c_link_args = ['-static']
[host_machine]
system = 'linux'
cpu_family = 'x86_64'
cpu = 'x86_64'
endian = 'little'
EOF
fail() { echo "libdrm: $1 failed; the end of $LOG:"; tail -30 "$LOG"; exit 1; }
rm -rf "${B:?}"
"$VENV/bin/meson" setup "$B" "$CACHE/src/libdrm-$V" --cross-file "$CACHE/build/libdrm-cross.ini" --buildtype=release \
  --default-library=static --wrap-mode=nodownload -Dtests=true -Dintel=disabled -Dradeon=disabled -Damdgpu=disabled \
  -Dnouveau=disabled -Dvmwgfx=disabled -Dman-pages=disabled -Dcairo-tests=disabled -Dvalgrind=disabled > "$LOG" 2>&1 || fail setup
ninja -C "$B" tests/modetest/modetest >> "$LOG" 2>&1 || fail build
"$T-strip" -o "$OUT/modetest" "$B/tests/modetest/modetest"
echo "libdrm: $V: modetest in $OUT"
