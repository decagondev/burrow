#!/bin/sh
# cgo.sh - cgo built and run by the go on PATH with $CC (W43-S06): the
# program in this directory (main.go, with lib/libsum.a made from sum.c by
# $CC and ar) built three ways and run, each output line as
# `cgo: <mode> ...`: `default` (go's own choice of linker; dynamic on
# musl's loader), `external` (-linkmode=external) and `static`
# (-linkmode=external -extldflags=-static). Run on the host with W30's
# cross GCC and on Burrow with GCCDATA's gcc; tests/go/compare.py wants the
# same lines, not the same bytes (the two GCCs are different builds).
# Must never fetch anything (GOPROXY=off) or write into <src>.
#
# Usage: CC=<gcc> AR=<ar> sh cgo.sh <src> <work>
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S06).
set -eu
SRC=$1 W=$2
: "${CC:=gcc}" "${AR:=ar}"
mkdir -p "$W"
cp -R "$SRC" "$W/src"
export CGO_ENABLED=1 CC GOCACHE="${GOCACHE:-$W/cache}" GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-buildvcs=false TZ=UTC
cd "$W/src"
mkdir -p lib
$CC -O2 -c -o lib/sum.o sum.c
$AR rcs lib/libsum.a lib/sum.o
echo "cgo: $(go env CGO_ENABLED) $(go version | cut -d' ' -f3-)"

run() {   # <mode> <go build flags...>
  m=$1
  shift
  go build "$@" -o "$W/cgo-$m" .
  if grep -q ld-musl-x86_64 "$W/cgo-$m"; then kind=dynamic; else kind=static; fi
  echo "cgo: $m linked $kind"
  "$W/cgo-$m" | sed "s/^cgo: /cgo: $m /"
}
run default
run external -ldflags=-linkmode=external
run static "-ldflags=-linkmode=external -extldflags=-static"
echo "cgo: do""ne"
