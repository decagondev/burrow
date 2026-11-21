#!/usr/bin/env bash
# python.sh - fetch, verify and build CPython for Burrow (W29-S01): a build
# Python of the same version for the host (cross-compiling CPython needs
# one), then zlib, SQLite's amalgamation, OpenSSL (W29-S04, for ssl and
# _hashlib, its roots curl.se's CA bundle) and CPython 3.14 static for musl
# with the ports' cross toolchain (make ports first), every extension module
# built into one python3 (MODULE_BUILDTYPE=static). Downloads go once into
# $PY_CACHE (default ~/.cache/burrow-python) and are refused unless their
# sha256 matches the pin (the files as first fetched, checked against
# python.org's SHA-256 and sqlite.org's SHA3-256); zlib is copied from the X11
# cache when it has the same file. The result is the tree of the PYDATA disk,
# mounted at /opt/python: <out>/bin/python3 (a copy, FAT holds no links),
# <out>/lib/python3.14 with every module compiled to .pyc, <out>/python.env.
# It never installs anything outside $PY_CACHE and <out>.
# Docs: docs/04-plan/waves/WAVE-29-python.md, docs/06-guides/PORTING.md.
#
# Usage: scripts/python.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: python.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${PY_CACHE:-$HOME/.cache/burrow-python}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
X11_CACHE="${X11_CACHE:-$HOME/.cache/burrow-x11}"
JOBS="${JOBS:-$(nproc)}"
PY=3.14.10
PY_SHA256=de414a57119abef52784d8993e341d53aed635fc2b05c2607d9f98a2c5b72032
PYV=3.14 # the library directory's name
SQLITE=3540100
SQLITE_SHA256=926ef8d3eab93fbf6e06011901273eec076b25594a4e1cdadd50c987f4f6d64e
ZLIB=1.3.1
ZLIB_SHA256=9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23
OPENSSL=3.5.9 # W29-S04: ssl and _hashlib; the pin is openssl.org's published sha256
OPENSSL_SHA256=603f5602e2eef00d77fbd429d34dcd5822bb301757a1bc9cdb24c670f1eb859a
CACERT=cacert-2024-12-31.pem # curl.se's CA bundle, the one scripts/net-ports.sh pins
CACERT_SHA256=a3f328c21e39ddd1f2be1cea43ac0dec819eaa20a90425d7da901a11531b3aa5
NET_CACHE="${NET_CACHE:-$HOME/.cache/burrow-net}"
MOUNT=/opt/python # where the PYDATA disk is mounted on Burrow

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "python: no musl cross toolchain (make ports first)"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
AR="$CROSS/bin/x86_64-linux-musl-ar"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"

