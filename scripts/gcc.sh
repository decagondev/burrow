#!/usr/bin/env bash
# gcc.sh - fetch, verify and build a native toolchain for Burrow (W30-S01):
# binutils, GCC (C and C++, with GMP, MPFR and MPC built in its tree) and
# GNU make, static programs for x86_64-linux-musl that compile for
# x86_64-linux-musl, installed for /opt/gcc (the GCCDATA disk) with musl's
# headers and libraries as their sysroot (/opt/gcc/sysroot/usr). GCC 14's
# target libraries (libgcc, libstdc++) must be built by a GCC 14, and the
# ports' cross toolchain is GCC 11, so it goes in two steps: a cross
# binutils and GCC 14 for the host first (into $GCC_CACHE/build/cross), then
# the toolchain itself, built by that cross compiler (build != host ==
# target: a "cross-native" build). Downloads go once into $GCC_CACHE
# (default ~/.cache/burrow-gcc) and are refused unless their sha256 matches
# the pin (the files as first fetched, whose GNU signatures were checked
# against gnu-keyring.gpg). It never installs anything outside $GCC_CACHE
# and <out-link>. Needs the ports' cross toolchain (make ports) for musl.
# The tree is made in $GCC_CACHE/root and <out-link> becomes a symbolic link
# to it: Linux's headers have names that differ only in case (xt_MARK.h and
# xt_mark.h), which WSL's /mnt/c cannot hold apart. An <out-link> that is
# anything but a link is left alone and refused.
# Docs: docs/04-plan/waves/WAVE-30-gcc.md, docs/06-guides/PORTING.md.
#
# Usage: scripts/gcc.sh <out-link>
set -euo pipefail
LINK="${1:?usage: gcc.sh <out-link>}"
if [ -e "$LINK" ] && [ ! -L "$LINK" ]; then echo "gcc: $LINK exists and is not a symbolic link; move it away"; exit 1; fi
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
JOBS="${JOBS:-$(nproc)}"
GCC=14.3.0
GCC_SHA256=e0dc77297625631ac8e50fa92fffefe899a4eb702592da5c32ef04e2293aca3a
BINUTILS=2.44
BINUTILS_SHA256=ce2017e059d63e67ddb9240e9d4ec49c2893605035cd60e92ad53177f4377237
GMP=6.3.0
GMP_SHA256=a3c2b80201b89e68616f4ad30bc66aee4927c3ce50e33929ca819d5c43538898
MPFR=4.2.1
MPFR_SHA256=277807353a6726978996945af13e52829e3abd7a9a5b7fb2793894e18f1fcbb2
MPC=1.3.1
MPC_SHA256=ab642492f5cf882b74aa0cb730cd410a81edcdbec895183ce930e706c1c759b8
MAKE=4.4.1
MAKE_SHA256=dd16fb1d67bfab79a72f5e8390735c49e3e8e70b4945a15ab1f81ddb78658fb3
TARGET=x86_64-linux-musl
MOUNT=/opt/gcc # where the GCCDATA disk is mounted on Burrow
MUSL_LIBS="crt1.o crti.o crtn.o rcrt1.o Scrt1.o libc.a libc.so libcrypt.a libdl.a libm.a libpthread.a libresolv.a librt.a libutil.a libxnet.a"

PCROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$PCROSS/bin/$TARGET-gcc" ] || { echo "gcc: no musl cross toolchain (make ports first)"; exit 1; }

