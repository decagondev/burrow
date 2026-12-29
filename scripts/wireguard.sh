#!/usr/bin/env bash
# wireguard.sh - fetch, verify and build WireGuard for the NETDATA disk
# (W56-S05): wireguard-go, the tunnel itself as a program (static, by the
# host's Go; its modules checked against its own go.sum), `wg` from
# wireguard-tools (static for musl, make ports first) and Burrow's own
# wg-quick (user/net/wg-quick), which takes the usual files without bash or
# routing rules. The tarballs are pinned by sha256. scripts/net-ports.sh
# runs it last. Writes only <out>/bin and the cache.
# Docs: docs/06-guides/NETWORKING.md, docs/04-plan/waves/WAVE-56-everyday-pieces.md.
#
# Usage: scripts/wireguard.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: wireguard.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${NET_CACHE:-$HOME/.cache/burrow-net}"
CROSS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}/cross/x86_64-linux-musl-cross/bin/x86_64-linux-musl"
GO="${GO:-go}"
WGGO=0.0.20250522
WGGO_SHA256=c7eeffb13e5eb43b93e54a21d78dd71414771af9e07112da5275690493695c9c
TOOLS=1.0.20260223
TOOLS_SHA256=af459827b80bfd31b83b08077f4b5843acb7d18ad9a33a2ef532d3090f291fbf

command -v "$GO" >/dev/null || { echo "wireguard: no Go toolchain on the host"; exit 1; }
[ -x "$CROSS-gcc" ] || { echo "wireguard: no musl cross toolchain (make ports first)"; exit 1; }
fetch() { # name version sha256: a download is kept only once it matches
  local f="$1-$2.tar.xz"
  if ! echo "$3  $CACHE/dl/$f" | sha256sum -c --status - 2>/dev/null; then
    mkdir -p "$CACHE/dl"
    echo "wireguard: downloading $f"
    curl -fsSL --retry 5 --retry-all-errors -o "$CACHE/dl/$f.part" "https://git.zx2c4.com/$1/snapshot/$f"
    echo "$3  $CACHE/dl/$f.part" | sha256sum -c --quiet - || { echo "wireguard: $f does not match the pinned sha256"; exit 1; }
    mv "$CACHE/dl/$f.part" "$CACHE/dl/$f"
  fi
  [ -d "$CACHE/src/$1-$2" ] || { mkdir -p "$CACHE/src"; tar -xf "$CACHE/dl/$f" -C "$CACHE/src" --no-same-owner; }
}
fetch wireguard-go "$WGGO" "$WGGO_SHA256"
fetch wireguard-tools "$TOOLS" "$TOOLS_SHA256"
mkdir -p "$OUT/bin" "$CACHE/build"
log="$CACHE/build/wireguard.log"
fail() { echo "wireguard: $1 failed; the end of $log:"; tail -30 "$log"; exit 1; }
(cd "$CACHE/src/wireguard-go-$WGGO" && GOFLAGS=-mod=readonly CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  "$GO" build -trimpath -ldflags="-s -w" -o "$OUT/bin/wireguard-go" . > "$log" 2>&1) || fail wireguard-go
make -C "$CACHE/src/wireguard-tools-$TOOLS/src" wg CC="$CROSS-gcc" LDFLAGS=-static PLATFORM=linux > "$log" 2>&1 || fail wg
"$CROSS-strip" -o "$OUT/bin/wg" "$CACHE/src/wireguard-tools-$TOOLS/src/wg"
cp "$ROOT/user/net/wg-quick" "$OUT/bin/wg-quick"
echo "wireguard: wireguard-go $WGGO, wg $TOOLS and wg-quick -> $OUT/bin"
