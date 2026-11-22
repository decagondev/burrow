#!/bin/sh
# bench.sh - compile times (W30-S06, make gcc-bench): Lua from its tarball
# with make -j1 and with make -j on every CPU, a static C++20 program
# (tests/gcc/cxx/cxxlist.cc at -O2) and a static C hello. The same POSIX
# shell script on the host and on Burrow; each result is a
# "bench: <name> <milliseconds>" line, read by tests/smoke/gcc-budgets.py.
# Never writes outside <work-dir>.
#
# Usage: tests/gcc/bench.sh <work-dir> <lua.tar.gz>
# Docs: docs/04-plan/waves/WAVE-30-gcc.md (S06).
set -e
HERE="$(cd "$(dirname "$0")" && pwd)"
W="${1:?usage: bench.sh <work-dir> <lua.tar.gz>}"
case "$2" in /*) LUA_TGZ="$2" ;; *) LUA_TGZ="$PWD/$2" ;; esac
CPUS=$(grep -c '^processor' /proc/cpuinfo)
rm -rf "$W" && mkdir -p "$W" && cd "$W"
ms() { awk '{ printf "%d\n", $1 * 1000 }' /proc/uptime; }   # busybox date has no %N

# timed <name> <command...>: one "bench:" line, the command's output to a log.
timed() {
  name="$1"; shift
  t0=$(ms)
  "$@" > "$name.log" 2>&1 || { tail -20 "$name.log"; echo "bench: $name FAILED"; exit 1; }
  echo "bench: $name $(( $(ms) - t0 ))"
}

echo "bench: cpus $CPUS"
printf '#include <stdio.h>\nint main(void) { puts("hello"); return 0; }\n' > hello.c
timed c-hello gcc -static -O2 -o hello hello.c
timed cxx-static g++ -static -O2 -std=c++20 -pthread -I"$HERE/cxx" -o cxxlist "$HERE/cxx/cxxlist.cc" "$HERE/cxx/shapes.cc"
tar -xzf "$LUA_TGZ" && mv lua-* lua1 && cp -R lua1 luaN
timed lua-j1 make -C lua1 -j1 posix MYLDFLAGS=-static
timed lua-jN make -C luaN -j"$CPUS" posix MYLDFLAGS=-static
