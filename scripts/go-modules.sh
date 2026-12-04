#!/usr/bin/env bash
# go-modules.sh - the module proxy tree for Burrow's Go tests (W43-S03,
# make go-modules): the modules tests/go/mod requires, downloaded once from
# proxy.golang.org by the toolchain make go-toolchain unpacked, checked
# against tests/go/mod/go.sum (the pin: the go command refuses a zip or a
# go.mod whose hash differs) and the checksum database, and copied out of
# the module cache's download directory, which already has the layout a
# GOPROXY serves ($module/@v/list, .info, .mod, .zip). tests/smoke/go-proxy.py
# serves <out> to Burrow; the host's run of tests/go/list.sh reads it as
# file://<out>. Never writes outside <out> and a temporary directory.
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S03).
#
# Usage: scripts/go-modules.sh <go-root> <out-dir>
set -euo pipefail
GOROOT_DIR="$(cd "${1:?usage: go-modules.sh <go-root> <out-dir>}" && pwd)"
OUT="${2:?usage: go-modules.sh <go-root> <out-dir>}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
t="$(mktemp -d)"
trap 'chmod -R u+w "$t"; rm -rf "$t"' EXIT

cp -R "$HERE/tests/go/mod" "$t/mod"
cd "$t/mod"
GOMODCACHE="$t/m" GOCACHE="$t/c" GOENV=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly \
  GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org "$GOROOT_DIR/bin/go" mod download
GOMODCACHE="$t/m" GOENV=off GOTOOLCHAIN=local GOPROXY=off "$GOROOT_DIR/bin/go" mod verify

rm -rf "$OUT.part" && mkdir -p "$OUT.part"
cp -R "$t/m/cache/download"/. "$OUT.part"/
find "$OUT.part" \( -name '*.lock' -o -name '*.ziphash' -o -name '*.partial' \) -delete
rm -rf "$OUT.part/sumdb" "$OUT"
mv "$OUT.part" "$OUT"
echo "go-modules: $(find "$OUT" -name '*.zip' | wc -l) modules in $OUT"
