#!/usr/bin/env bash
# census-bash.sh - W46-S01: which system calls does bash make? Runs
# tests/bash/census.sh (a script's features: arrays, process substitution,
# coproc, wait -n, traps, ulimit, read -t, descriptors, globs) and
# tests/bash/pty.py (interactive on a pty: job control, completion,
# history) under strace -f with build/bash/bash (make bash). Checks every
# "bx:" line said ok, then compares the names of bash's own calls
# (census-own.py with build/bash/: the host's sleep, cat and python3 are
# left out) with tests/regression/census-bash.txt:
#
#   new name   -> FAIL: add it to census-bash.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusBash checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-bash.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
BASH_BIN="$B/bash/bash"
EXPECT="tests/regression/census-bash.txt"
command -v strace >/dev/null || { echo "BASH CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$BASH_BIN" ] || { echo "BASH CENSUS SKIP (make bash builds it)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-bash-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
OUT="$B/census-bash.out"
mkdir -p "$WORK/script" "$WORK/pty"

strace -f -qq -o "$B/census-bash.strace" timeout 120 "$BASH_BIN" tests/bash/census.sh "$WORK/script" < /dev/null > "$OUT" 2>&1 \
  || { echo "BASH CENSUS FAIL: census.sh failed on the host:"; cat "$OUT"; exit 1; }
strace -f -qq -o "$B/census-bash-pty.strace" timeout 120 python3 tests/bash/pty.py "$BASH_BIN" "$WORK/pty" >> "$OUT" 2>&1 \
  || { echo "BASH CENSUS FAIL: pty.py failed on the host:"; cat "$OUT"; exit 1; }
grep -a '^bx: ' "$OUT"
grep -q '^bx: census done$' "$OUT" || { echo "BASH CENSUS FAIL: census.sh did not finish"; exit 1; }
grep -q '^bx: pty done$' "$OUT" || { echo "BASH CENSUS FAIL: pty.py did not finish"; exit 1; }
if grep -a '^bx: .*FAIL' "$OUT" > /dev/null; then echo "BASH CENSUS FAIL: a check failed on the host"; exit 1; fi

{ python3 tests/regression/census-own.py "$B/census-bash.strace" "$B/bash/"
  python3 tests/regression/census-own.py "$B/census-bash-pty.strace" "$B/bash/"; } | sort -u > "$B/census-bash.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-bash.expected"
new=$(comm -23 "$B/census-bash.seen" "$B/census-bash.expected")
gone=$(comm -13 "$B/census-bash.seen" "$B/census-bash.expected")
if [ -n "$gone" ]; then echo "bash census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "BASH CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "BASH CENSUS PASS ($(wc -l < "$B/census-bash.seen") syscalls; kernel/proc's TestCensusBash checks each is served)"
