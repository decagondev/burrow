#!/usr/bin/env bash
# node.sh - Node.js for Burrow (W31-S01): Node 24 LTS (V8, libuv, OpenSSL,
# ICU and npm all in its source tarball) built static for musl on the host
# with W30's cross GCC 14 (make gcc first), --fully-static, prefix /opt/node:
# the NODEDATA disk (ext2: npm's tree has links and modes, scripts/mkext2.py).
# Host and target are both x86-64, so the build's own tools (mksnapshot,
# torque) are static musl programs too and run on the host. The tarball is
# downloaded once into $NODE_CACHE/dl and checked against the pinned sha256
# (nodejs.org's SHASUMS256.txt for the release, fetched over HTTPS).
# Never writes outside $NODE_CACHE and <out>.
# Docs: docs/04-plan/waves/WAVE-31-node.md (S01).
#
# Usage: scripts/node.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: node.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${NODE_CACHE:-$HOME/.cache/burrow-node}"
GCC_CACHE="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
NODE=24.22.3
NODE_SHA256=48ca3aa8a9b02133356922ef4fc80200e00598c80a4ef446f7c39a459222593d
MOUNT=/opt/node
X="$GCC_CACHE/build/cross/bin/x86_64-linux-musl"
SRC="$CACHE/src/node-v$NODE"
B="$CACHE/build"
fail() { echo "node: $1 failed; the end of $2:"; tail -40 "$2"; exit 1; }
[ -x "$X-g++" ] || { echo "node: no $X-g++ (make gcc builds W30's cross toolchain)"; exit 1; }
mkdir -p "$CACHE/dl" "$CACHE/src" "$B/bin" "$CACHE/stamp"

tarball="$CACHE/dl/node-v$NODE.tar.xz"
if [ ! -f "$tarball" ]; then
  curl -fsSL -o "$tarball.part" "https://nodejs.org/dist/v$NODE/node-v$NODE.tar.xz"
  mv "$tarball.part" "$tarball"
fi
echo "$NODE_SHA256  $tarball" | sha256sum -c --quiet - || { echo "node: $tarball does not match the pinned sha256"; exit 1; }
[ -f "$SRC/configure" ] || tar -C "$CACHE/src" -xJf "$tarball"

# Every link static, the build's tools too (they run on the host): wrappers
# that add -static, so gyp's own link lines need no patching.
for t in gcc:cc g++:c++; do
  printf '#!/bin/sh\nexec %s-%s -static "$@"\n' "$X" "${t%%:*}" > "$B/bin/${t#*:}"
  chmod +x "$B/bin/${t#*:}"
done

# --no-cross-compiling: host and target are one machine. No --ninja: V8's
# v8_inspector_headers lists both toolsets whatever configure says, and
# gyp's ninja generator then writes its stamp twice ("multiple rules
# generate"); gyp's make generator builds it once.
stamp="$CACHE/stamp/node-$NODE"
if [ ! -f "$stamp" ]; then
  log="$B/node-build.log"
  (cd "$SRC" &&
    CC="$B/bin/cc" CXX="$B/bin/c++" CC_host="$B/bin/cc" CXX_host="$B/bin/c++" \
    AR="$X-ar" RANLIB="$X-ranlib" AR_host="$X-ar" RANLIB_host="$X-ranlib" \
    ./configure --prefix="$MOUNT" --fully-static --without-inspector --no-cross-compiling > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1) || fail "the build" "$log"
  touch "$stamp"
fi

# Installed into a stage, then the prefix's contents become <out>.
stage="$B/stage"
rm -rf "$stage"
(cd "$SRC" && python3 tools/install.py install --dest-dir "$stage" --prefix "$MOUNT" > "$B/install.log" 2>&1) \
  || fail "make install" "$B/install.log"
find "$OUT" -mindepth 1 -delete
cp -a "$stage$MOUNT"/. "$OUT"/
"$X-strip" "$OUT/bin/node"
file "$OUT/bin/node" | grep -q 'statically linked' || { echo "node: bin/node is not static"; exit 1; }
echo "node: Node $NODE in $OUT ($(du -sm "$OUT" | cut -f1) MiB)"
