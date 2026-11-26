#!/usr/bin/env bash
# nvim.sh - fetch, verify and build Neovim for Burrow (W34-S03): Neovim with
# its bundled dependencies (LuaJIT, libuv, luv, lpeg, unibilium, utf8proc,
# tree-sitter and its parsers), built with the ports' musl toolchain (make
# ports). That toolchain targets the host's own architecture, so the build's
# generators (nlua0, LuaJIT's buildvm) run on the host as they are built:
# no cross mode. The dependencies are static; nvim itself is linked against
# musl's loader (/lib/ld-musl-x86_64.so.1, in every Burrow root and on the
# host with musl-tools), since the tree-sitter parsers are shared objects it
# dlopens. No gettext (musl's iconv), no clipboard providers. The tarball is
# pinned by sha256 into $DEV_CACHE (default ~/.cache/burrow-dev); its
# cmake.deps/deps.txt pins every dependency by sha256, and their downloads
# are kept in $DEV_CACHE/dl/nvim-deps. The result joins the DEVDATA tree
# (git.sh's), mounted at /opt/dev: <out>/bin/nvim, <out>/share/nvim/runtime,
# <out>/lib/nvim/parser. It never installs anything outside <out> and the
# cache.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md, docs/06-guides/PORTING.md.
#
# Usage: scripts/nvim.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: nvim.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
JOBS="${JOBS:-$(nproc)}"
NVIM=0.12.6
NVIM_SHA256=8629fdc5eb951daf89a76f68cad12f2f1e03fab0d539150ba3fe6d177d254b7f
MOUNT=/opt/dev # where the DEVDATA disk is mounted on Burrow

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "nvim: no musl toolchain (make ports first)"; exit 1; }
command -v cmake >/dev/null && command -v ninja >/dev/null || { echo "nvim: needs cmake and ninja on the host"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"
fail() { echo "nvim: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }

tarball="$CACHE/dl/neovim-$NVIM.tar.gz"
if [ ! -f "$tarball" ]; then
  mkdir -p "$CACHE/dl"
  echo "nvim: downloading Neovim $NVIM"
  curl -fsSL -o "$tarball.part" "https://github.com/neovim/neovim/archive/refs/tags/v$NVIM.tar.gz"
  mv "$tarball.part" "$tarball"
fi
echo "$NVIM_SHA256  $tarball" | sha256sum -c --quiet - || { echo "nvim: neovim-$NVIM.tar.gz does not match the pinned sha256"; exit 1; }
SRC="$CACHE/src/neovim-$NVIM"
[ -d "$SRC" ] || { mkdir -p "$CACHE/src" && tar -xzf "$tarball" -C "$CACHE/src" --no-same-owner; }
B="$CACHE/build/nvim"
mkdir -p "$B" "$CACHE/dl/nvim-deps" "$CACHE/stamp"

# The dependencies: cmake.deps, every download checked against deps.txt.
if [ ! -f "$CACHE/stamp/nvim-deps-$NVIM" ] || [ "$0" -nt "$CACHE/stamp/nvim-deps-$NVIM" ]; then
  log="$B/deps.log"
  rm -rf "$B/deps"
  cmake -S "$SRC/cmake.deps" -B "$B/deps" -G Ninja -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_C_COMPILER="$CC" -DDEPS_DOWNLOAD_DIR="$CACHE/dl/nvim-deps" \
    -DUSE_BUNDLED_GETTEXT=OFF -DUSE_BUNDLED_LIBICONV=OFF > "$log" 2>&1 || fail "deps configure" "$log"
  cmake --build "$B/deps" -j "$JOBS" >> "$log" 2>&1 || fail "deps" "$log"
  # LuaJIT installs a shared library beside its static one, and CMake
  # would take it: only the static ones stay, so nvim needs musl's libc alone
  # (the parsers below lib/nvim/parser are shared objects and stay)
  find "$B/deps/usr/lib" -maxdepth 1 -name '*.so*' -delete
  touch "$CACHE/stamp/nvim-deps-$NVIM"
fi

# Neovim itself, against musl's loader, installed under /opt/dev.
if [ ! -f "$CACHE/stamp/nvim-$NVIM" ] || [ "$0" -nt "$CACHE/stamp/nvim-$NVIM" ]; then
  log="$B/nvim.log"
  rm -rf "$B/nvim" "$B/destdir"
  cmake -S "$SRC" -B "$B/nvim" -G Ninja -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_C_COMPILER="$CC" -DDEPS_PREFIX="$B/deps/usr" -DCMAKE_INSTALL_PREFIX="$MOUNT" \
    -DENABLE_LIBINTL=OFF -DICONV_INCLUDE_DIR="$CROSS/x86_64-linux-musl/include" \
    > "$log" 2>&1 || fail "nvim configure" "$log"
  # iconv is musl's own: left to CMake, its header was found in the host's
  # /usr/include, and glibc's headers broke every file of nvim
  ! grep -q -- '-isystem /usr/include' "$B/nvim/build.ninja" || fail "nvim configure (a host include path)" "$log"
  cmake --build "$B/nvim" -j "$JOBS" >> "$log" 2>&1 || fail "nvim" "$log"
  DESTDIR="$B/destdir" cmake --install "$B/nvim" >> "$log" 2>&1 || fail "nvim install" "$log"
  touch "$CACHE/stamp/nvim-$NVIM"
fi
rm -rf "$OUT/share/nvim" "$OUT/lib/nvim" "$OUT/bin/nvim"
cp -a "$B/destdir$MOUNT/." "$OUT/"
"$STRIP" "$OUT/bin/nvim"
needed=$(readelf -d "$OUT/bin/nvim" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p' | tr '\n' ' ')
[ "$needed" = "libc.so " ] || { echo "nvim: nvim needs $needed, not musl's libc.so alone"; exit 1; }
find "$OUT/lib/nvim" -name '*.so' -exec "$STRIP" --strip-unneeded {} +
echo "nvim: Neovim $NVIM -> $OUT/bin/nvim ($(du -sh "$OUT/share/nvim" | cut -f1) of runtime, $(ls "$OUT/lib/nvim/parser" | wc -l) parsers)"
