#!/bin/sh
# run-kernel-tests.sh - the kernel's own Go tests run by the go on PATH
# (W43-S05): `go test -json -p 4` over kernel/'s packages, every event in
# <work>/kernel-tests.json and one `kt: <action> <package>` line per package
# as it ends, so a serial log shows how far a run got. Run on the host with
# build/go-root's go (make go-kernel-host-tests) and on Burrow with GODATA's
# (make go-kernel-tests, and a short list in make self-build-smoke);
# tests/go/test-compare.py wants every host pass to pass on Burrow or be
# named in tests/go/skips.txt. Must never fetch anything: the modules are
# vendored, the proxy is off.
#
# Usage: sh run-kernel-tests.sh <src> <work> [package...]
#   <src>  holds kernel/ (the KERNELSRC disk, or build/kernel-src)
#   <work> a directory to make: the build cache, TMPDIR, the results
#   package...  patterns relative to kernel/, ./... by default
# Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S05).
set -eu
SRC=$1 W=$2
shift 2
[ $# -gt 0 ] || set -- ./...
mkdir -p "$W/tmp"
export GOCACHE="$W/cache" GOTOOLCHAIN=local GOPROXY=off GOENV=off GOMODCACHE="$W/modcache" TMPDIR="$W/tmp"
echo "kt: $(go version | cut -d' ' -f3-)"
cd "$SRC/kernel"
{ r=0; go test -json -p 4 "$@" 2> "$W/kernel-tests.err" || r=$?; echo $r > "$W/kernel-tests.rc"; } \
  | tee "$W/kernel-tests.json" \
  | grep -v '"Test":' | sed -nE 's/.*"Action":"(pass|fail|skip)","Package":"([^"]*)".*/kt: \1 \2/p'
rc=$(cat "$W/kernel-tests.rc")
[ -s "$W/kernel-tests.err" ] && sed 's/^/kt: stderr: /' "$W/kernel-tests.err" | head -40
echo "kt: exit $rc, $(grep -c '"Action":"pass","Package":"[^"]*","Test"' "$W/kernel-tests.json") tests passed"
echo "kt: do""ne"
