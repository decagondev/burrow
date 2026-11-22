#!/bin/sh
# demo.sh - the M30 demo in one run (W30-S06, make gcc-demo-smoke): Lua
# built from its tarball with make -j on every CPU, the C++ list
# (tests/gcc/cxx.sh) and a Python C extension built by pip in a venv
# (tests/gcc/pydyn.sh). The same POSIX shell script on the host and on
# Burrow; its "port: ", "g++: ", "gcc: " and "pydyn: " lines are compared
# (tests/gcc/compare.py), "time: " lines are seconds. Never writes outside
# <work-dir>.
#
# Usage: tests/gcc/demo.sh <work-dir> <lua.tar.gz> <cxxtest.cpp> <python3>
# Docs: docs/04-plan/waves/WAVE-30-gcc.md (S06).
set -e
HERE="$(cd "$(dirname "$0")" && pwd)"
W="${1:?usage: demo.sh <work-dir> <lua.tar.gz> <cxxtest.cpp> <python3>}"
abs() { case "$1" in /*) echo "$1" ;; *) echo "$PWD/$1" ;; esac; }
LUA_TGZ="$(abs "${2:?lua.tar.gz}")"
CXXTEST="$(abs "${3:?cxxtest.cpp}")"
PY="${4:?python3}"
CPUS=$(grep -c '^processor' /proc/cpuinfo)
rm -rf "$W" && mkdir -p "$W" && cd "$W"

# Lua with make -j on every CPU ("cpus" is not compared: the host has more).
echo "time: cpus $CPUS"
tar -xzf "$LUA_TGZ"
cd lua-*
t0=$(date +%s)
make -j"$CPUS" posix MYLDFLAGS=-static > ../lua-build.log 2>&1 || { tail -30 ../lua-build.log; echo "port: lua FAILED"; exit 1; }
echo "time: lua-make $(( $(date +%s) - t0 )) s"
./src/lua -e 'local t = {} for i = 1, 1000 do t[i] = i * i end
  local s = 0 for _, v in ipairs(t) do s = s + v end
  print(string.format("port: lua %s sum %d gsub %s", _VERSION, s, (("burrow"):gsub("r", "R"))))'
cd ..

sh "$HERE/cxx.sh" "$W/cxx" "$CXXTEST"
sh "$HERE/pydyn.sh" "$W/pydyn" "$PY"
