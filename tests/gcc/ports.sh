#!/bin/sh
# ports.sh - two ports built with make -j4 from their source tarballs
# (W30-S03): Lua, then busybox (Kbuild: host programs, generated headers,
# a few thousand processes). The same POSIX shell script on the host and on
# Burrow (busybox ash, with busybox's applets as the only tools besides the
# toolchain); its "port: ..." lines are what the built programs print and
# are compared between the two (tests/gcc/compare.py), its "time: ..."
# lines are seconds, printed for the record. Never writes outside
# <work-dir>.
#
# Usage: tests/gcc/ports.sh <work-dir> <lua.tar.gz> <busybox.tar.bz2> <busybox.config>
# Docs: docs/04-plan/waves/WAVE-30-gcc.md (S03).
set -e
W="${1:?usage: ports.sh <work-dir> <lua.tar.gz> <busybox.tar.bz2> <busybox.config>}"
abs() { case "$1" in /*) echo "$1" ;; *) echo "$PWD/$1" ;; esac; }
LUA_TGZ="$(abs "$2")"
BB_TBZ="$(abs "$3")"
BB_CONFIG="$(abs "$4")"
JOBS="${JOBS:-4}"
rm -rf "$W" && mkdir -p "$W" && cd "$W"

# step <name> <log> <command...>: run it, its output in <log>, its seconds
# as a "time:" line; on failure the log's tail and exit 1.
step() {
  name="$1"; log="$2"; shift 2
  t0=$(date +%s)
  "$@" > "$log" 2>&1 || { tail -30 "$log"; echo "port: $name FAILED"; exit 1; }
  echo "time: $name $(( $(date +%s) - t0 )) s"
}

# Lua: make -j4, then its interpreter runs a check of its own.
step lua-unpack lua-unpack.log tar -xzf "$LUA_TGZ"
cd lua-*
step lua-make ../lua-build.log make -j"$JOBS" posix MYLDFLAGS=-static
./src/lua -e 'local t = {} for i = 1, 1000 do t[i] = i * i end
  local s = 0 for _, v in ipairs(t) do s = s + v end
  print(string.format("port: lua %s sum %d gsub %s", _VERSION, s, (("burrow"):gsub("r", "R"))))'
./src/luac -v | sed 's/^/port: luac /; s/  Copyright.*//'
cd ..

# busybox: Kbuild out of tree with Burrow's own configuration.
step busybox-unpack bb-unpack.log tar -xjf "$BB_TBZ"
mkdir out
cp "$BB_CONFIG" out/.config
cd busybox-*
step busybox-config ../bb-config.log sh -c 'yes "" | make O=../out oldconfig'
cd ../out
step busybox-make ../bb-build.log make -j"$JOBS" CC=gcc HOSTCC=gcc
echo "port: busybox $(./busybox --list | wc -l) applets"
./busybox sh -c 'echo "port: busybox sh $((6 * 7))"'
echo "burrow" | ./busybox sha256sum | sed 's/ .*//; s/^/port: busybox sha256 /'
printf 'b\na\nc\na\n' | ./busybox sort -u | ./busybox tr '\n' ' ' | sed 's/^/port: busybox sort /; s/ $//'
echo
echo "port: ports done"
