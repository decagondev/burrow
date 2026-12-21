#!/usr/bin/env bash
# census-btop.sh - W51-S04: which system calls does btop make? Runs
# tests/btop/pty.py under strace -f with build/dev-root's btop (make btop):
# btop on a pty with TERM=linux, a busy loop shown, killed from btop with k,
# quit, once in tty mode and once with UTF-8 graphs. Checks every "bt:"
# line said ok, then compares the names of btop's own calls (census-own.py
# leaves python3 and yes out) with tests/regression/census-btop.txt:
#
#   new name   -> FAIL: add it to census-btop.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusBtop checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-btop.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
D="$B/dev-root"
EXPECT="tests/regression/census-btop.txt"
command -v strace >/dev/null || { echo "BTOP CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$D/bin/btop" ] || { echo "BTOP CENSUS SKIP (make btop builds it)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-btop-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
OUT="$B/census-btop.out"

strace -f -qq -o "$B/census-btop.strace" timeout 120 python3 tests/btop/pty.py "$D/bin" "$WORK" > "$OUT" 2>&1 \
  || { echo "BTOP CENSUS FAIL: pty.py failed on the host:"; cat "$OUT"; exit 1; }
grep -a '^bt: ' "$OUT"
grep -q '^bt: pty done$' "$OUT" || { echo "BTOP CENSUS FAIL: pty.py did not finish"; exit 1; }
if grep -a '^bt: .*FAIL' "$OUT" > /dev/null; then echo "BTOP CENSUS FAIL: a check failed on the host"; exit 1; fi

python3 tests/regression/census-own.py "$B/census-btop.strace" "$D/" | sort -u > "$B/census-btop.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-btop.expected"
new=$(comm -23 "$B/census-btop.seen" "$B/census-btop.expected")
gone=$(comm -13 "$B/census-btop.seen" "$B/census-btop.expected")
if [ -n "$gone" ]; then echo "btop census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "BTOP CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "BTOP CENSUS PASS ($(wc -l < "$B/census-btop.seen") syscalls; kernel/proc's TestCensusBtop checks each is served)"
