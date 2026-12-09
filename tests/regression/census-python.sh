#!/usr/bin/env bash
# census-python.sh - W29-S01: which system calls does CPython make? Runs the
# static python3 (build/python-root, from make python) on the host under
# strace -f with tests/py/census.py (files, processes, threads, signals,
# poll/epoll, sockets, asyncio, multiprocessing, mmap, locks and ptys,
# clocks, sqlite3/zlib/hashlib, the system's tables) and, since W29-S04, its
# TLS run (census.py tls: OpenSSL behind ssl and hashlib), checks that every area
# printed ok, and compares the set of names with
# tests/regression/census-python.txt, the way census-net.sh does for TLS.
#
#   new name   -> FAIL: add it to census-python.txt with its Linux number,
#                 and either implement it in kernel/proc or name the slice
#                 that will (kernel/proc's TestCensusPython checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Usage: tests/regression/census-python.sh [build-dir]
set -euo pipefail
B="${1:-build}"
PY="$B/python-root/bin/python3"
EXPECT="tests/regression/census-python.txt"
command -v strace >/dev/null || { echo "PYTHON CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$PY" ] || { echo "PYTHON CENSUS SKIP (make python builds it)"; exit 0; }

strace -f -qq -o "$B/census-python.strace" "$PY" tests/py/census.py > "$B/census-python.out" 2>&1 ||
  { echo "PYTHON CENSUS FAIL: census.py failed on the host:"; cat "$B/census-python.out"; exit 1; }
grep 'census: ' "$B/census-python.out"
# W29-S04: the TLS run (census.py tls: OpenSSL behind ssl and hashlib)
strace -f -qq -o "$B/census-python-tls.strace" "$PY" tests/py/census.py tls > "$B/census-python-tls.out" 2>&1 ||
  { echo "PYTHON CENSUS FAIL: census.py tls failed on the host:"; cat "$B/census-python-tls.out"; exit 1; }
grep 'census: ' "$B/census-python-tls.out"

# Only python3's own processes: /bin/sh and what it runs are the host's.
{ python3 tests/regression/census-own.py "$B/census-python.strace" python3
  python3 tests/regression/census-own.py "$B/census-python-tls.strace" python3; } | sort -u > "$B/census-python.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-python.expected"
new=$(comm -23 "$B/census-python.seen" "$B/census-python.expected")
gone=$(comm -13 "$B/census-python.seen" "$B/census-python.expected")
if [ -n "$gone" ]; then echo "python census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "PYTHON CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "PYTHON CENSUS PASS ($(wc -l < "$B/census-python.seen") syscalls; kernel/proc's TestCensusPython checks each is served)"
