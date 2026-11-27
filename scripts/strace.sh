#!/usr/bin/env bash
# strace.sh - fetch, verify and build strace for Burrow (W35-S04): strace 7.3
# static for musl with the ports' cross toolchain (make ports), no
# multiple-personality support (Burrow runs x86-64 programs only), no stack
# traces (no libunwind or libdw), into the DEVDATA tree (<out>, mounted at
# /opt/dev) as bin/strace. The same binary traces the fixed program on the
# host for make strace-smoke's comparison, so both sides print in one format.
# The download goes once into $DEV_CACHE (default ~/.cache/burrow-dev) and is
# refused unless its sha256 matches the pin (the release tarball, whose
# signature by strace's maintainer was checked when it was pinned).
# Run after scripts/git.sh, which empties <out>/bin. Never installs anything
# outside <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-35-debugging.md (S04), PORTING.md.
#
# Usage: scripts/strace.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: strace.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
JOBS="${JOBS:-$(nproc)}"
STRACE_V=7.3
STRACE_SHA256=529634c40910895a9a1f3c5c1e65da2ca9ed72fb158dfc4bcc89efdf05e39b72

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "strace: no musl cross toolchain (make ports first)"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"

TAR="strace-$STRACE_V.tar.xz"
if [ ! -f "$CACHE/dl/$TAR" ]; then
  mkdir -p "$CACHE/dl"
  echo "strace: downloading strace $STRACE_V"
  curl -fsSL -o "$CACHE/dl/$TAR.part" "https://github.com/strace/strace/releases/download/v$STRACE_V/$TAR"
  mv "$CACHE/dl/$TAR.part" "$CACHE/dl/$TAR"
fi
echo "$STRACE_SHA256  $CACHE/dl/$TAR" | sha256sum -c --quiet - || { echo "strace: $TAR does not match the pinned sha256"; exit 1; }
[ -d "$CACHE/src/strace-$STRACE_V" ] || { mkdir -p "$CACHE/src" && tar -xf "$CACHE/dl/$TAR" -C "$CACHE/src" --no-same-owner; }

B="$CACHE/build/strace"
LOG="$CACHE/build/strace.log"
STAMP="$CACHE/stamp/strace"
if [ ! -f "$STAMP" ] || [ "$0" -nt "$STAMP" ]; then
  rm -rf "$B" && mkdir -p "$B" "$CACHE/stamp"
  (cd "$B" && CC="$CC" CFLAGS="-O2" LDFLAGS="-static" "$CACHE/src/strace-$STRACE_V/configure" \
      --host=x86_64-linux-musl --enable-mpers=no --disable-gcc-Werror --without-libunwind \
      --without-libdw --without-libselinux > "$LOG" 2>&1 &&
    make -j"$JOBS" >> "$LOG" 2>&1) || { echo "strace: the build failed; the end of $LOG:"; tail -40 "$LOG"; exit 1; }
  touch "$STAMP"
fi
mkdir -p "$OUT/bin"
cp "$B/src/strace" "$OUT/bin/strace"
"$STRIP" "$OUT/bin/strace"
file "$OUT/bin/strace" | grep -Eq 'static(ally|-pie) linked' || { echo "strace: $OUT/bin/strace is not static"; exit 1; }
echo "strace: strace $STRACE_V (static for musl) -> $OUT/bin/strace"
