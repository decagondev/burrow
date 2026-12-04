#!/usr/bin/env bash
# census-go-tools.sh - W43-S01: which system calls does the Go toolchain
# make? Runs tests/go/list.sh on the host under strace -f with the release
# in build/go-root (make go-toolchain) first in PATH (go run, build, test,
# a benchmark, vet, a vendored module, go version -m), then builds the
# kernel the way the Makefile does from a `git archive` of kernel/ with a
# cold build cache, also under strace. Checks the list printed every line,
# then compares the names of the toolchain's own calls (every program under
# build/go-root: go, compile, link, asm, vet..., and the programs go run
# and go test build in its temporary directory are not; census-own.py
# leaves the host's shell out; W43-S06: tests/go/cgo/cgo.sh's cgo builds
# with W30's cross GCC are traced too, and the cgo programs they build are
# counted as the toolchain's own, runtime/cgo and musl's pthreads in them)
# with tests/regression/census-go-tools.txt:
#
#   new name   -> FAIL: add it to census-go-tools.txt with its Linux number,
#                 and either implement it in kernel/proc or name the slice
#                 that will (kernel/proc's TestCensusGoTools checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Usage: tests/regression/census-go-tools.sh [build-dir]
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S01).
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
G="$B/go-root"
EXPECT="tests/regression/census-go-tools.txt"
command -v strace >/dev/null || { echo "GO TOOLS CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$G/bin/go" ] || { echo "GO TOOLS CENSUS SKIP (make go-toolchain fetches it)"; exit 0; }
[ -f "$B/kernel-version.txt" ] || { echo "GO TOOLS CENSUS FAIL: no $B/kernel-version.txt (make builds it)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-go-census.XXXXXX)"
trap 'chmod -R u+w "$WORK"; rm -rf "$WORK"' EXIT   # the module cache is read-only
# W43-S03: the list's module half, from the proxy tree make go-modules made.
PROXY_TREE="${GO_PROXY_TREE:-$HOME/.cache/burrow-go/proxy}"
[ -d "$PROXY_TREE/golang.org" ] && export GOTEST_PROXY="file://$PROXY_TREE"

PATH="$G/bin:$PATH" strace -f -qq -o "$B/census-go-tools.strace" sh tests/go/list.sh "$WORK/list" \
  > "$B/census-go-tools.out" 2>&1 || { echo "GO TOOLS CENSUS FAIL: list.sh failed on the host:"; cat "$B/census-go-tools.out"; exit 1; }
cat "$B/census-go-tools.out"
grep -q '^go: list done$' "$B/census-go-tools.out" || { echo "GO TOOLS CENSUS FAIL: the list did not finish"; exit 1; }

# The kernel, cold, as the Makefile builds build/kernel.elf.
mkdir -p "$WORK/src"
git archive HEAD kernel | tar -x -C "$WORK/src"
ver=$(cat "$B/kernel-version.txt")
. scripts/kernel-build-flags.sh   # W43-S04: the Makefile's flags
(export PATH="$G/bin:$PATH" HOME="$WORK/home" GOCACHE="$WORK/cache" GOENV=off GOTOOLCHAIN=local
  GO="strace -f -qq -o $B/census-go-kernel.strace go" kb_kernel "$WORK/src/kernel" "$WORK/kernel.elf" census "$ver") \
  > "$B/census-go-kernel.out" 2>&1 \
  || { echo "GO TOOLS CENSUS FAIL: the kernel did not build:"; tail -20 "$B/census-go-kernel.out"; exit 1; }
echo "go: kernel built, $(du -k "$WORK/kernel.elf" | cut -f1) KiB, cache $(du -sm "$WORK/cache" | cut -f1) MiB"

# W43-S06: cgo, built three ways and run (skipped without make gcc's cross GCC).
CROSS="${GCC_CROSS:-$HOME/.cache/burrow-gcc/build/cross/bin/x86_64-linux-musl-gcc}"
if [ -x "$CROSS" ]; then
  PATH="$G/bin:$PATH" CC="$CROSS" AR="${CROSS%-gcc}-ar" strace -f -qq -o "$B/census-go-cgo.strace" \
    sh tests/go/cgo/cgo.sh tests/go/cgo "$WORK/cgo" > "$B/census-go-cgo.out" 2>&1 \
    || { echo "GO TOOLS CENSUS FAIL: cgo.sh failed on the host:"; tail -20 "$B/census-go-cgo.out"; exit 1; }
  grep -q '^cgo: done$' "$B/census-go-cgo.out" || { echo "GO TOOLS CENSUS FAIL: cgo.sh did not finish"; exit 1; }
  echo "go: cgo built and run three ways"
else
  echo "go tools census: no cgo run (make gcc builds the cross GCC)"
  : > "$B/census-go-cgo.strace"
fi

{ python3 tests/regression/census-own.py "$B/census-go-tools.strace" "$G/"
  python3 tests/regression/census-own.py "$B/census-go-kernel.strace" "$G/"
  python3 tests/regression/census-own.py "$B/census-go-cgo.strace" "$G/"
  python3 tests/regression/census-own.py "$B/census-go-cgo.strace" "$WORK/cgo/"; } | sort -u > "$B/census-go-tools.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-go-tools.expected"
new=$(comm -23 "$B/census-go-tools.seen" "$B/census-go-tools.expected")
gone=$(comm -13 "$B/census-go-tools.seen" "$B/census-go-tools.expected")
if [ -n "$gone" ]; then echo "go tools census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "GO TOOLS CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "GO TOOLS CENSUS PASS ($(wc -l < "$B/census-go-tools.seen") syscalls; kernel/proc's TestCensusGoTools checks each is served)"
