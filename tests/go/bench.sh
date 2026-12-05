#!/bin/sh
# bench.sh - Go build and test times (W43-S07, make go-bench): a hello
# world with a cold and a warm build cache, the kernel the same two ways
# (scripts/kernel-build-flags.sh's kb_kernel), and go test -count=1 of the
# kernel's vfs package with the cache the kernel builds left warm. The same
# POSIX shell script on the host (build/go-root) and on Burrow (GODATA);
# each result is a "bench: <name> <milliseconds>" line, read by
# tests/smoke/go-budgets.py. Never writes outside <work>, never fetches.
#
# Usage: sh bench.sh <src> <work>
#   <src>  the GODEMO disk's tree (build/go-demo: kernel/, scripts/, ...)
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S07).
set -eu
SRC=$1 W=$2
rm -rf "$W" && mkdir -p "$W/tmp" && cd "$W"
export GOTOOLCHAIN=local GOPROXY=off GOENV=off GOFLAGS=-buildvcs=false TZ=UTC TMPDIR="$W/tmp" GOMODCACHE="$W/modcache"
. "$SRC/scripts/kernel-build-flags.sh"
ms() { awk '{ printf "%d\n", $1 * 1000 }' /proc/uptime; }   # busybox date has no %N

# timed <name> <command...>: one "bench:" line, the command's output to a log.
timed() {
  name="$1"; shift
  t0=$(ms)
  "$@" > "$W/$name.log" 2>&1 || { tail -20 "$W/$name.log"; echo "bench: $name FAILED"; exit 1; }
  echo "bench: $name $(( $(ms) - t0 ))"
}

echo "bench: cpus $(grep -c '^processor' /proc/cpuinfo)"
echo "bench: go $(go version | cut -d' ' -f3)"
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello") }\n' > hello.go
export GOCACHE="$W/cache"
timed hello-cold go build -o hello1 hello.go
timed hello-warm go build -o hello2 hello.go
rm -rf "$W/cache"
timed kernel-cold kb_kernel "$SRC/kernel" k1.elf bench bench
timed kernel-warm kb_kernel "$SRC/kernel" k2.elf bench bench
cd "$SRC/kernel"
timed test-vfs go test -count=1 ./vfs
cd "$W"
echo "bench: do""ne"
