# python-cpython.sh - the CPython half of scripts/python.sh (W29-S01),
# sourced by it with CACHE, ROOT, OUT, SYS, HOSTPY, PY, PYV, CC, AR, STRIP,
# JOBS, OPENSSL and CACERT set: configure CPython for musl with the build Python and
# user/python/config.site, every module static (MODULE_BUILDTYPE=static),
# linked -static; install into a staging tree (the build Python compiles
# every module to .pyc there) and copy what the PYDATA disk holds into OUT.
# It never writes outside $CACHE and $OUT.
# Docs: docs/04-plan/waves/WAVE-29-python.md.

# W30-S05: built from a copy whose REPL banner says "on burrow"
# (scripts/python-banner.sh; sys.platform stays "linux").
SRC="$CACHE/build/cpython-src"
OBJ="$CACHE/build/cpython"
STAGE="$CACHE/build/stage"
if [ ! -f "$CACHE/stamp/cpython-$PY" ] || [ "$ROOT/user/python/config.site" -nt "$CACHE/stamp/cpython-$PY" ] ||
   [ "$CACHE/stamp/openssl-$OPENSSL" -nt "$CACHE/stamp/cpython-$PY" ] ||
   [ "$ROOT/scripts/python-banner.sh" -nt "$CACHE/stamp/cpython-$PY" ]; then
  log="$CACHE/build/cpython.log"
  rm -rf "$OBJ" "$STAGE" && mkdir -p "$OBJ"
  sh "$ROOT/scripts/python-banner.sh" "$CACHE/src/Python-$PY" "$SRC"
  (cd "$OBJ" && CONFIG_SITE="$ROOT/user/python/config.site" MODULE_BUILDTYPE=static \
    PKG_CONFIG_PATH= PKG_CONFIG_LIBDIR="$SYS/lib/pkgconfig" \
    CC="$CC" AR="$AR" CFLAGS="-O2" CPPFLAGS="-I$SYS/include" LDFLAGS="-L$SYS/lib -static" \
    "$SRC/configure" --host=x86_64-linux-musl --build=x86_64-pc-linux-gnu \
      --with-build-python="$HOSTPY/bin/python$PYV" --prefix="$MOUNT" \
      --disable-shared --enable-ipv6 --with-ensurepip=no --without-system-libmpdec --without-system-expat --with-openssl="$SYS" \
    > "$log" 2>&1) || fail "CPython configure" "$log"
  make -C "$OBJ" -j"$JOBS" >> "$log" 2>&1 || fail "CPython" "$log"
  make -C "$OBJ" install DESTDIR="$STAGE" >> "$log" 2>&1 || fail "CPython install" "$log"
  touch "$CACHE/stamp/cpython-$PY"
fi
grep -A30 'The necessary bits to build these optional modules were not found' "$CACHE/build/cpython.log" | sed -n '1,8p' || true

# The disk: python3 (stripped, a copy), the library without what is not
# shipped (Tk, IDLE, the turtle demo, the static library and its Makefile,
# the tests until S03, the compiled files, made again below), python.env.
rm -rf "$OUT/bin" "$OUT/lib" && mkdir -p "$OUT/bin" "$OUT/lib"
"$STRIP" -o "$OUT/bin/python3" "$STAGE$MOUNT/bin/python$PYV"
tar -C "$STAGE$MOUNT/lib" -cf - \
  --exclude="python$PYV/test" --exclude="python$PYV/idlelib" --exclude="python$PYV/tkinter" \
  --exclude="python$PYV/turtledemo" --exclude="python$PYV/config-$PYV-*" \
  --exclude='__pycache__' "python$PYV" | tar -C "$OUT/lib" -xf -
# W29-S02: the library as lib/python314.zip (scripts/python-zip.py: sources
# and unchecked-hash .pyc, stored), a third quicker to start from on FAT
# (PIT-112); lib-dynload stays, empty (every module is built in), as the
# landmark python3 finds its exec_prefix by (without it every start warns),
# and site-packages for pip and venv.
"$HOSTPY/bin/python$PYV" "$ROOT/scripts/python-zip.py" "$OUT/lib"
cp "$ROOT/user/python/python.env" "$OUT/python.env"
# W29-S04: OpenSSL's default roots (--openssldir=/opt/python/ssl).
mkdir -p "$OUT/ssl" && cp "$CACHE/dl/$CACERT" "$OUT/ssl/cert.pem"
# W29-S05: the terminfo entries 3.14's REPL reads (_pyrepl/terminfo.py, no
# curses): linux for the screen console and xterm-256color from the host's
# ncurses-base, st-256color compiled by the host's tic from st's own st.info
# when make x11 has unpacked it (the st that runs on Burrow); TERMINFO_DIRS
# in python.env points there.
mkdir -p "$OUT/share/terminfo/l" "$OUT/share/terminfo/x"
for t in l/linux x/xterm-256color; do
  src=
  for d in /usr/share/terminfo /lib/terminfo; do [ -f "$d/$t" ] && { src="$d/$t"; break; }; done
  [ -n "$src" ] || { echo "python: the host has no terminfo entry $t (ncurses-base)"; exit 1; }
  cp "$src" "$OUT/share/terminfo/$t"
done
STINFO=
for f in "$X11_CACHE"/src/st-*/st.info; do [ -f "$f" ] && STINFO="$f"; done
if [ -n "$STINFO" ]; then tic -x -e st-256color -o "$OUT/share/terminfo" "$STINFO"
else echo "python: no st.info (make x11 unpacks st); the REPL in st falls back to its basic editor"; fi

# W29-S03: CPython's own tests, for the PYTESTS disk (never the PYDATA
# disk): the test package as a tree with unchecked-hash .pyc, which the
# smokes find at /mnt/lib/test (PYTHONPATH=/mnt/lib). Some of its files are
# not valid Python on purpose, so compileall's status is not checked.
TESTOUT="${PY_TEST_OUT:-$(dirname "$OUT")/python-test}"
rm -rf "$TESTOUT" && mkdir -p "$TESTOUT"
tar -C "$STAGE$MOUNT/lib/python$PYV" -cf - --exclude='__pycache__' test | tar -C "$TESTOUT" -xf -
"$HOSTPY/bin/python$PYV" -m compileall -q -j0 --invalidation-mode unchecked-hash -d /mnt/lib/test "$TESTOUT/test" \
  > "$CACHE/build/compile-tests.log" 2>&1 || true

# FAT folds case: two names that differ only in case would be one file.
"$HOSTPY/bin/python$PYV" - "$OUT" "$TESTOUT" <<'EOF'
import os, sys
for top in sys.argv[1:]:
    seen = {}
    for d, dirs, files in os.walk(top):
        for n in dirs + files:
            k = os.path.join(d, n).lower()
            if k in seen:
                sys.exit(f"python: {os.path.join(d, n)} and {seen[k]} differ only in case")
            seen[k] = os.path.join(d, n)
EOF
echo "python: CPython $PY ($(du -m "$OUT/bin/python3" | cut -f1) MiB) and its library ($(du -sm "$OUT/lib" | cut -f1) MiB) -> $OUT"
echo "python: its tests ($(du -sm "$TESTOUT" | cut -f1) MiB) -> $TESTOUT"
