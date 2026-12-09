#!/usr/bin/env bash
# gnu.sh - fetch, verify and build GNU's userland for Burrow (W46-S03):
# coreutils, findutils, grep (with PCRE2 for -P), sed, gawk, diffutils, tar,
# gzip and patch, static for musl with the ports' cross toolchain (make
# ports), into the DEVDATA tree (<out>, mounted at /opt/dev, whose bin/ is
# first in a login's PATH: GNU's tools ahead of busybox, which stays /bin/sh
# and the initrd's tools). Every program is a static file of its own (the
# disk maker keeps no symbolic links). No NLS, no SELinux, no ACL library:
# Burrow has none of them. PCRE2 is built without its JIT, which wants a
# writable and executable mapping (W^X, W38-S05). The downloads go once into
# $DEV_CACHE (default ~/.cache/burrow-dev) and are refused unless their
# sha256 matches the pin (each tarball's GNU signature was checked against
# gnu-keyring.gpg, PCRE2's against its release key, when it was pinned).
# Run after scripts/git.sh, which empties <out>/bin. Never installs anything
# outside <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-46-bash-gnu.md (S03), PORTING.md.
#
# Usage: scripts/gnu.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: gnu.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
JOBS="${JOBS:-$(nproc)}"
HOST=x86_64-linux-musl
MOUNT=/opt/dev

# name version sha256 (GNU's tarballs are .tar.xz on ftp.gnu.org)
PKGS="
coreutils 9.12 a480198559733e9b3da999e90543ac6f888a2caa544d8d664c5a1f17e528e210
findutils 4.11.0 bfd19cb06cc71f3352d567e90284d8cdac02ac89774bbeadf0b533b0c11432fd
grep 3.12 2649b27c0e90e632eadcd757be06c6e9a4f48d941de51e7c0f83ff76408a07b9
sed 4.10 b8e72182b2ec96a3574e2998c47b7aaa64cc20ce000d8e9ac313cc07cecf28c7
gawk 5.4.2 b95e4909533b5f988c6b5e5539b3b3ddf76e7d7df02ca2e5b5b7d6f62db78e6a
diffutils 3.12 7c8b7f9fc8609141fdea9cece85249d308624391ff61dedaf528fcb337727dfd
tar 1.35 4d62ff37342ec7aed748535323930c7cf94acf71c3591882b26a7ea50f3edc16
gzip 1.15 9aa0cc780dec156b8282844833b342ab7cb08c25d2cd9a1869cdd0df31deff48
patch 2.8.1 3240c7959c5347c8ed347e3c4201c0337bf4240d5cf09d68889e58eeaba30e17
"
PCRE2_V=10.49
PCRE2_SHA256=53c156e1ba416a20da8e65395daa132da0d80e76910424caca3fcdae7831d384

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "gnu: no musl cross toolchain (make ports first)"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"

fail() { echo "gnu: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }
# fetch <url> <file> <sha256> [<second url>]: once into the cache, checked
# every time (ftp.gnu.org is often slow or down: kernel.org mirrors it).
fetch() {
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$CACHE/dl"
    echo "gnu: downloading $2"
    curl -fsSL --max-time 300 -o "$CACHE/dl/$2.part" "$1" ||
      { [ -n "${4:-}" ] && curl -fsSL --max-time 300 -o "$CACHE/dl/$2.part" "$4"; }
    mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "gnu: $2 does not match the pinned sha256"; exit 1; }
}
unpack() { [ -d "$CACHE/src/$2" ] || { mkdir -p "$CACHE/src" && tar -xf "$CACHE/dl/$1" -C "$CACHE/src" --no-same-owner; }; }

SYS="$CACHE/build/gnu-sys"     # PCRE2's static library and headers
STAGE="$CACHE/build/gnu-stage" # every package installed with DESTDIR
mkdir -p "$CACHE/build" "$CACHE/stamp"

# build <name> <src-dir> <prefix> <configure arguments...>: out of tree,
# installed into DESTDIR=$STAGE (prefix $MOUNT) or straight into SYS.
build() {
  local name=$1 src=$2 prefix=$3
  shift 3
  [ -f "$CACHE/stamp/gnu-$name" ] && [ "$0" -ot "$CACHE/stamp/gnu-$name" ] && return
  local log="$CACHE/build/gnu-$name.log" b="$CACHE/build/gnu-$name" dest=
  [ "$prefix" = "$MOUNT" ] && dest="DESTDIR=$STAGE"
  rm -rf "$b" && mkdir -p "$b"
  echo "gnu: building $name"
  (cd "$b" && CC="$CC" CFLAGS="-O2" LDFLAGS="-static" "$CACHE/src/$src/configure" --host=$HOST \
      --prefix="$prefix" --disable-nls "$@" > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install $dest >> "$log" 2>&1) || fail "$name" "$log"
  touch "$CACHE/stamp/gnu-$name"
}

