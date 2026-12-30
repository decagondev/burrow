#!/usr/bin/env bash
# man.sh - the manual's programs (W58-S01): mandoc 1.14.6 (man, apropos,
# whatis, makewhatis and mandoc are one program) and its pager, less 710,
# static for musl with musl-gcc. zlib 1.3.1 (compressed pages) and bash.sh's
# ncurses (less's termcap calls) are linked in. mandoc is built with
# pledge(2) on (user/mandoc/burrow-pledge.h).
# Into <out>: bin/mandoc, bin/less, bin/makewhatis (a link, run on the host
# by scripts/manpages.py) and pages/man[1578], their own pages.
# Downloads go once into $DEV_CACHE (default ~/.cache/burrow-dev) and are
# refused unless their sha256 matches the pin (mandoc.bsd.lv and
# greenwoodsoftware.com on 2026-12-30; ftp.gnu.org has the same less).
# Never writes outside <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-58-manual.md (S01).
#
# Usage: scripts/man.sh <out-dir>   (after scripts/bash.sh)
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: man.sh <out-dir>}" && cd "$1" && pwd)"
REPO="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
CC="${MUSL_GCC:-musl-gcc}"
JOBS="${JOBS:-$(nproc)}"
MANDOC=1.14.6
MANDOC_SHA256=8bf0d570f01e70a6e124884088870cbed7537f36328d512909eb10cd53179d9c
LESS=710
LESS_SHA256=d1008fb78dcae1323ddab664bcb352a61f022b1b131bd8018548e021d975ec7a
ZLIB=1.3.1
ZLIB_SHA256=9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23
NCURSES="$CACHE/build/bash/sys" # scripts/bash.sh's

command -v "$CC" > /dev/null || { echo "man: no $CC (musl-tools)"; exit 1; }
[ -f "$NCURSES/lib/libncursesw.a" ] || { echo "man: no ncurses in $NCURSES (make bash)"; exit 1; }

fetch() { # url file sha256
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$CACHE/dl"
    echo "man: downloading $1"
    curl -fsSL -o "$CACHE/dl/$2.part" "$1"
    mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "man: $2 does not match the pinned sha256"; exit 1; }
}
fail() { echo "man: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }

fetch "https://mandoc.bsd.lv/snapshots/mandoc-$MANDOC.tar.gz" "mandoc-$MANDOC.tar.gz" "$MANDOC_SHA256"
fetch "https://www.greenwoodsoftware.com/less/less-$LESS.tar.gz" "less-$LESS.tar.gz" "$LESS_SHA256"
fetch "https://zlib.net/fossils/zlib-$ZLIB.tar.gz" "zlib-$ZLIB.tar.gz" "$ZLIB_SHA256"

# One build tree for each version of this script and header, so an old one is never mixed in.
KEY="$(cat "$0" "$REPO/user/mandoc/burrow-pledge.h" | sha256sum | cut -c1-12)"
B="$CACHE/build/man-$KEY"
SYS="$B/sys"
if [ ! -f "$B/stamp" ]; then
  mkdir -p "$B" "$SYS"
  for t in "mandoc-$MANDOC" "less-$LESS" "zlib-$ZLIB"; do tar -xzf "$CACHE/dl/$t.tar.gz" -C "$B" --no-same-owner; done
  log="$B/zlib.log"
  (cd "$B/zlib-$ZLIB" && CC="$CC" ./configure --prefix="$SYS" --static > "$log" 2>&1 &&
    make -j"$JOBS" install >> "$log" 2>&1) || fail zlib "$log"
  log="$B/mandoc.log"
  # OpenBSD's tmppath covers mkstemp's files in /tmp
  sed -i 's/ rpath wpath cpath tmppath / rpath wpath cpath /; s/ rpath tmppath / rpath wpath cpath /' "$B/mandoc-$MANDOC/main.c"
  ! grep -q tmppath "$B/mandoc-$MANDOC/main.c" || { echo "man: tmppath left in mandoc's main.c"; exit 1; }
  cat > "$B/mandoc-$MANDOC/configure.local" <<EOF
CC="$CC"
CFLAGS="-O2 -include $REPO/user/mandoc/burrow-pledge.h -I$SYS/include"
LDFLAGS="-static -L$SYS/lib"
OSNAME="Burrow"
OSENUM=MANDOC_OS_OTHER
UTF8_LOCALE=C.UTF-8
MANPATH_DEFAULT="/usr/share/man:/usr/local/share/man"
MANPATH_BASE="/usr/share/man"
BINM_PAGER=less
EOF
  (cd "$B/mandoc-$MANDOC" && ./configure > "$log" 2>&1 && make -j"$JOBS" mandoc >> "$log" 2>&1) || fail mandoc "$log"
  grep -q '^#define HAVE_PLEDGE 1' "$B/mandoc-$MANDOC/config.h" || fail "mandoc's pledge test" "$log"
  log="$B/less.log"
  (cd "$B/less-$LESS" && CC="$CC" CFLAGS="-O2" CPPFLAGS="-I$NCURSES/include" LDFLAGS="-static -L$NCURSES/lib" \
    ./configure --prefix=/usr --sysconfdir=/etc --with-regex=posix --with-editor=vi > "$log" 2>&1 &&
    make -j"$JOBS" less >> "$log" 2>&1) || fail less "$log"
  touch "$B/stamp"
fi

M="$B/mandoc-$MANDOC"
mkdir -p "$OUT/bin" "$OUT/pages/man1" "$OUT/pages/man5" "$OUT/pages/man7" "$OUT/pages/man8"
install -m 755 "$M/mandoc" "$B/less-$LESS/less" "$OUT/bin/"
strip "$OUT/bin/mandoc" "$OUT/bin/less"
for p in mandoc less; do
  file "$OUT/bin/$p" | grep -Eq 'static(ally|-pie) linked' || { echo "man: $OUT/bin/$p is not static"; exit 1; }
done
ln -sf mandoc "$OUT/bin/makewhatis"
install -m 644 "$M/man.1" "$M/apropos.1" "$M/mandoc.1" "$OUT/pages/man1/"
echo '.so man1/apropos.1' > "$OUT/pages/man1/whatis.1"
install -m 644 "$B/less-$LESS/less.nro" "$OUT/pages/man1/less.1"
install -m 644 "$M/man.conf.5" "$M/mandoc.db.5" "$OUT/pages/man5/"
install -m 644 "$M/man.7" "$M/mdoc.7" "$M/roff.7" "$M/tbl.7" "$M/eqn.7" "$M/mandoc_char.7" "$OUT/pages/man7/"
install -m 644 "$M/makewhatis.8" "$OUT/pages/man8/"
echo "man: mandoc $MANDOC ($(stat -c %s "$OUT/bin/mandoc") bytes), less $LESS ($(stat -c %s "$OUT/bin/less") bytes) -> $OUT"
