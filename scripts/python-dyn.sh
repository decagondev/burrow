#!/usr/bin/env bash
# python-dyn.sh - a second CPython for Burrow, dynamic (W30-S05): the same
# CPython 3.14 source, build Python and cross toolchain as scripts/python.sh
# (run make python first), but python3 linked against musl's loader
# (/lib/ld-musl-x86_64.so.1) and its extension modules built as shared
# objects it loads with dlopen (MODULE_BUILDTYPE=shared), zlib, SQLite and
# OpenSSL compiled again with -fPIC for them. Prefix /opt/pydyn: the PYDYN
# disk (ext2: links and modes, scripts/mkext2.py). Its sysconfig names
# Burrow's own tools (gcc, ar, no host paths), so pip builds C
# extensions on Burrow with /opt/gcc's GCC (W30-S01). Nothing is downloaded
# here.
# The REPL's banner says "on burrow" (scripts/python-banner.sh).
# Never writes outside $PY_CACHE/build/dyn* and <out>.
# Docs: docs/04-plan/waves/WAVE-30-gcc.md (S05).
#
# Usage: scripts/python-dyn.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: python-dyn.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${PY_CACHE:-$HOME/.cache/burrow-python}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
JOBS="${JOBS:-$(nproc)}"
PY=3.14.10
PYV=3.14
SQLITE=3540100
ZLIB=1.3.1
OPENSSL=3.5.9
MOUNT=/opt/pydyn
CROSS="$PORTS/cross/x86_64-linux-musl-cross"
CC="$CROSS/bin/x86_64-linux-musl-gcc"
AR="$CROSS/bin/x86_64-linux-musl-ar"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"
HOSTPY="$CACHE/build/host"
SRC="$CACHE/src"
B="$CACHE/build/dyn"
SYS="$B/sys"
mkdir -p "$B" "$CACHE/stamp"
fail() { echo "python-dyn: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }
for need in "$CC" "$HOSTPY/bin/python$PYV" "$SRC/Python-$PY/configure" "$SRC/zlib-$ZLIB" \
            "$SRC/sqlite-autoconf-$SQLITE" "$SRC/openssl-$OPENSSL"; do
  [ -e "$need" ] || { echo "python-dyn: no $need (make ports python first)"; exit 1; }
done

# The libraries again, position-independent, for shared modules.
if [ ! -f "$CACHE/stamp/dyn-libs" ]; then
  log="$B/libs.log"
  rm -rf "$SYS" "$B/zlib" "$B/sqlite" "$B/openssl" && mkdir -p "$SYS/lib/pkgconfig" "$SYS/include" "$B/sqlite"
  cp -R "$SRC/zlib-$ZLIB" "$B/zlib"
  (cd "$B/zlib" && CC="$CC" AR="$AR" CFLAGS="-O2 -fPIC" ./configure --static --prefix="$SYS" > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install >> "$log" 2>&1) || fail zlib "$log"
  "$CC" -O2 -fPIC -DSQLITE_THREADSAFE=1 -DSQLITE_ENABLE_FTS5 -DSQLITE_ENABLE_MATH_FUNCTIONS \
    -c "$SRC/sqlite-autoconf-$SQLITE/sqlite3.c" -o "$B/sqlite/sqlite3.o" >> "$log" 2>&1 || fail SQLite "$log"
  "$AR" rcs "$SYS/lib/libsqlite3.a" "$B/sqlite/sqlite3.o"
  cp "$SRC/sqlite-autoconf-$SQLITE/sqlite3.h" "$SRC/sqlite-autoconf-$SQLITE/sqlite3ext.h" "$SYS/include/"
  printf 'prefix=%s\nlibdir=${prefix}/lib\nincludedir=${prefix}/include\nName: SQLite\nDescription: SQL database engine\nVersion: 3.54.1\nLibs: -L${libdir} -lsqlite3 -lm\nCflags: -I${includedir}\n' \
    "$SYS" > "$SYS/lib/pkgconfig/sqlite3.pc"
  cp -R "$SRC/openssl-$OPENSSL" "$B/openssl"
  (cd "$B/openssl" && ./Configure linux-x86_64 no-shared no-dso no-tests no-docs -fPIC \
      --prefix="$SYS" --libdir=lib --openssldir="$MOUNT/ssl" CC="$CC" AR="$AR" -O2 >> "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install_sw >> "$log" 2>&1) || fail OpenSSL "$log"
  touch "$CACHE/stamp/dyn-libs"
fi

# CPython: shared modules, python3 dynamic (-export-dynamic, CPython's own).
OBJ="$B/cpython"
STAGE="$B/stage"
SITE="$ROOT/user/python/config-dyn.site"
if [ ! -f "$CACHE/stamp/dyn-cpython-$PY" ] || [ "$SITE" -nt "$CACHE/stamp/dyn-cpython-$PY" ] ||
   [ "$ROOT/scripts/python-banner.sh" -nt "$CACHE/stamp/dyn-cpython-$PY" ]; then
  log="$B/cpython.log"
  rm -rf "$OBJ" "$STAGE" && mkdir -p "$OBJ"
  sh "$ROOT/scripts/python-banner.sh" "$SRC/Python-$PY" "$B/cpython-src"
  (cd "$OBJ" && CONFIG_SITE="$SITE" PKG_CONFIG_PATH= PKG_CONFIG_LIBDIR="$SYS/lib/pkgconfig" \
    CC="$CC" AR="$AR" CFLAGS="-O2" CPPFLAGS="-I$SYS/include" LDFLAGS="-L$SYS/lib" \
    "$B/cpython-src/configure" --host=x86_64-linux-musl --build=x86_64-pc-linux-gnu \
      --with-build-python="$HOSTPY/bin/python$PYV" --prefix="$MOUNT" \
      --disable-shared --enable-ipv6 --with-ensurepip=no --without-system-libmpdec --without-system-expat --with-openssl="$SYS" \
    > "$log" 2>&1) || fail "CPython configure" "$log"
  make -C "$OBJ" -j"$JOBS" >> "$log" 2>&1 || fail "CPython" "$log"
  make -C "$OBJ" install DESTDIR="$STAGE" >> "$log" 2>&1 || fail "CPython install" "$log"
  touch "$CACHE/stamp/dyn-cpython-$PY"
fi
grep -A30 'The necessary bits to build these optional modules were not found' "$B/cpython.log" | sed -n '1,8p' || true

# The disk's tree: bin, lib (no tests, Tk or IDLE), include (for C
# extensions), OpenSSL's roots; sysconfig rewritten to Burrow's tools.
rm -rf "$OUT/bin" "$OUT/lib" "$OUT/include" "$OUT/wheels" && mkdir -p "$OUT/bin" "$OUT/lib"
"$STRIP" -o "$OUT/bin/python$PYV" "$STAGE$MOUNT/bin/python$PYV"
ln -s "python$PYV" "$OUT/bin/python3"
tar -C "$STAGE$MOUNT/lib" -cf - \
  --exclude="python$PYV/test" --exclude="python$PYV/idlelib" --exclude="python$PYV/tkinter" \
  --exclude="python$PYV/turtledemo" --exclude='__pycache__' --exclude='*.a' "python$PYV" | tar -C "$OUT/lib" -xf -
find "$OUT/lib/python$PYV/lib-dynload" -name '*.so' -exec "$STRIP" --strip-unneeded {} +
cp -R "$STAGE$MOUNT/include" "$OUT/include"
grep -rlIF -e "$CROSS/bin/x86_64-linux-musl-" -e "$SYS" "$OUT/lib/python$PYV" | while read -r f; do
  sed -i "s#$CROSS/bin/x86_64-linux-musl-##g; s#-L$SYS/lib##g; s#-I$SYS/include##g; s#$SYS#$MOUNT#g" "$f"
done
# What an extension's build reads must name Burrow's tools and paths (the
# rest of the build variables keep the host's source tree, as any install).
"$HOSTPY/bin/python$PYV" - "$OUT/lib/python$PYV" "$CROSS" "$CACHE" <<'EOF'
import glob, runpy, sys
lib, cross, cache = sys.argv[1:]
data = runpy.run_path(glob.glob(f"{lib}/_sysconfigdata_*.py")[0])["build_time_vars"]
keys = "CC CXX LDSHARED LDCXXSHARED AR CFLAGS CCSHARED LDFLAGS CFLAGSFORSHARED INCLUDEPY LIBDIR".split()
bad = [f"{k}={data[k]!r}" for k in keys if k in data and (cross in str(data[k]) or cache in str(data[k]))]
if bad or data["CC"].split()[0] != "gcc":
    sys.exit("python-dyn: sysconfig still names the host: " + "; ".join(bad or [data["CC"]]))
EOF
mkdir -p "$OUT/ssl" && cp "$CACHE/dl/cacert-2024-12-31.pem" "$OUT/ssl/cert.pem"  # OpenSSL's default roots
cp "$ROOT/user/python/pydyn.env" "$OUT/pydyn.env"
"$HOSTPY/bin/python$PYV" -m compileall -q -j0 --invalidation-mode unchecked-hash -d "$MOUNT/lib/python$PYV" \
  "$OUT/lib/python$PYV" > "$B/compile.log" 2>&1 || true
echo "python-dyn: CPython $PY dynamic, $(ls "$OUT/lib/python$PYV/lib-dynload" | wc -l) shared modules ($(du -sm "$OUT" | cut -f1) MiB) -> $OUT"
