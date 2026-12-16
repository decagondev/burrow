#!/usr/bin/env bash
# btop.sh - fetch, verify and build btop for Burrow (W51-S04, E32.F08):
# btop 1.4.8 (C++20, no ncurses) static for musl with W30's cross GCC 14
# (make gcc), no GPU panel, into the DEVDATA tree (<out>, mounted at
# /opt/dev) as bin/btop with its themes in share/btop/themes. The same
# binary runs on the host for make btop-census. The download goes once into
# $DEV_CACHE (default ~/.cache/burrow-dev) and is refused unless its sha256
# matches the pin (GitHub's archive of the v1.4.8 tag). Run after
# scripts/git.sh, which empties <out>/bin. Never installs anything outside
# <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S04), PORTING.md.
#
# Usage: scripts/btop.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: btop.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
GCC_CACHE="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
BTOP_V=1.4.8
BTOP_SHA256=67e07c21b770a6d884c5e50ba1d2cfc90732ea57459367d8732ec7ecbeb3be5f

X="$GCC_CACHE/build/cross/bin/x86_64-linux-musl"
[ -x "$X-g++" ] || { echo "btop: no $X-g++ (make gcc builds W30's cross toolchain)"; exit 1; }

TAR="btop-$BTOP_V.tar.gz"
if [ ! -f "$CACHE/dl/$TAR" ]; then
  mkdir -p "$CACHE/dl"
  echo "btop: downloading btop $BTOP_V"
  curl -fsSL -o "$CACHE/dl/$TAR.part" "https://github.com/aristocratos/btop/archive/refs/tags/v$BTOP_V.tar.gz"
  mv "$CACHE/dl/$TAR.part" "$CACHE/dl/$TAR"
fi
echo "$BTOP_SHA256  $CACHE/dl/$TAR" | sha256sum -c --quiet - || { echo "btop: $TAR does not match the pinned sha256"; exit 1; }

B="$CACHE/build/btop-$BTOP_V"
LOG="$CACHE/build/btop.log"
STAMP="$CACHE/stamp/btop"
if [ ! -f "$STAMP" ] || [ "$0" -nt "$STAMP" ]; then
  rm -rf "$B" && mkdir -p "$CACHE/build" "$CACHE/stamp"
  tar -xzf "$CACHE/dl/$TAR" -C "$CACHE/build" --no-same-owner
  (cd "$B" && make -j"$JOBS" CXX="$X-g++" STATIC=true GPU_SUPPORT=false \
      ADDFLAGS="-static" > "$LOG" 2>&1) || { echo "btop: the build failed; the end of $LOG:"; tail -40 "$LOG"; exit 1; }
  touch "$STAMP"
fi
mkdir -p "$OUT/bin" "$OUT/share/btop"
cp "$B/bin/btop" "$OUT/bin/btop"
"$X-strip" "$OUT/bin/btop"
rm -rf "$OUT/share/btop/themes" && cp -R "$B/themes" "$OUT/share/btop/themes"
file "$OUT/bin/btop" | grep -Eq 'static(ally|-pie) linked' || { echo "btop: $OUT/bin/btop is not static"; exit 1; }
echo "btop: btop $BTOP_V (static for musl) -> $OUT/bin/btop, themes in share/btop/themes"
