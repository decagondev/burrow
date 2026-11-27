#!/usr/bin/env bash
# census-strace.sh - W35-S04: which system calls does strace make? Runs
# build/dev-root's strace (make strace) on the host, itself under the host's
# strace, the ways make strace-smoke runs it: tests/strace/fixed traced plain,
# with -e trace=, with -f (fixed fork), with -c, and attached with -p and
# detached by SIGINT. The outer strace follows strace alone (no -f: it would
# take strace's children from it), so its log has no pids and this script
# reads the names itself. Then compares them with
# tests/regression/census-strace.txt:
#
#   new name   -> FAIL: add it to census-strace.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusStrace checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-strace.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
S="$B/dev-root/bin/strace"
F="$B/strace-tests/fixed"
EXPECT="$PWD/tests/regression/census-strace.txt"
command -v strace >/dev/null || { echo "STRACE CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$S" ] || { echo "STRACE CENSUS SKIP (make strace builds it)"; exit 0; }
[ -x "$F" ] || { echo "STRACE CENSUS FAIL: no $F (make $F)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-strace-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
cd "$WORK"
outer() { local n=$1; shift; strace -qq -o "$WORK/outer.$n" "$S" "$@"; }

outer plain -o plain.tr "$F" > /dev/null
outer filter -e trace=%file,close -o filter.tr "$F" > /dev/null
outer fork -f -o fork.tr "$F" fork > /dev/null
outer count -c -o count.txt "$F" > /dev/null
"$F" spin 60 > spin.out &
victim=$!
sleep 1
outer attach -p $victim -o attach.tr 2> attach.err &
tracer=$!
sleep 1
kill -INT $tracer 2>/dev/null || true
pkill -INT -f "^$S -p $victim" 2>/dev/null || true
wait $tracer || true
wait $victim
grep -q 'detached' attach.err || { echo "STRACE CENSUS FAIL: strace -p did not detach:"; cat attach.err; exit 1; }
grep -q 'spin done' spin.out || { echo "STRACE CENSUS FAIL: the attached program did not finish"; exit 1; }
for f in plain.tr filter.tr fork.tr; do
  grep -q 'exited with 0' "$f" || { echo "STRACE CENSUS FAIL: $f has no exit"; exit 1; }
done

cat "$WORK"/outer.* | sed -nE 's/^(<\.\.\. ([a-z_0-9]+) resumed>|([a-z_][a-z0-9_]*)\().*/\2\3/p' |
  grep -vx execve | sort -u > "$B/census-strace.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-strace.expected"
new=$(comm -23 "$B/census-strace.seen" "$B/census-strace.expected")
gone=$(comm -13 "$B/census-strace.seen" "$B/census-strace.expected")
if [ -n "$gone" ]; then echo "strace census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "STRACE CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "STRACE CENSUS PASS ($(wc -l < "$B/census-strace.seen") syscalls; kernel/proc's TestCensusStrace checks each is served)"
