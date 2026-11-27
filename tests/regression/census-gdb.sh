#!/usr/bin/env bash
# census-gdb.sh - W35-S05: which system calls does gdb make? Builds
# tests/gdb's programs -g -O0 static with musl-gcc, then runs build/dev-root's
# gdb (make gdb) on the host, itself under the host's strace, with each of
# tests/gdb's scripts: threads.gdb (break, step, finish, next, print, a
# watchpoint, info threads and a thread switch, an AVX register),
# crash.gdb (a SIGSEGV, bt, frames) and attach.gdb (gdb -p a running
# program, finish, detach). An outer strace -f would take gdb's inferior
# from it, so those runs trace gdb alone with its worker threads off; one
# more run, with no inferior, follows gdb's worker threads (-f) as it reads
# threads' symbols. Checks the scripts' output, then compares the names of
# gdb's calls with tests/regression/census-gdb.txt:
#
#   new name   -> FAIL: add it to census-gdb.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusGdb checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-gdb.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
G="$B/dev-root/bin/gdb"
T="$PWD/tests/gdb"
EXPECT="$PWD/tests/regression/census-gdb.txt"
CENSUS_OWN="$PWD/tests/regression/census-own.py"
command -v strace >/dev/null || { echo "GDB CENSUS FAIL: strace is not installed"; exit 1; }
command -v "${MUSL_GCC:-musl-gcc}" >/dev/null || { echo "GDB CENSUS FAIL: no musl-gcc"; exit 1; }
[ -x "$G" ] || { echo "GDB CENSUS SKIP (make gdb builds it)"; exit 0; }
WORK="$(mktemp -d /tmp/burrow-gdb-census.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT
cd "$WORK"
for p in threads crash; do
  "${MUSL_GCC:-musl-gcc}" -static -g -O0 -pthread -o $p "$T/$p.c"
done
GDB=("$G" -nx -batch -data-directory "$B/dev-root/share/gdb" -iex 'maint set worker-threads 0'
  -iex 'set startup-with-shell off')
strace -qq -o outer.threads "${GDB[@]}" -x "$T/threads.gdb" ./threads > threads.out 2>&1 ||
  { echo "GDB CENSUS FAIL: threads.gdb failed:"; cat threads.out; exit 1; }
strace -qq -o outer.crash "${GDB[@]}" -x "$T/crash.gdb" ./crash > crash.out 2>&1 ||
  { echo "GDB CENSUS FAIL: crash.gdb failed:"; cat crash.out; exit 1; }
./crash spin 60 > spin.out &
victim=$!
sleep 1
strace -qq -o outer.attach "${GDB[@]}" -p $victim -x "$T/attach.gdb" > attach.out 2>&1 ||
  { echo "GDB CENSUS FAIL: attach.gdb failed:"; cat attach.out; exit 1; }
wait $victim
strace -f -qq -o outer.symbols "$G" -nx -batch -data-directory "$B/dev-root/share/gdb" \
  -ex 'info functions ^add$' ./threads > symbols.out 2>&1 ||
  { echo "GDB CENSUS FAIL: reading symbols failed:"; cat symbols.out; exit 1; }

want() { grep -q -- "$2" "$1" || { echo "GDB CENSUS FAIL: $1 has no \"$2\":"; cat "$1"; exit 1; }; }
want threads.out 'Breakpoint 1, add (a=2, b=3)'
want threads.out 'Hardware watchpoint 2: watched'
want threads.out 'New value = 10'
want threads.out 'Switching to thread 2'
want threads.out '= {1.5, 1.5, 1.5, 1.5, 1.5, 1.5, 1.5, 1.5}'
want threads.out 'threads: watched 10'
want crash.out 'Program received signal SIGSEGV'
want crash.out 'inner (depth=2)'
want crash.out 'outer (depth=1)'
want attach.out 'in clock_nanosleep ()'
want attach.out ') detached]'
want spin.out 'crash: spin done'
want symbols.out 'int add(int, int);'
grep -a '' threads.out crash.out attach.out > "$B/census-gdb.out"

# outer.symbols is an strace -f log: census-own.py keeps gdb's side of it
# and leaves out the programs gdb runs (the host's iconv -l, listing
# character sets).
{ sed -nE 's/^(<\.\.\. ([a-z_0-9]+) resumed>|([a-z_][a-z0-9_]*)\().*/\2\3/p' outer.threads outer.crash outer.attach
  python3 "$CENSUS_OWN" outer.symbols "$B/dev-root/"; } | grep -vx execve | sort -u > "$B/census-gdb.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-gdb.expected"
new=$(comm -23 "$B/census-gdb.seen" "$B/census-gdb.expected")
gone=$(comm -13 "$B/census-gdb.seen" "$B/census-gdb.expected")
if [ -n "$gone" ]; then echo "gdb census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "GDB CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "GDB CENSUS PASS ($(wc -l < "$B/census-gdb.seen") syscalls; kernel/proc's TestCensusGdb checks each is served)"
