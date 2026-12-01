#!/usr/bin/env bash
# oci-tests.sh - the runtime spec's validation programs (W41-S05, make
# oci-tests): opencontainers/runtime-tools at a pinned commit (its
# dependencies vendored in the tarball), each validation/<name>/<name>.go
# and runtimetest built static by the host's Go into <out>, with the
# rootfs tarball they unpack into each bundle, its static glibc busybox
# (2018) swapped for Burrow's own static musl one: glibc's start-up refuses
# Burrow's release, 0.41, as "kernel too old". make oci-smoke runs them on
# Burrow against burrow-oci. Never fetches anything but the pinned tarball.
# Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).
#
# Usage: scripts/oci-tests.sh <out-dir> <busybox>
set -euo pipefail
OUT=$(realpath -m "$1") BUSYBOX=$(realpath "$2")
COMMIT=bd3b0bd00f44e15f0f1ff4130c61dbea1b1c56cc
SHA=c2d64dc3af0c1e180de44b177ceacedb2eb015093dac6ecfd65fdd0fbd4aa77d
CACHE="$HOME/.cache/burrow-pod/src"
TAR="$CACHE/runtime-tools-${COMMIT:0:7}.tar.gz"
mkdir -p "$CACHE" "$OUT"
if [ ! -f "$TAR" ]; then
	curl -sSL -o "$TAR.part" "https://github.com/opencontainers/runtime-tools/archive/$COMMIT.tar.gz"
	mv "$TAR.part" "$TAR"
fi
echo "$SHA  $TAR" | sha256sum -c --quiet
SRC=$(mktemp -d)
trap 'rm -rf "$SRC"' EXIT
tar xzf "$TAR" -C "$SRC" --strip-components=1
cd "$SRC"
export CGO_ENABLED=0 GOFLAGS=-mod=vendor GOTOOLCHAIN=local
go build -trimpath -ldflags=-s -o "$OUT/runtimetest" ./cmd/runtimetest
n=0
for f in validation/*/*.go; do
	name=$(basename "$f" .go)
	case "$f" in validation/util/*) continue ;; esac
	go build -trimpath -ldflags=-s -o "$OUT/$name.t" "./$f"
	n=$((n + 1))
done
mkdir rootfs
tar xzf rootfs-amd64.tar.gz -C rootfs
cp "$BUSYBOX" rootfs/bin/busybox
tar czf "$OUT/rootfs-amd64.tar.gz" --owner=0 --group=0 --numeric-owner --sort=name -C rootfs .
echo "oci-tests: runtimetest and $n validation programs in $OUT"
