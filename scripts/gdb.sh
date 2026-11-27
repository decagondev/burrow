#!/usr/bin/env bash
# gdb.sh - fetch, verify and build gdb for Burrow (W35-S05): gdb 16.3 with
# gdbserver, static for musl with the ports' cross toolchain (make ports),
# over GMP and MPFR (the sources W30's scripts/gcc.sh keeps in its cache),
# gdb's own readline and the wide ncurses scripts/tmux.sh builds (for the
# TUI); no Python, no Guile, no debuginfod, no simulators, no expat (gdb
# reads no XML target description natively; gdbserver sends its own). Into
# the DEVDATA tree (<out>, mounted at /opt/dev) as bin/gdb and
# bin/gdbserver, with gdb's data directory in share/gdb.
# Downloads go once into $DEV_CACHE (default ~/.cache/burrow-dev) and are
# refused unless their sha256 matches the pin (the release tarball, whose
# GNU signature was checked against gnu-keyring.gpg when it was pinned).
# Run after scripts/git.sh (which empties <out>/bin and share) and
# scripts/tmux.sh (its ncurses). Never installs anything outside <out> and
# the cache.
# Docs: docs/04-plan/waves/WAVE-35-debugging.md (S05), PORTING.md.
#
# Usage: scripts/gdb.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: gdb.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
GCC_CACHE="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
GDB_V=16.3
GDB_SHA256=bcfcd095528a987917acf9fff3f1672181694926cc18d609c99d0042c00224c5
GMP=gmp-6.3.0
MPFR=mpfr-4.2.1
MOUNT=/opt/dev # where the DEVDATA disk is mounted on Burrow

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "gdb: no musl cross toolchain (make ports first)"; exit 1; }
for d in "$GCC_CACHE/src/$GMP" "$GCC_CACHE/src/$MPFR"; do
  [ -d "$d" ] || { echo "gdb: no $d (make gcc keeps GMP and MPFR there)"; exit 1; }
done
NC="$CACHE/build/tmux-sys" # scripts/tmux.sh's static wide ncurses
[ -f "$NC/lib/libncursesw.a" ] || { echo "gdb: no $NC/lib/libncursesw.a (make tmux first)"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
CXX="$CROSS/bin/x86_64-linux-musl-g++"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"
HOST=x86_64-linux-musl

TAR="gdb-$GDB_V.tar.xz"
if [ ! -f "$CACHE/dl/$TAR" ]; then
  mkdir -p "$CACHE/dl"
  echo "gdb: downloading gdb $GDB_V"
  curl -fsSL -o "$CACHE/dl/$TAR.part" "https://ftp.gnu.org/gnu/gdb/$TAR"
  mv "$CACHE/dl/$TAR.part" "$CACHE/dl/$TAR"
fi
echo "$GDB_SHA256  $CACHE/dl/$TAR" | sha256sum -c --quiet - || { echo "gdb: $TAR does not match the pinned sha256"; exit 1; }
[ -d "$CACHE/src/gdb-$GDB_V" ] || { mkdir -p "$CACHE/src" && tar -xf "$CACHE/dl/$TAR" -C "$CACHE/src" --no-same-owner; }
mkdir -p "$CACHE/build" "$CACHE/stamp"
SYS="$CACHE/build/gdb-sys" # GMP and MPFR, static, for gdb's link
fail() { echo "gdb: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }

# build <name> <src-dir> <configure arguments...>: out of tree, into SYS.
build() {
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/gdb-$name" ] && [ "$0" -ot "$CACHE/stamp/gdb-$name" ] && return
  local log="$CACHE/build/gdb-$name.log" b="$CACHE/build/gdb-$name"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && CC="$CC" CFLAGS="-O2" "$src/configure" --host=$HOST --prefix="$SYS" "$@" > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install >> "$log" 2>&1) || fail "$name" "$log"
  touch "$CACHE/stamp/gdb-$name"
}
build gmp "$GCC_CACHE/src/$GMP" --disable-shared --enable-static
build mpfr "$GCC_CACHE/src/$MPFR" --disable-shared --enable-static --with-gmp="$SYS"

if [ ! -f "$CACHE/stamp/gdb-gdb" ] || [ "$0" -nt "$CACHE/stamp/gdb-gdb" ]; then
  log="$CACHE/build/gdb-gdb.log" b="$CACHE/build/gdb-gdb"
  rm -rf "$b" && mkdir -p "$b"
  # -static-pie in the compiler command: libtool drops -static from LDFLAGS
  # and from the command alike when it links gdb, but passes -static-pie on.
  (cd "$b" && CC="$CC -static-pie" CXX="$CXX -static-pie" CFLAGS="-O2 -I$NC/include -I$NC/include/ncursesw" CXXFLAGS="-O2 -I$NC/include -I$NC/include/ncursesw" \
    LDFLAGS="-static -L$NC/lib" "$CACHE/src/gdb-$GDB_V/configure" --host=$HOST --prefix=$MOUNT \
    --with-gmp="$SYS" --with-mpfr="$SYS" --enable-tui --with-curses --without-python --without-guile \
    --without-debuginfod --without-expat --without-lzma --without-zstd --without-babeltrace --without-intel-pt \
    --without-xxhash --disable-sim --disable-nls --disable-werror --disable-binutils --disable-ld --disable-gas \
    --disable-gprof --disable-gprofng --disable-sframe --enable-gdbserver --disable-source-highlight \
    --with-system-readline=no > "$log" 2>&1 &&
    make -j"$JOBS" all-gdb all-gdbserver >> "$log" 2>&1) || fail gdb "$log"
  touch "$CACHE/stamp/gdb-gdb"
fi
b="$CACHE/build/gdb-gdb"
mkdir -p "$OUT/bin" "$OUT/share/gdb"
cp "$b/gdb/gdb" "$OUT/bin/gdb"
cp "$b/gdbserver/gdbserver" "$OUT/bin/gdbserver"
"$STRIP" "$OUT/bin/gdb" "$OUT/bin/gdbserver"
rm -rf "$OUT/share/gdb" && cp -r "$b/gdb/data-directory" "$OUT/share/gdb"
for f in gdb gdbserver; do
  file "$OUT/bin/$f" | grep -Eq 'static(ally|-pie) linked' || { echo "gdb: $OUT/bin/$f is not static"; exit 1; }
done
echo "gdb: gdb $GDB_V and gdbserver (static for musl) -> $OUT/bin, data directory -> $OUT/share/gdb"
