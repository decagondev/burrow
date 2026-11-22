#!/usr/bin/env bash
# census-gcc.sh - W30-S01: which system calls does the native toolchain
# make? Runs tests/gcc/list.sh on the host under strace -f with the static
# gcc, g++, binutils and make of build/gcc-root (make gcc) first in PATH:
# C and C++ programs compiled, a static library, -O2 -g read back by nm,
# objdump and readelf, a dynamic program, and Lua built with make -j4 from
# the ports' source tarball. Checks the list printed every line, then
# compares the names of the toolchain's own calls (every program under
# build/gcc-root; census-own.py leaves the host's shell and the programs it
# builds out) with tests/regression/census-gcc.txt:
#
#   new name   -> FAIL: add it to census-gcc.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusGcc checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Usage: tests/regression/census-gcc.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
G="$B/gcc-root"
EXPECT="tests/regression/census-gcc.txt"
LUA_TGZ="${PORTS_CACHE:-$HOME/.cache/burrow-ports}/dl/lua-5.4.9.tar.gz"
command -v strace >/dev/null || { echo "GCC CENSUS FAIL: strace is not installed"; exit 1; }
[ -x "$G/bin/gcc" ] || { echo "GCC CENSUS SKIP (make gcc builds it)"; exit 0; }
[ -f "$LUA_TGZ" ] || { echo "GCC CENSUS FAIL: no $LUA_TGZ (make ports)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-gcc-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT

PATH="$G/bin:$PATH" strace -f -qq -o "$B/census-gcc.strace" sh tests/gcc/list.sh "$WORK/list" "$LUA_TGZ" \
  > "$B/census-gcc.out" 2>&1 || { echo "GCC CENSUS FAIL: list.sh failed on the host:"; cat "$B/census-gcc.out"; exit 1; }
cat "$B/census-gcc.out"
grep -q '^gcc: list done$' "$B/census-gcc.out" || { echo "GCC CENSUS FAIL: the list did not finish"; exit 1; }

python3 tests/regression/census-own.py "$B/census-gcc.strace" "$G/" | sort -u > "$B/census-gcc.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-gcc.expected"
new=$(comm -23 "$B/census-gcc.seen" "$B/census-gcc.expected")
gone=$(comm -13 "$B/census-gcc.seen" "$B/census-gcc.expected")
if [ -n "$gone" ]; then echo "gcc census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "GCC CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "GCC CENSUS PASS ($(wc -l < "$B/census-gcc.seen") syscalls; kernel/proc's TestCensusGcc checks each is served)"
