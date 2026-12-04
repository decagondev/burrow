#!/bin/sh
# kernel-build.sh - Burrow's own Go built by the go on PATH (W43-S04, make
# self-build-smoke): the kernel, then every main package under user/go,
# each with a cold build cache and no network, printing one
# `go: built <name> <sha256>` line per program. Run on the host with
# build/go-root's go and on Burrow with GODATA's; tests/go/compare.py wants
# Burrow's lines to be the host's, so the bytes must be the same. Flags
# come from scripts/kernel-build-flags.sh, which the Makefile uses too.
# Must never fetch anything: the modules are vendored.
#
# Usage: sh kernel-build.sh <src> <work>
#   <src>  holds kernel/, user/go/, scripts/kernel-build-flags.sh and
#          kernel-version.txt (`<release> <version>`, as build/ has it)
#   <work> a directory to make; the programs land in <work>/out
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S04).
set -eu
SRC=$1 W=$2
mkdir -p "$W/out"
export GOCACHE="$W/cache" GOTOOLCHAIN=local GOPROXY=off GOENV=off GOMODCACHE="$W/modcache"
. "$SRC/scripts/kernel-build-flags.sh"
echo "go: $(go version | cut -d' ' -f3-)"

release=$(cut -d' ' -f1 "$SRC/kernel-version.txt")
version=$(cut -d' ' -f2- "$SRC/kernel-version.txt")
kb_kernel "$SRC/kernel" "$W/out/kernel.elf" "$release" "$version"
echo "go: built kernel.elf $(sha256sum "$W/out/kernel.elf" | cut -d' ' -f1)"

pkgs=$(cd "$SRC/user/go" && kb_env go list -f '{{if eq .Name "main"}}{{.ImportPath}}{{end}}' ./...)
for p in $pkgs; do
  n=${p##*/}
  kb_user "$SRC/user/go" "$p" "$W/out/$n"
  echo "go: built $n $(sha256sum "$W/out/$n" | cut -d' ' -f1)"
done
echo "go: kernel-build done"
