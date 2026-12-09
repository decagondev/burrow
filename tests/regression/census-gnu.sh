#!/usr/bin/env bash
# census-gnu.sh - W46-S03: which system calls do GNU's tools make? Runs
# tests/gnu/list.sh (each tool's common options and the GNU-only ones) with
# build/bash/bash under strace -f, build/dev-root/bin (make gnu) first on
# PATH. Checks every "gx:" line said something other than FAIL, then
# compares the names of the GNU programs' own calls (census-own.py with
# build/dev-root/bin/: bash and the host's other programs are left out)
# with tests/regression/census-gnu.txt:
#
#   new name   -> FAIL: add it to census-gnu.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusGnu checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Its output, build/census-gnu.out, is what gnu-smoke's compare wants.
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-gnu.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
BASH_BIN="$B/bash/bash"
GNU="$B/dev-root/bin"
EXPECT="tests/regression/census-gnu.txt"
command -v strace >/dev/null || { echo "GNU CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$BASH_BIN" ] || { echo "GNU CENSUS SKIP (make bash builds bash)"; exit 0; }
[ -x "$GNU/gawk" ] && [ -x "$GNU/ls" ] || { echo "GNU CENSUS SKIP (make gnu builds the tools)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-gnu-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
OUT="$B/census-gnu.out"

PATH="$GNU:$(dirname "$BASH_BIN"):$PATH" strace -f -qq -o "$B/census-gnu.strace" \
  timeout 300 "$BASH_BIN" tests/gnu/list.sh "$WORK/w" < /dev/null > "$OUT" 2>&1 \
  || { echo "GNU CENSUS FAIL: list.sh failed on the host:"; cat "$OUT"; exit 1; }
grep -a '^gx: ' "$OUT"
grep -q '^gx: list: done$' "$OUT" || { echo "GNU CENSUS FAIL: list.sh did not finish"; exit 1; }
if grep -a '^gx: [^:]*: .*FAIL' "$OUT" > /dev/null; then echo "GNU CENSUS FAIL: a check failed on the host"; exit 1; fi

# gzip's gunzip, zcat and zgrep are #!/bin/sh scripts: on the host that is
# dash on glibc, whose start-up registers rseq; Burrow's /bin/sh is busybox
# ash on musl, which never makes it. The host's shell is not GNU's tools.
python3 tests/regression/census-own.py "$B/census-gnu.strace" "$GNU/" | grep -vx rseq | sort -u > "$B/census-gnu.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-gnu.expected"
new=$(comm -23 "$B/census-gnu.seen" "$B/census-gnu.expected")
gone=$(comm -13 "$B/census-gnu.seen" "$B/census-gnu.expected")
if [ -n "$gone" ]; then echo "gnu census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "GNU CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "GNU CENSUS PASS ($(wc -l < "$B/census-gnu.seen") syscalls; kernel/proc's TestCensusGnu checks each is served)"
