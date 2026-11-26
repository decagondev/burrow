#!/usr/bin/env bash
# fzf.sh - fetch, verify and build fzf for Burrow (W34-S06): fzf 0.67 is Go,
# built by the host's Go as a static GOOS=linux program (CGO_ENABLED=0, as
# user/go's programs), so it needs no C toolchain. Its tarball is pinned by
# sha256; its modules are fetched by the Go toolchain and checked against
# fzf's own go.sum. Adds bin/fzf to the DEVDATA tree (<out>, mounted at
# /opt/dev). Run after scripts/git.sh, which empties <out>/bin. Never
# installs anything outside <out> and the cache (and Go's module cache).
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S06), PORTING.md.
#
# Usage: scripts/fzf.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: fzf.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
GO="${GO:-go}"
FZF=0.67.0
FZF_SHA256=da72936dd23045346769dbf233a7a1fa6b4cfe4f0e856b279821598ce8f692af

command -v "$GO" > /dev/null || { echo "fzf: no Go toolchain on the host"; exit 1; }
if [ ! -f "$CACHE/dl/fzf-$FZF.tar.gz" ]; then
  mkdir -p "$CACHE/dl"
  echo "fzf: downloading fzf $FZF"
  curl -fsSL -o "$CACHE/dl/fzf-$FZF.tar.gz.part" "https://github.com/junegunn/fzf/archive/refs/tags/v$FZF.tar.gz"
  mv "$CACHE/dl/fzf-$FZF.tar.gz.part" "$CACHE/dl/fzf-$FZF.tar.gz"
fi
echo "$FZF_SHA256  $CACHE/dl/fzf-$FZF.tar.gz" | sha256sum -c --quiet - || { echo "fzf: the tarball does not match the pinned sha256"; exit 1; }
[ -d "$CACHE/src/fzf-$FZF" ] || { mkdir -p "$CACHE/src" && tar -xzf "$CACHE/dl/fzf-$FZF.tar.gz" -C "$CACHE/src" --no-same-owner; }
mkdir -p "$OUT/bin" "$CACHE/build"
log="$CACHE/build/fzf.log"
(cd "$CACHE/src/fzf-$FZF" && GOFLAGS=-mod=readonly CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  "$GO" build -trimpath -ldflags="-s -w -X main.version=$FZF -X main.revision=burrow" -o "$OUT/bin/fzf" . > "$log" 2>&1) ||
  { echo "fzf: build failed; the end of $log:"; tail -30 "$log"; exit 1; }
echo "fzf: fzf $FZF (Go, static) -> $OUT/bin/fzf"