fetch "https://github.com/PCRE2Project/pcre2/releases/download/pcre2-$PCRE2_V/pcre2-$PCRE2_V.tar.bz2" \
  "pcre2-$PCRE2_V.tar.bz2" "$PCRE2_SHA256"
unpack "pcre2-$PCRE2_V.tar.bz2" "pcre2-$PCRE2_V"
echo "$PKGS" | while read -r name v sum; do
  [ -n "$name" ] || continue
  fetch "https://ftp.gnu.org/gnu/$name/$name-$v.tar.xz" "$name-$v.tar.xz" "$sum" \
    "https://mirrors.kernel.org/gnu/$name/$name-$v.tar.xz"
  unpack "$name-$v.tar.xz" "$name-$v"
done
ver() { echo "$PKGS" | awk -v n="$1" '$1 == n { print $2 }'; }

build pcre2 "pcre2-$PCRE2_V" "$SYS" --disable-shared --enable-static --disable-jit --disable-pcre2grep-jit \
  --disable-pcre2grep-libz --disable-pcre2grep-libbz2 --disable-pcre2test-libreadline
if [ ! -f "$CACHE/stamp/gnu-coreutils" ] || [ "$0" -nt "$CACHE/stamp/gnu-coreutils" ]; then
  rm -rf "$STAGE" # the stage is rebuilt with coreutils, which comes first
fi
# musl's printf has no %b, no C23 %w sizes and writes nothing for %lc of a
# NUL, so gnulib would replace sprintf and printf; its replacement in 9.12
# writes nothing for %ju/%jd on musl (getlimits printed "CHAR_MAX=", seq
# failed with EINVAL), and coreutils uses none of the three: keep musl's
build coreutils "coreutils-$(ver coreutils)" $MOUNT --without-selinux --disable-acl --disable-xattr \
  --without-libgmp --without-openssl --disable-libcap --enable-no-install-program=stdbuf \
  gl_cv_func_printf_directive_b=yes gl_cv_func_printf_directive_lc=yes gl_cv_func_printf_sizes_c23=yes
# configure writes the programs it found into the scripts it installs
# (updatedb's sort, zgrep's grep): the build machine's /usr/bin is not
# Burrow's, so they are named bare and found on PATH
build findutils "findutils-$(ver findutils)" $MOUNT --without-selinux ac_cv_path_SORT=sort
build grep "grep-$(ver grep)" $MOUNT --enable-perl-regexp PCRE_CFLAGS="-I$SYS/include" PCRE_LIBS="-L$SYS/lib -lpcre2-8"
build sed "sed-$(ver sed)" $MOUNT --without-selinux --disable-acl
build gawk "gawk-$(ver gawk)" $MOUNT --disable-extensions --without-readline --without-mpfr --disable-pma
build diffutils "diffutils-$(ver diffutils)" $MOUNT
build tar "tar-$(ver tar)" $MOUNT --without-selinux --without-posix-acls
build gzip "gzip-$(ver gzip)" $MOUNT GREP=grep
build patch "patch-$(ver patch)" $MOUNT

mkdir -p "$OUT/bin"
n=0
rm -f "$STAGE$MOUNT/bin/gawkbug" "$OUT/bin/gawkbug" # gawk's bug-report helper names this machine's compiler
for f in "$STAGE$MOUNT"/bin/*; do
  t="$OUT/bin/$(basename "$f")"
  cp "$f" "$t"
  if file "$t" | grep -q ELF; then
    "$STRIP" "$t"
    file "$t" | grep -Eq 'static(ally|-pie) linked' || { echo "gnu: $t is not static"; exit 1; }
  fi
  n=$((n + 1))
done
for d in libexec share/awk; do
  [ -d "$STAGE$MOUNT/$d" ] || continue
  mkdir -p "$OUT/$d" && cp -R "$STAGE$MOUNT/$d/." "$OUT/$d/"
done
echo "gnu: $n programs from $(echo "$PKGS" | awk 'NF { printf "%s%s %s", s, $1, $2; s = ", " }') and PCRE2 $PCRE2_V (static for musl) -> $OUT/bin"
