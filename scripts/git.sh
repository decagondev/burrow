#!/usr/bin/env bash
# git.sh - fetch, verify and build git for Burrow (W34-S01): git static for
# musl with the ports' cross toolchain (make ports), HTTP and HTTPS through
# the net ports' libcurl over mbedTLS (make net-ports builds them), zlib
# beside it; no Perl, Python, Tcl, gettext or expat (so no git send-email,
# gitk, git gui or dumb-HTTP push; smart HTTP pushes), and no Rust (still
# optional in git 2.x; Git 3.0 makes it required, and a cross-built cargo
# target for musl would come then). Downloads go once into
# $DEV_CACHE (default ~/.cache/burrow-dev) and are refused unless their
# sha256 matches the pin (kernel.org's sha256sums for git, zlib.net's as
# python.sh pins it). The result is the tree of the DEVDATA disk, mounted at
# /opt/dev: <out>/bin/git, <out>/libexec/git-core (the dashed programs git
# runs: git-remote-https, git-upload-pack, ...; links to git where they are
# git), <out>/share/git-core/templates, <out>/etc/ssl/certs (curl.se's CA
# bundle, so HTTPS needs no NETDATA disk), <out>/dev.env. It never installs
# anything outside <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md, docs/06-guides/PORTING.md.
#
# Usage: scripts/git.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: git.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
NET="${NET_CACHE:-$HOME/.cache/burrow-net}"
PYCACHE="${PYTHON_CACHE:-$HOME/.cache/burrow-python}"
JOBS="${JOBS:-$(nproc)}"
GIT=2.56.1
GIT_SHA256=f0b0bf89264b9bd2e1c640363e7529643989da76281600473c50745cd34a607f
ZLIB=1.3.1
ZLIB_SHA256=9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23
CACERT=2024-12-31
CACERT_SHA256=a3f328c21e39ddd1f2be1cea43ac0dec819eaa20a90425d7da901a11531b3aa5
CURL=8.11.1
MOUNT=/opt/dev # where the DEVDATA disk is mounted on Burrow

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "git: no musl cross toolchain (make ports first)"; exit 1; }
[ -f "$NET/build/curl/lib/.libs/libcurl.a" ] || { echo "git: no libcurl (make net-ports first)"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
AR="$CROSS/bin/x86_64-linux-musl-ar"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"

fetch() { # url file sha256 [another cache's copy]
  if [ ! -f "$CACHE/dl/$2" ]; then
    mkdir -p "$CACHE/dl"
    if [ -n "${4:-}" ] && [ -f "$4" ]; then
      cp "$4" "$CACHE/dl/$2"
    else
      echo "git: downloading $1"
      curl -fsSL -o "$CACHE/dl/$2.part" "$1"
      mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"
    fi
  fi
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "git: $2 does not match the pinned sha256"; exit 1; }
}
unpack() { # file dir-it-makes
  [ -d "$CACHE/src/$2" ] && return
  mkdir -p "$CACHE/src"
  tar -xf "$CACHE/dl/$1" -C "$CACHE/src" --no-same-owner
}
fail() { echo "git: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }

fetch "https://mirrors.edge.kernel.org/pub/software/scm/git/git-$GIT.tar.xz" "git-$GIT.tar.xz" "$GIT_SHA256"
fetch "https://zlib.net/fossils/zlib-$ZLIB.tar.gz" "zlib-$ZLIB.tar.gz" "$ZLIB_SHA256" "$PYCACHE/dl/zlib-$ZLIB.tar.gz"
fetch "https://curl.se/ca/cacert-$CACERT.pem" "cacert-$CACERT.pem" "$CACERT_SHA256" "$NET/dl/cacert-$CACERT.pem"
unpack "git-$GIT.tar.xz" "git-$GIT"
unpack "zlib-$ZLIB.tar.gz" "zlib-$ZLIB"
mkdir -p "$CACHE/build" "$CACHE/stamp"
SYS="$CACHE/build/sys"

# zlib: its own configure, static, into SYS.
if [ ! -f "$CACHE/stamp/zlib-$ZLIB" ]; then
  log="$CACHE/build/zlib.log"
  rm -rf "$CACHE/build/zlib" && cp -R "$CACHE/src/zlib-$ZLIB" "$CACHE/build/zlib"
  (cd "$CACHE/build/zlib" && CC="$CC" AR="$AR" CFLAGS="-O2" ./configure --static --prefix="$SYS" > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install >> "$log" 2>&1) || fail zlib "$log"
  touch "$CACHE/stamp/zlib-$ZLIB"
fi

# git: its own Makefile with a config.mak; libcurl and mbedTLS from the net
# ports' build, linked by name since there is no curl-config for the target.
if [ ! -f "$CACHE/stamp/git-$GIT" ] || [ "$0" -nt "$CACHE/stamp/git-$GIT" ]; then
  log="$CACHE/build/git.log"
  B="$CACHE/build/git"
  rm -rf "$B" "$CACHE/build/destdir" && cp -R "$CACHE/src/git-$GIT" "$B"
  # git's Makefile takes curl from CURLDIR's include and lib (its other
  # branch clears CURL_CFLAGS), so SYS gets curl's headers and libraries.
  mkdir -p "$SYS/include" "$SYS/lib"
  cp -R "$NET/src/curl-$CURL/include/curl" "$SYS/include/"
  cp "$NET/build/curl/lib/.libs/libcurl.a" "$NET/build/prefix/lib"/libmbed*.a "$SYS/lib/"
  cat > "$B/config.mak" <<EOF
CC = $CC
AR = $AR
prefix = $MOUNT
CFLAGS = -O2
LDFLAGS = -static
NO_PERL = YesPlease
NO_PYTHON = YesPlease
NO_TCLTK = YesPlease
NO_GETTEXT = YesPlease
NO_EXPAT = YesPlease
NO_OPENSSL = YesPlease
NO_RUST = YesPlease
NO_REGEX = NeedsStartEnd
NO_INSTALL_HARDLINKS = YesPlease
INSTALL_SYMLINKS = YesPlease
SKIP_DASHED_BUILT_INS = YesPlease
ZLIB_PATH = $SYS
CURLDIR = $SYS
CURL_LDFLAGS = -lcurl -lmbedtls -lmbedx509 -lmbedcrypto
EOF
  make -C "$B" -j"$JOBS" all > "$log" 2>&1 || fail "git" "$log"
  make -C "$B" install DESTDIR="$CACHE/build/destdir" >> "$log" 2>&1 || fail "git install" "$log"
  touch "$CACHE/stamp/git-$GIT"
fi
rm -rf "$OUT/bin" "$OUT/libexec" "$OUT/share"
cp -a "$CACHE/build/destdir$MOUNT/." "$OUT/"
find "$OUT/bin" "$OUT/libexec" -type f -perm -u+x | while read -r f; do
  head -c4 "$f" | grep -q ELF && "$STRIP" "$f"
done
mkdir -p "$OUT/etc/ssl/certs"
cp "$CACHE/dl/cacert-$CACERT.pem" "$OUT/etc/ssl/certs/ca-certificates.crt"
cp "$ROOT/user/dev/dev.env" "$OUT/dev.env"
echo "git: git $GIT (static, HTTPS over mbedTLS) -> $OUT/bin/git, $(ls "$OUT/libexec/git-core" | wc -l) programs in libexec/git-core"
