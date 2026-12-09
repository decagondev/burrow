#!/usr/bin/env bash
# tmux.sh - fetch, verify and build tmux for Burrow (W34-S06): tmux 3.5a
# static for musl with the ports' cross toolchain (make ports) over
# libevent 2.1 and ncurses 6.5, both static; and the terminfo entries the
# terminals Burrow has want (linux, st-256color, xterm-256color, screen and
# tmux and their 256-colour forms, vt100, dumb), compiled by the host's tic
# from ncurses' own terminfo.src into <out>/share/terminfo, where the
# DEVDATA disk's ncurses looks first. Since W34-S07 also GNU less 668 over
# the same ncurses (BUG-0118: git pages through less on a terminal, and
# busybox has no pager).
# Downloads go once into $DEV_CACHE (default ~/.cache/burrow-dev) and are
# refused unless their sha256 matches the pin (each project's release).
# Adds to the DEVDATA tree (<out>, mounted at /opt/dev): bin/tmux, bin/less
# and share/terminfo. Run after scripts/git.sh, which empties <out>/bin and
# share. The release ships cmd-parse.c, so no yacc is run (YACC=true
# satisfies configure). Never installs anything outside <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S06), PORTING.md.
#
# Usage: scripts/tmux.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: tmux.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
JOBS="${JOBS:-$(nproc)}"
TMUX_V=3.5a
TMUX_SHA256=16216bd0877170dfcc64157085ba9013610b12b082548c7c9542cc0103198951
LIBEVENT=2.1.12-stable
LIBEVENT_SHA256=92e6de1be9ec176428fd2367677e61ceffc2ee1cb119035037a27d346b0403bb
NCURSES=6.5
NCURSES_SHA256=136d91bc269a9a5785e5f9e980bc76ab57428f604ce3e5a5a90cebc767971cc6
LESS_V=668
LESS_SHA256=2819f55564d86d542abbecafd82ff61e819a3eec967faa36cd3e68f1596a44b8
MOUNT=/opt/dev # where the DEVDATA disk is mounted on Burrow
TERMS=linux,st,st-256color,xterm,xterm-256color,screen,screen-256color,tmux,tmux-256color,vt100,vt220,dumb

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "tmux: no musl cross toolchain (make ports first)"; exit 1; }
command -v tic > /dev/null || { echo "tmux: no tic on the host (ncurses-bin)"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"
HOST=x86_64-linux-musl

fetch() { # url file sha256
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$CACHE/dl"
    echo "tmux: downloading $1"
    curl -fsSL -o "$CACHE/dl/$2.part" "$1"
    mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "tmux: $2 does not match the pinned sha256"; exit 1; }
}
unpack() { # file dir-it-makes
  [ -d "$CACHE/src/$2" ] && return
  mkdir -p "$CACHE/src"
  tar -xf "$CACHE/dl/$1" -C "$CACHE/src" --no-same-owner
}
fail() { echo "tmux: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }

fetch "https://github.com/tmux/tmux/releases/download/$TMUX_V/tmux-$TMUX_V.tar.gz" "tmux-$TMUX_V.tar.gz" "$TMUX_SHA256"
fetch "https://github.com/libevent/libevent/releases/download/release-$LIBEVENT/libevent-$LIBEVENT.tar.gz" "libevent-$LIBEVENT.tar.gz" "$LIBEVENT_SHA256"
fetch "https://invisible-island.net/archives/ncurses/ncurses-$NCURSES.tar.gz" "ncurses-$NCURSES.tar.gz" "$NCURSES_SHA256"
fetch "https://www.greenwoodsoftware.com/less/less-$LESS_V.tar.gz" "less-$LESS_V.tar.gz" "$LESS_SHA256"
unpack "less-$LESS_V.tar.gz" "less-$LESS_V"
unpack "tmux-$TMUX_V.tar.gz" "tmux-$TMUX_V"
unpack "libevent-$LIBEVENT.tar.gz" "libevent-$LIBEVENT"
unpack "ncurses-$NCURSES.tar.gz" "ncurses-$NCURSES"
mkdir -p "$CACHE/build" "$CACHE/stamp"
SYS="$CACHE/build/tmux-sys" # static libraries and headers for tmux's link

# build <name> <src-dir> <configure arguments...>: out of tree, into SYS.
build() {
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/tmux-$name" ] && [ "$0" -ot "$CACHE/stamp/tmux-$name" ] && return
  local log="$CACHE/build/tmux-$name.log" b="$CACHE/build/tmux-$name"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && CC="$CC" CFLAGS="-O2" "$CACHE/src/$src/configure" --host=$HOST --prefix="$SYS" "$@" > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install >> "$log" 2>&1) || fail "$name" "$log"
  touch "$CACHE/stamp/tmux-$name"
}
build libevent "libevent-$LIBEVENT" --disable-shared --enable-static --disable-openssl --disable-samples \
  --disable-libevent-regress --disable-debug-mode
# ncurses: the wide library only, no programs or database (the host's tic
# compiles the entries below); it looks in /opt/dev's terminfo first, then
# PYDATA's (W29-S05) and the usual places.
build ncurses "ncurses-$NCURSES" --without-shared --with-normal --without-debug --without-ada --without-cxx \
  --without-cxx-binding --without-manpages --without-progs --without-tests --without-tack --disable-db-install \
  --enable-widec --enable-pc-files=no --with-default-terminfo-dir=$MOUNT/share/terminfo \
  --with-terminfo-dirs=$MOUNT/share/terminfo:/opt/python/share/terminfo:/usr/share/terminfo:/lib/terminfo
if [ ! -f "$CACHE/stamp/tmux-tmux" ] || [ "$0" -nt "$CACHE/stamp/tmux-tmux" ]; then
  log="$CACHE/build/tmux-tmux.log" b="$CACHE/build/tmux-tmux"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && CC="$CC" CFLAGS="-O2 -I$SYS/include -I$SYS/include/ncursesw" LDFLAGS="-static -L$SYS/lib" \
    PKG_CONFIG=false YACC=true LIBEVENT_CFLAGS="-I$SYS/include" LIBEVENT_LIBS="-levent_core" \
    LIBNCURSES_CFLAGS="-I$SYS/include/ncursesw" LIBNCURSES_LIBS="-lncursesw" \
    "$CACHE/src/tmux-$TMUX_V/configure" --host=$HOST --prefix=$MOUNT --enable-static --disable-utf8proc > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1) || fail tmux "$log"
  touch "$CACHE/stamp/tmux-tmux"
fi
# less (BUG-0118): static over the same ncurses.
build less "less-$LESS_V" --with-regex=posix CFLAGS="-O2 -I$SYS/include -I$SYS/include/ncursesw" \
  LDFLAGS="-static -L$SYS/lib" LIBS="-lncursesw"
mkdir -p "$OUT/bin" "$OUT/share/terminfo"
cp "$CACHE/build/tmux-tmux/tmux" "$OUT/bin/tmux"
cp "$CACHE/build/tmux-less/less" "$OUT/bin/less"
"$STRIP" "$OUT/bin/tmux" "$OUT/bin/less"
tic -x -o "$OUT/share/terminfo" -e "$TERMS" "$CACHE/src/ncurses-$NCURSES/misc/terminfo.src" 2> "$CACHE/build/tmux-tic.log" ||
  fail tic "$CACHE/build/tmux-tic.log"
echo "tmux: tmux $TMUX_V (static over libevent $LIBEVENT and ncurses $NCURSES) -> $OUT/bin/tmux, less $LESS_V -> $OUT/bin/less, $(find "$OUT/share/terminfo" -type f | wc -l) terminfo entries"
