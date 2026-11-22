#!/bin/sh
# list.sh - the toolchain's compile-and-run list (W30-S01): the same POSIX
# shell script on the host (under strace, for the census: make gcc-census)
# and on Burrow (busybox ash, W30-S02), whose outputs are compared line by
# line. It uses gcc, g++, ar, ranlib, nm, objdump, readelf and make from
# PATH, builds everything in <work-dir>, and prints one "gcc: ..." line per
# result; with a Lua source tarball it also builds Lua with make -j4 and
# runs it. Never writes outside <work-dir>.
#
# Usage: tests/gcc/list.sh <work-dir> [lua-x.y.z.tar.gz]
# Docs: docs/04-plan/waves/WAVE-30-gcc.md.
set -e
SRC="$(cd "$(dirname "$0")/src" && pwd)"
W="${1:?usage: list.sh <work-dir> [lua.tar.gz]}"
LUA_TGZ="${2:-}"
rm -rf "$W" && mkdir -p "$W" && cd "$W"

# C, static: stdio.
gcc -static -o hello "$SRC/hello.c"
./hello

# A static library: separate objects, ar and ranlib, -L/-l.
gcc -c -I"$SRC" "$SRC/sum.c" "$SRC/fib.c"
ar rc libcalc.a sum.o fib.o
ranlib libcalc.a
gcc -static -I"$SRC" -o calc "$SRC/main.c" -L. -lcalc
./calc 50

# -O2 -g with a thread, read back by nm, objdump and readelf.
gcc -static -O2 -g -pthread -o opt "$SRC/opt.c"
./opt
nm opt | grep -q ' T opt_hash$' && echo "gcc: nm finds opt_hash"
objdump -d opt | grep -q '<opt_hash>:' && echo "gcc: objdump disassembles opt_hash"
readelf -S opt | grep -q '\.debug_info' && echo "gcc: readelf finds .debug_info"

# Dynamic: musl's loader, /lib/ld-musl-x86_64.so.1.
gcc -o hello-dyn "$SRC/hello.c"
readelf -l hello-dyn | grep -q 'ld-musl-x86_64.so.1' && echo "gcc: hello-dyn asks for ld-musl"
./hello-dyn

# C++ against libstdc++.
g++ -static -O2 -o hellocc "$SRC/hello.cc"
./hellocc

# make -j4: Lua from its source tree.
if [ -n "$LUA_TGZ" ]; then
  tar -xzf "$LUA_TGZ"
  cd lua-*
  make -j4 posix MYLDFLAGS=-static > ../lua-build.log 2>&1 || { tail -20 ../lua-build.log; exit 1; }
  ./src/lua -e 'print("gcc: lua built " .. 6 * 7)'
  cd ..
fi
echo "gcc: list done"
