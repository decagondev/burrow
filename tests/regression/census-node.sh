#!/usr/bin/env bash
# census-node.sh - W31-S01: which system calls does Node make? Runs
# tests/node/census.js on the host under strace -f with the static node of
# build/node-root (make node), twice: once with --jitless and once with
# V8's JIT, since generated code changes what V8 asks of memory (mprotect
# between read-write and read-execute). Checks each run printed every area,
# then compares the names of node's own calls (census-own.py: processes
# whose program is under build/node-root; the host's /bin/sh that
# child_process runs is left out) with tests/regression/census-node.txt:
#
#   new name   -> FAIL: add it to census-node.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusNode checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-node.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
N="$B/node-root"
EXPECT="tests/regression/census-node.txt"
command -v strace >/dev/null || { echo "NODE CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$N/bin/node" ] || { echo "NODE CENSUS SKIP (make node builds it)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-node-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT

: > "$B/census-node.seen.all"
for mode in jitless jit; do
  flags=""; [ "$mode" = jitless ] && flags="--jitless"
  out="$B/census-node-$mode.out"
  strace -f -qq -o "$B/census-node-$mode.strace" "$N/bin/node" $flags tests/node/census.js "$WORK/$mode" \
    > "$out" 2>&1 || { echo "NODE CENSUS FAIL: census.js ($mode) failed on the host:"; cat "$out"; exit 1; }
  sed "s/^/$mode: /" "$out"
  grep -q '^node: census done$' "$out" || { echo "NODE CENSUS FAIL: the $mode run did not finish"; exit 1; }
  python3 tests/regression/census-own.py "$B/census-node-$mode.strace" "$N/" >> "$B/census-node.seen.all"
done
sort -u "$B/census-node.seen.all" > "$B/census-node.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-node.expected"
new=$(comm -23 "$B/census-node.seen" "$B/census-node.expected")
gone=$(comm -13 "$B/census-node.seen" "$B/census-node.expected")
if [ -n "$gone" ]; then echo "node census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "NODE CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "NODE CENSUS PASS ($(wc -l < "$B/census-node.seen") syscalls, jitless and JIT; kernel/proc's TestCensusNode checks each is served)"
