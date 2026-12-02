#!/usr/bin/env bash
# shadow.sh - newuidmap and newgidmap from shadow-utils 4.16 for Burrow
# (W41-S08): the set-user-id helpers that write a user namespace's maps
# from /etc/subuid and /etc/subgid, as rootless podman asks. Built static
# with musl-gcc (no PAM, no libbsd, no SELinux, no audit library: Burrow's
# kernel records the calls itself), into <out>/newuidmap and newgidmap;
# scripts/mkroot.py puts them on every ext2 root, set-user-id root. The
# tarball is pinned by sha256 in ~/.cache/burrow-pod (taken from the
# release on 2026-12-02; its signature is the maintainers'). Never installs
# anything outside <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S08).
#
# Usage: scripts/shadow.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: shadow.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${POD_CACHE:-$HOME/.cache/burrow-pod}"
CC="${MUSL_GCC:-musl-gcc}"
JOBS="${JOBS:-$(nproc)}"
NAME=shadow-4.16.0
TAR=$NAME.tar.xz
SHA=b78e3921a95d53282a38e90628880624736bf6235e36eea50c50835f59a3530b
URL=https://github.com/shadow-maint/shadow/releases/download/4.16.0/$TAR

fail() { echo "shadow: $1 failed; see $2"; tail -25 "$2"; exit 1; }
command -v "$CC" > /dev/null || { echo "shadow: no $CC (musl-tools)"; exit 1; }
mkdir -p "$CACHE/dl" "$CACHE/src" "$CACHE/build"
[ -f "$CACHE/dl/$TAR" ] || curl -fsSL -o "$CACHE/dl/$TAR.part" "$URL" && { [ ! -f "$CACHE/dl/$TAR.part" ] || mv "$CACHE/dl/$TAR.part" "$CACHE/dl/$TAR"; }
echo "$SHA  $CACHE/dl/$TAR" | sha256sum -c --quiet - || { echo "shadow: $TAR does not match its pin"; exit 1; }
B="$CACHE/build/$NAME"
if [ ! -x "$B/src/newuidmap" ]; then
  rm -rf "$B" && mkdir -p "$B"
  tar -xJf "$CACHE/dl/$TAR" -C "$CACHE/build"
  cd "$B"
  # musl's crypt() is in libc itself; configure asks for -lcrypt, so an empty one
  mkdir -p "$B/stub" && echo 'int shadow_crypt_stub;' > "$B/stub/c.c" && "$CC" -c -o "$B/stub/c.o" "$B/stub/c.c" && ar rcs "$B/stub/libcrypt.a" "$B/stub/c.o"
  CC="$CC" CFLAGS="-Os" LDFLAGS="-static -L$B/stub" ./configure --host=x86_64-linux-musl --disable-nls --disable-man \
    --without-libpam --without-selinux --without-audit --without-acl --without-attr --without-nscd \
    --without-sssd --without-libbsd --without-tcb --without-btrfs --without-su --without-group-name-max-length \
    --disable-shared --enable-static --with-yescrypt=no --without-libcrack > "$B/configure.log" 2>&1 \
    || fail configure "$B/configure.log"
  make -C lib -j"$JOBS" > "$B/make.log" 2>&1 || fail "make lib" "$B/make.log"
  make -C src -j"$JOBS" LDFLAGS="-all-static -L$B/stub" newuidmap newgidmap >> "$B/make.log" 2>&1 || fail "make newuidmap" "$B/make.log"
fi
install -m 755 "$B/src/newuidmap" "$B/src/newgidmap" "$OUT/"
strip "$OUT/newuidmap" "$OUT/newgidmap"
echo "shadow: newuidmap and newgidmap in $OUT"