fetch() { # url file sha256 [another cache's copy]
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$CACHE/dl"
    if [ -n "${4:-}" ] && [ -f "$4" ]; then
      cp "$4" "$CACHE/dl/$2"
    else
      echo "python: downloading $1"
      curl -fsSL -o "$CACHE/dl/$2.part" "$1"
      mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
    fi
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "python: $2 does not match the pinned sha256"; exit 1; }
}
unpack() { # file dir-it-makes
  [ -d "$CACHE/src/$2" ] && return
  mkdir -p "$CACHE/src"
  tar -xf "$CACHE/dl/$1" -C "$CACHE/src" --no-same-owner
}
fail() { echo "python: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }

fetch "https://www.python.org/ftp/python/$PY/Python-$PY.tar.xz" "Python-$PY.tar.xz" "$PY_SHA256"
fetch "https://www.sqlite.org/2026/sqlite-autoconf-$SQLITE.tar.gz" "sqlite-autoconf-$SQLITE.tar.gz" "$SQLITE_SHA256"
fetch "https://zlib.net/fossils/zlib-$ZLIB.tar.gz" "zlib-$ZLIB.tar.gz" "$ZLIB_SHA256" "$X11_CACHE/dl/zlib-$ZLIB.tar.gz"
fetch "https://github.com/openssl/openssl/releases/download/openssl-$OPENSSL/openssl-$OPENSSL.tar.gz" "openssl-$OPENSSL.tar.gz" "$OPENSSL_SHA256"
fetch "https://curl.se/ca/$CACERT" "$CACERT" "$CACERT_SHA256" "$NET_CACHE/dl/$CACERT"
unpack "Python-$PY.tar.xz" "Python-$PY"
unpack "openssl-$OPENSSL.tar.gz" "openssl-$OPENSSL"
unpack "sqlite-autoconf-$SQLITE.tar.gz" "sqlite-autoconf-$SQLITE"
unpack "zlib-$ZLIB.tar.gz" "zlib-$ZLIB"
mkdir -p "$CACHE/build" "$CACHE/stamp"
SYS="$CACHE/build/sys"      # musl libraries CPython links against
HOSTPY="$CACHE/build/host"  # the build Python, for the host

# The build Python: the same version, for the host, never installed elsewhere.
if [ ! -f "$CACHE/stamp/host-$PY" ]; then
  log="$CACHE/build/host.log"
  rm -rf "$CACHE/build/host-obj" && mkdir -p "$CACHE/build/host-obj"
  (cd "$CACHE/build/host-obj" && "$CACHE/src/Python-$PY/configure" --prefix="$HOSTPY" --without-ensurepip \
    > "$log" 2>&1 && make -j"$JOBS" >> "$log" 2>&1 && make install >> "$log" 2>&1) || fail "the build Python" "$log"
  touch "$CACHE/stamp/host-$PY"
fi
echo "python: build Python $PY -> $HOSTPY"

# zlib: its own configure, static, into SYS.
if [ ! -f "$CACHE/stamp/zlib-$ZLIB" ]; then
  log="$CACHE/build/zlib.log"
  rm -rf "$CACHE/build/zlib" && cp -R "$CACHE/src/zlib-$ZLIB" "$CACHE/build/zlib"
  (cd "$CACHE/build/zlib" && CC="$CC" AR="$AR" CFLAGS="-O2" ./configure --static --prefix="$SYS" > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install >> "$log" 2>&1) || fail zlib "$log"
  touch "$CACHE/stamp/zlib-$ZLIB"
fi

# SQLite: the amalgamation compiled once, no loadable extensions (no dlopen).
if [ ! -f "$CACHE/stamp/sqlite-$SQLITE" ]; then
  log="$CACHE/build/sqlite.log"
  mkdir -p "$SYS/lib" "$SYS/include" "$SYS/lib/pkgconfig" "$CACHE/build/sqlite"
  "$CC" -O2 -DSQLITE_OMIT_LOAD_EXTENSION -DSQLITE_THREADSAFE=1 -DSQLITE_ENABLE_FTS5 -DSQLITE_ENABLE_MATH_FUNCTIONS \
    -c "$CACHE/src/sqlite-autoconf-$SQLITE/sqlite3.c" -o "$CACHE/build/sqlite/sqlite3.o" > "$log" 2>&1 || fail SQLite "$log"
  "$AR" rcs "$SYS/lib/libsqlite3.a" "$CACHE/build/sqlite/sqlite3.o"
  cp "$CACHE/src/sqlite-autoconf-$SQLITE/sqlite3.h" "$CACHE/src/sqlite-autoconf-$SQLITE/sqlite3ext.h" "$SYS/include/"
  printf 'prefix=%s\nlibdir=${prefix}/lib\nincludedir=${prefix}/include\nName: SQLite\nDescription: SQL database engine\nVersion: 3.54.1\nLibs: -L${libdir} -lsqlite3 -lm\nCflags: -I${includedir}\n' \
    "$SYS" > "$SYS/lib/pkgconfig/sqlite3.pc"
  touch "$CACHE/stamp/sqlite-$SQLITE"
fi
# OpenSSL (W29-S04): static, no dlopen (no-dso); its default certificates
# are /opt/python/ssl/cert.pem on the disk (the CA bundle, copied there).
if [ ! -f "$CACHE/stamp/openssl-$OPENSSL" ]; then
  log="$CACHE/build/openssl.log"
  rm -rf "$CACHE/build/openssl" && cp -R "$CACHE/src/openssl-$OPENSSL" "$CACHE/build/openssl"
  (cd "$CACHE/build/openssl" && ./Configure linux-x86_64 no-shared no-dso no-tests no-docs \
      --prefix="$SYS" --libdir=lib --openssldir="$MOUNT/ssl" CC="$CC" AR="$AR" -O2 > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install_sw >> "$log" 2>&1) || fail OpenSSL "$log"
  touch "$CACHE/stamp/openssl-$OPENSSL"
fi
echo "python: zlib $ZLIB, SQLite $SQLITE, OpenSSL $OPENSSL -> $SYS"

# CPython for musl: configure's run-time checks answered in config.site
# (user/python/config.site, PIT-111), every module static.
. "$ROOT/scripts/python-cpython.sh"
