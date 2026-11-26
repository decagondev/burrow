#!/usr/bin/env bash
# census-gtk.sh - W32-S02: which system calls do GTK 3 programs make? Runs
# gtk3-widget-factory and gtk3-demo of build/gtk-root (make gtk), and since
# W32-S04 gedit (a file typed into and saved, a tab, the find bar), since
# W34-S05 Geany (a C file built with F9 and made with Shift+F9), on the
# host's Xvfb under strace -f, through musl's loader with the tree's
# libraries, as burrow would run them: clicks, keys and a page change from
# xdotool, then a polite close. Compares the names of their own calls
# (census-own.py: programs under build/gtk-root) with
# tests/regression/census-gtk.txt:
#
#   new name   -> FAIL: add it to census-gtk.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusGtk checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-gtk.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
G="$B/gtk-root"
EXPECT="tests/regression/census-gtk.txt"
for t in strace Xvfb xdotool; do command -v $t >/dev/null || { echo "GTK CENSUS FAIL: $t is not installed"; exit 1; }; done
[ -x "$G/bin/gtk3-widget-factory" ] || { echo "GTK CENSUS SKIP (make gtk builds it)"; exit 0; }
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "GTK CENSUS FAIL: no musl loader on the host (musl-tools)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-gtk-census.XXXXXX)"
D=:59
Xvfb $D -screen 0 1024x768x24 > "$WORK/xvfb.log" 2>&1 &
XV=$!
trap 'kill $XV 2> /dev/null; cp "$WORK/xvfb.log" "$B/census-gtk-xvfb.log" 2> /dev/null; rm -rf "$WORK"' EXIT
for _ in $(seq 50); do DISPLAY=$D xdotool getdisplaygeometry > /dev/null 2>&1 && break; sleep 0.1; done
sed "s|/opt/gtk/share/fonts|$G/share/fonts|" "$G/etc/fonts/fonts.conf" > "$WORK/fonts.conf"

# run <name> <program and arguments>: start it, drive it, close it.
run() {
  local name=$1
  shift
  env -i PATH="$WORK/bin:/usr/bin:/bin" HOME="$WORK" DISPLAY=$D LD_LIBRARY_PATH="$G/lib:$G/lib/gedit" XDG_DATA_DIRS="$G/share" GSETTINGS_BACKEND=memory \
    NO_AT_BRIDGE=1 GDK_BACKEND=x11 FONTCONFIG_FILE="$WORK/fonts.conf" \
    strace -f -qq -o "$B/census-gtk-$name.strace" "$@" > "$B/census-gtk-$name.out" 2>&1 &
  local pid=$!
  local w=""
  for _ in $(seq 100); do w=$(DISPLAY=$D xdotool search --onlyvisible --class "$name" 2> /dev/null | head -1) && [ -n "$w" ] && break; sleep 0.2; done
  [ -n "$w" ] || { echo "GTK CENSUS FAIL: $name showed no window:"; cat "$B/census-gtk-$name.out"; exit 1; }
  if [ "$name" = geany ]; then # W34-S05: Build (F9, gcc) and Make (Shift+F9) on hello.c
    DISPLAY=$D xdotool windowfocus --sync "$w" key F9 sleep 3 key shift+F9 sleep 3
  elif [ "$name" = gedit ]; then # W32-S04: the opened file typed into, saved, then a new tab and the find bar
    DISPLAY=$D xdotool windowfocus --sync "$w" key ctrl+End type " typed in gedit"
    DISPLAY=$D xdotool key ctrl+s sleep 1 key ctrl+t type second key ctrl+f type tab key Escape
  else
    DISPLAY=$D xdotool windowfocus --sync "$w" mousemove --window "$w" 600 80 click 1 key Tab key Tab type burrow
    DISPLAY=$D xdotool key ctrl+Page_Down mousemove --window "$w" 300 300 click 1 key Down key Return
  fi
  sleep 2
  DISPLAY=$D xdotool windowclose "$w" 2> /dev/null || kill "$pid"
  for _ in $(seq 50); do kill -0 "$pid" 2> /dev/null || break; sleep 0.1; done
  pkill -KILL -P "$pid" 2> /dev/null || true # W34-S05: Geany outlives a SIGTERM after its window is gone
  kill "$pid" 2> /dev/null || true
  wait "$pid" 2> /dev/null || true
  echo "gtk census: $name ran ($(grep -c . "$B/census-gtk-$name.strace") strace lines)"
  python3 tests/regression/census-own.py "$B/census-gtk-$name.strace" "$G/" >> "$B/census-gtk.seen.all"
}
: > "$B/census-gtk.seen.all"
run gtk3-widget-factory "$G/bin/gtk3-widget-factory"
run gtk3-demo "$G/bin/gtk3-demo"
if [ -x "$G/bin/gedit" ]; then
  echo "first line" > "$WORK/notes.txt"
  run gedit "$G/bin/gedit" --standalone "$WORK/notes.txt"
  grep -q "typed in gedit" "$WORK/notes.txt" || { echo "GTK CENSUS FAIL: gedit did not save notes.txt"; exit 1; }
fi
if [ -x "$G/bin/geany" ]; then # W34-S05
  cp -r tests/geany "$WORK/src"
  mkdir -p "$WORK/bin" # the host's gcc and make, without the tree's libraries Geany's build would pass them
  for t in gcc make; do printf '%s\n' '#!/bin/sh' 'unset LD_LIBRARY_PATH' "exec /usr/bin/$t \"\$@\"" > "$WORK/bin/$t"; chmod +x "$WORK/bin/$t"; done
  run geany "$G/bin/geany" -c "$WORK/geany" "$WORK/src/hello.c"
  [ -x "$WORK/src/hello" ] || { echo "GTK CENSUS FAIL: Geany's Build made no hello"; exit 1; }
  grep -q "geany: made 42" "$WORK/src/made.txt" || { echo "GTK CENSUS FAIL: Geany's Make did not run hello"; exit 1; }
fi
sort -u "$B/census-gtk.seen.all" > "$B/census-gtk.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-gtk.expected"
new=$(comm -23 "$B/census-gtk.seen" "$B/census-gtk.expected")
gone=$(comm -13 "$B/census-gtk.seen" "$B/census-gtk.expected")
if [ -n "$gone" ]; then echo "gtk census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "GTK CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "GTK CENSUS PASS ($(wc -l < "$B/census-gtk.seen") syscalls; kernel/proc's TestCensusGtk checks each is served)"
