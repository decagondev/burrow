#!/bin/sh
# demo.sh - the M43 demo's work, run by the go on PATH (W43-S07, make
# go-demo-smoke): Burrow's kernel and Go user programs built with a cold
# cache (kernel-build.sh, a sha256 each), a short list of the kernel's own
# test packages (run-kernel-tests.sh), the module tests/go/mod built from
# GOTEST_PROXY, and tests/go/cgo built three ways with $CC (cgo/cgo.sh).
# Every result is a `demo: ...` line with no times in it, the test packages
# sorted (go test finishes them in any order), so tests/go/compare.py
# -prefix demo can want Burrow's lines to be the host's. Run on the host
# with build/go-root and W30's cross GCC, on Burrow with GODATA and GCCDATA.
# Must never fetch anything but from GOTEST_PROXY, or write into <src>.
#
# Usage: [GOTEST_PROXY=<url>] CC=<gcc> AR=<ar> sh demo.sh <src> <work>
#   <src>  the GODEMO disk's tree: build/kernel-src's files plus mod/ and cgo/
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S07).
set -eu
SRC=$1 W=$2
: "${CC:=gcc}" "${AR:=ar}"
PKGS="./vfs ./fs/memfs ./fs/fat ./fs/tarfs ./fs/overlay ./audit ./seccomp ./landlock ./pledge ./cgroup"
mkdir -p "$W"
export GOTOOLCHAIN=local GOFLAGS=-buildvcs=false TZ=UTC
echo "demo: $(go version | cut -d' ' -f3-)"

fail() {   # <step> <log>
  tail -30 "$2"
  echo "demo: $1 failed"
  exit 1
}

# 1. The kernel and the Go user programs, byte for byte.
sh "$SRC/kernel-build.sh" "$SRC" "$W/kb" > "$W/kb.out" 2>&1 || fail kernel-build "$W/kb.out"
sed -n 's/^go: built /demo: built /p' "$W/kb.out"

# 2. The kernel's own tests, a short list.
sh "$SRC/run-kernel-tests.sh" "$SRC" "$W/kt" $PKGS > "$W/kt.out" 2>&1 || fail tests "$W/kt.out"
grep -E '^kt: (pass|fail|skip) ' "$W/kt.out" | sort | sed 's/^kt: /demo: test /'
sed -n 's/^kt: exit /demo: tests exit /p' "$W/kt.out"

# 3. A module from the proxy.
if [ -n "${GOTEST_PROXY:-}" ]; then
  cp -R "$SRC/mod" "$W/mod"
  (cd "$W/mod" && GOPROXY="$GOTEST_PROXY" GOSUMDB=off GOMODCACHE="$W/modcache" GOCACHE="$W/kb/cache" \
    CGO_ENABLED=0 go build -o m . > "$W/mod.out" 2>&1) || fail module "$W/mod.out"
  "$W/mod/m" | sed 's/^/demo: mod says /'
fi

# 4. cgo with $CC, three ways.
CC="$CC" AR="$AR" sh "$SRC/cgo/cgo.sh" "$SRC/cgo" "$W/cgo" > "$W/cgo.out" 2>&1 || fail cgo "$W/cgo.out"
sed -n 's/^cgo: /demo: cgo /p' "$W/cgo.out"
echo "demo: do""ne"
