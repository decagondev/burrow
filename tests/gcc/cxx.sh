#!/bin/sh
# cxx.sh - the C++ list (W30-S04): tests/gcc/cxx built with g++ and
# libstdc++ statically (-O2, C++20) and dynamically against a shared library
# of its own (libshapes.so) and libstdc++.so, a C plugin loaded by dlopen,
# and, given its source, user/cxx/cxxtest.cpp rebuilt. The same POSIX shell
# script on the host and on Burrow; its "g++: "/"gcc: " lines are compared
# (tests/gcc/compare.py), its "time: " lines are seconds. Never writes
# outside <work-dir>.
#
# Usage: tests/gcc/cxx.sh <work-dir> [cxxtest.cpp]
# Docs: docs/04-plan/waves/WAVE-30-gcc.md (S04).
set -e
SRC="$(cd "$(dirname "$0")/cxx" && pwd)"
W="${1:?usage: cxx.sh <work-dir> [cxxtest.cpp]}"
CXXTEST="${2:-}"
case "$CXXTEST" in ""|/*) ;; *) CXXTEST="$PWD/$CXXTEST" ;; esac
rm -rf "$W" && mkdir -p "$W" && cd "$W"

t0=$(date +%s)
# Static: everything in one binary.
g++ -static -O2 -std=c++20 -pthread -I"$SRC" -o cxx-static "$SRC/cxxlist.cc" "$SRC/shapes.cc"
echo "time: cxx-static $(( $(date +%s) - t0 )) s"
./cxx-static

# Dynamic: libshapes.so of our own, libstdc++.so and libgcc_s from the tree.
LIBDIR="$(dirname "$(g++ -print-file-name=libstdc++.so)")"
g++ -O2 -std=c++20 -fPIC -shared -I"$SRC" -o libshapes.so "$SRC/shapes.cc"
g++ -O2 -std=c++20 -pthread -I"$SRC" -o cxx-dyn "$SRC/cxxlist.cc" -L. -lshapes
readelf -d cxx-dyn | grep -q 'libstdc++.so.6' && echo "g++: cxx-dyn needs libstdc++.so.6"
LD_LIBRARY_PATH=".:$LIBDIR" ./cxx-dyn | sed 's/^g++: /g++: dyn /'

# dlopen: a C plugin found by name.
gcc -O2 -fPIC -shared -o plugin.so "$SRC/plugin.c"
gcc -O2 -o loader "$SRC/loader.c"
./loader ./plugin.so

# cxxtest (W12-S05), rebuilt here instead of on the host.
if [ -n "$CXXTEST" ]; then
  g++ -static -s -O2 -std=c++17 -pthread -o cxxtest "$CXXTEST"
  ./cxxtest | sed 's/^cxxtest: /g++: cxxtest /'
fi
echo "g++: cxx done"
