#!/usr/bin/env bash
# go-toolchain.sh - the Go toolchain for Burrow (W43-S01): the official
# go1.27.3 release for linux/amd64, the same release go.mod's toolchain line
# makes the host build the kernel with, unpacked into <out>: the GODATA disk
# (ext2, scripts/mkext2.py) mounted at /opt/go, which is GOROOT (the go
# command finds it from its own path). Every program in the release is a
# static Go binary, so nothing is built; the script checks that. The
# release's own $GOROOT/go.env (the proxy, the checksum database,
# GOTOOLCHAIN=auto) is replaced by user/go-env/go.env, which the go command
# reads as its defaults and the kernel adds to every program's environment
# when the disk mounts (kernel/cmd/kernel/disks.go). The tarball is
# downloaded once into $GO_CACHE/dl and checked against the pinned sha256
# (go.dev's download list for the release, fetched over HTTPS).
# Never writes outside $GO_CACHE and <out>.
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S01).
#
# Usage: scripts/go-toolchain.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: go-toolchain.sh <out-dir>}" && cd "$1" && pwd)"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${GO_CACHE:-$HOME/.cache/burrow-go}"
GO=1.27.3
GO_SHA256=65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40
mkdir -p "$CACHE/dl" "$CACHE/src"

tarball="$CACHE/dl/go$GO.linux-amd64.tar.gz"
if [ ! -f "$tarball" ]; then
  curl -fsSL -o "$tarball.part" "https://go.dev/dl/go$GO.linux-amd64.tar.gz"
  mv "$tarball.part" "$tarball"
fi
echo "$GO_SHA256  $tarball" | sha256sum -c --quiet - || { echo "go-toolchain: $tarball does not match the pinned sha256"; exit 1; }

src="$CACHE/src/go$GO"
if [ ! -x "$src/bin/go" ]; then
  rm -rf "$src.part"
  mkdir -p "$src.part"
  tar -C "$src.part" --strip-components=1 -xzf "$tarball"
  mv "$src.part" "$src"
fi

find "$OUT" -mindepth 1 -delete
cp -a "$src"/. "$OUT"/
cp "$HERE/user/go-env/go.env" "$OUT/go.env"

# Every ELF in the release must be static: Burrow's roots have musl's
# loader, not glibc's.
dyn=$(find "$OUT/bin" "$OUT/pkg/tool" -type f -exec file {} + | grep ELF | grep -v 'statically linked' || true)
[ -z "$dyn" ] || { echo "go-toolchain: dynamic programs in the release:"; echo "$dyn"; exit 1; }
v=$("$OUT/bin/go" version)
[ "$v" = "go version go$GO linux/amd64" ] || { echo "go-toolchain: $OUT/bin/go says '$v'"; exit 1; }
echo "go-toolchain: go$GO in $OUT ($(du -sm "$OUT" | cut -f1) MiB)"