fetch() { # path-under-gnu file sha256
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$CACHE/dl"
    echo "gcc: downloading https://ftp.gnu.org/gnu/$1"
    curl -fsSL -o "$CACHE/dl/$2.part" "https://ftp.gnu.org/gnu/$1"
    mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "gcc: $2 does not match the pinned sha256"; exit 1; }
}
unpack() { # file dir-it-makes
  [ -d "$CACHE/src/$2" ] && return
  mkdir -p "$CACHE/src"
  tar -xf "$CACHE/dl/$1" -C "$CACHE/src" --no-same-owner
}
fail() { echo "gcc: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }
step() { # name log command...: run once, marked by a stamp
  local name="$1" log="$2"; shift 2
  [ -f "$CACHE/stamp/$name" ] && return
  echo "gcc: $name (log: $log)"
  ( "$@" ) > "$log" 2>&1 || fail "$name" "$log"
  touch "$CACHE/stamp/$name"
}

fetch "gcc/gcc-$GCC/gcc-$GCC.tar.xz" "gcc-$GCC.tar.xz" "$GCC_SHA256"
fetch "binutils/binutils-$BINUTILS.tar.xz" "binutils-$BINUTILS.tar.xz" "$BINUTILS_SHA256"
fetch "gmp/gmp-$GMP.tar.xz" "gmp-$GMP.tar.xz" "$GMP_SHA256"
fetch "mpfr/mpfr-$MPFR.tar.xz" "mpfr-$MPFR.tar.xz" "$MPFR_SHA256"
fetch "mpc/mpc-$MPC.tar.gz" "mpc-$MPC.tar.gz" "$MPC_SHA256"
fetch "make/make-$MAKE.tar.gz" "make-$MAKE.tar.gz" "$MAKE_SHA256"
for p in "gcc-$GCC.tar.xz gcc-$GCC" "binutils-$BINUTILS.tar.xz binutils-$BINUTILS" "gmp-$GMP.tar.xz gmp-$GMP" \
         "mpfr-$MPFR.tar.xz mpfr-$MPFR" "mpc-$MPC.tar.gz mpc-$MPC" "make-$MAKE.tar.gz make-$MAKE"; do
  unpack $p
done
SRC="$CACHE/src"
for d in "gmp $GMP" "mpfr $MPFR" "mpc $MPC"; do # GCC builds them in its tree
  set -- $d
  [ -e "$SRC/gcc-$GCC/$1" ] || ln -s "../$1-$2" "$SRC/gcc-$GCC/$1"
done
mkdir -p "$CACHE/build" "$CACHE/stamp"
B="$CACHE/build"
SYSROOT="$B/sysroot"   # musl's headers and libraries, as on Burrow
CROSS="$B/cross"       # the cross binutils and GCC 14, for the host
STAGE="$B/stage"       # the native toolchain, installed with DESTDIR
export MAKEINFO=true   # no manuals

# musl, from the ports' toolchain (the C library every port already uses).
if [ ! -f "$CACHE/stamp/sysroot" ]; then
  rm -rf "$SYSROOT" && mkdir -p "$SYSROOT/usr/lib"
  cp -R "$PCROSS/$TARGET/include" "$SYSROOT/usr/include"
  rm -rf "$SYSROOT/usr/include/c++" # GCC 11's; GCC 14 installs its own
  for f in $MUSL_LIBS; do cp "$PCROSS/$TARGET/lib/$f" "$SYSROOT/usr/lib/"; done
  touch "$CACHE/stamp/sysroot"
fi

COMMON_GCC=(--target=$TARGET --enable-languages=c,c++ --disable-multilib --disable-nls --disable-bootstrap
  --disable-libsanitizer --disable-libgomp --disable-libitm --disable-libvtv --disable-libssp --disable-lto
  --disable-plugin --enable-threads=posix --enable-tls --enable-libstdcxx-time --with-native-system-header-dir=/usr/include)
COMMON_BIN=(--target=$TARGET --disable-nls --disable-werror --disable-gdb --disable-gdbserver --disable-sim
  --disable-gprofng --disable-plugins --enable-deterministic-archives --disable-shared)

# Step 1: the cross binutils and GCC 14 (host programs for the build machine).
cross_binutils() {
  rm -rf "$B/cross-binutils" && mkdir -p "$B/cross-binutils" && cd "$B/cross-binutils"
  "$SRC/binutils-$BINUTILS/configure" --prefix="$CROSS" --with-sysroot="$SYSROOT" "${COMMON_BIN[@]}"
  make -j"$JOBS" && make install
}
cross_gcc() {
  rm -rf "$B/cross-gcc" && mkdir -p "$B/cross-gcc" && cd "$B/cross-gcc"
  PATH="$CROSS/bin:$PATH" "$SRC/gcc-$GCC/configure" --prefix="$CROSS" --with-sysroot="$SYSROOT" "${COMMON_GCC[@]}"
  PATH="$CROSS/bin:$PATH" make -j"$JOBS" && PATH="$CROSS/bin:$PATH" make install
}
step cross-binutils "$B/cross-binutils.log" cross_binutils
step cross-gcc "$B/cross-gcc.log" cross_gcc
export PATH="$CROSS/bin:$PATH"
NATIVE=(--build="$("$SRC/gcc-$GCC/config.guess")" --host=$TARGET --prefix=$MOUNT --with-sysroot=$MOUNT/sysroot)
# -static in CC and CXX, not LDFLAGS: libtool drops a plain -static from
# programs, and binutils configures its subdirectories at make time.
STATIC=(CC="$TARGET-gcc -static" CXX="$TARGET-g++ -static" AR="$TARGET-ar" RANLIB="$TARGET-ranlib")

# Step 2: the native toolchain, static, built by the cross one.
native_binutils() {
  rm -rf "$B/native-binutils" && mkdir -p "$B/native-binutils" && cd "$B/native-binutils"
  "$SRC/binutils-$BINUTILS/configure" "${NATIVE[@]}" "${COMMON_BIN[@]}" "${STATIC[@]}"
  # libtool drops -static even from CC: every directory configured first,
  # then the programs linked with libtool's own -all-static.
  make -j"$JOBS" configure-host && make -j"$JOBS" LDFLAGS=-all-static && make install DESTDIR="$STAGE"
}
native_gcc() {
  rm -rf "$B/native-gcc" && mkdir -p "$B/native-gcc" && cd "$B/native-gcc"
  "$SRC/gcc-$GCC/configure" "${NATIVE[@]}" "${COMMON_GCC[@]}" --with-build-sysroot="$SYSROOT" "${STATIC[@]}" \
    CC_FOR_TARGET="$TARGET-gcc" CXX_FOR_TARGET="$TARGET-g++" AR_FOR_TARGET="$TARGET-ar" \
    AS_FOR_TARGET="$TARGET-as" LD_FOR_TARGET="$TARGET-ld" NM_FOR_TARGET="$TARGET-nm" \
    RANLIB_FOR_TARGET="$TARGET-ranlib" STRIP_FOR_TARGET="$TARGET-strip"
  make -j"$JOBS" && make install DESTDIR="$STAGE"
}
native_make() {
  rm -rf "$B/native-make" && mkdir -p "$B/native-make" && cd "$B/native-make"
  "$SRC/make-$MAKE/configure" --host=$TARGET --prefix=$MOUNT --disable-nls --without-guile "${STATIC[@]}"
  make -j"$JOBS" && make install DESTDIR="$STAGE"
}
step native-binutils "$B/native-binutils.log" native_binutils
step native-gcc "$B/native-gcc.log" native_gcc
step native-make "$B/native-make.log" native_make

# The disk's tree: the stage, musl, stripped programs, gcc.env.
OUT="$CACHE/root"
rm -rf "$CACHE/root" && mkdir -p "$OUT"
cp -a "$STAGE$MOUNT/." "$OUT/"
mkdir -p "$OUT/sysroot"
cp -a "$SYSROOT/usr" "$OUT/sysroot/"
cp -R "$ROOT/user/include/burrow" "$OUT/sysroot/usr/include/" # W58-S05: <burrow/pledge.h>, <burrow/jail.h>, as the manual says
rm -rf "$OUT/share/info" "$OUT/share/man" "$OUT/share/locale"
find "$OUT" -name '*.la' -delete
find "$OUT/bin" "$OUT/libexec" "$OUT/$TARGET/bin" -type f -perm -u+x | while read -r f; do
  if [ "$(head -c4 "$f")" = $'\x7fELF' ]; then "$TARGET-strip" "$f" 2>/dev/null || true; fi
done
cp "$ROOT/user/gcc/gcc.env" "$OUT/gcc.env"
for p in gcc g++ cc1 as ld make; do
  f="$(find "$OUT" -name "$p" -type f | head -1)"
  [ -n "$f" ] && file "$f" | grep -q 'statically linked' || { echo "gcc: $p is missing or not static"; exit 1; }
done
[ -L "$LINK" ] && rm -f "$LINK"
ln -s "$OUT" "$LINK"
echo "gcc: $LINK -> $OUT: gcc $GCC, binutils $BINUTILS, make $MAKE ($(du -sm "$OUT" | cut -f1) MiB)"
