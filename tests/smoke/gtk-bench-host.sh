#!/usr/bin/env bash
# gtk-bench-host.sh - W32-S06: make gtk-bench's numbers on the host, with the
# same build: build/gtk-root's gtkbench (three times) and gedit's start-up
# to its window (twice), through musl's loader and the tree's libraries on
# the host's Xvfb, each started by build/user/stopwatch, as
# tests/smoke/keys/gtk-bench.keys does on Burrow. Prints the same lines
# (gtkbench: ..., xfocus: gedit up-ms N) that gtk-budgets.py reads.
# Never writes outside a temporary directory it removes.
# Usage: tests/smoke/gtk-bench-host.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
G="$B/gtk-root"
for t in Xvfb xdotool; do command -v $t >/dev/null || { echo "GTK BENCH HOST FAIL: $t is not installed"; exit 1; }; done
WORK="$(mktemp -d /tmp/burrow-gtk-bench.XXXXXX)"
D=:58
Xvfb $D -screen 0 1024x768x24 > "$WORK/xvfb.log" 2>&1 &
XV=$!
trap 'kill $XV 2> /dev/null; rm -rf "$WORK"' EXIT
for _ in $(seq 50); do DISPLAY=$D xdotool getdisplaygeometry > /dev/null 2>&1 && break; sleep 0.1; done
sed "s|/opt/gtk/share/fonts|$G/share/fonts|" "$G/etc/fonts/fonts.conf" > "$WORK/fonts.conf"
genv() { # exec: in the background $! is then the program itself
  exec env -i HOME="$WORK" DISPLAY=$D LD_LIBRARY_PATH="$G/lib:$G/lib/gedit" XDG_DATA_DIRS="$G/share" GSETTINGS_BACKEND=memory \
    NO_AT_BRIDGE=1 GDK_BACKEND=x11 FONTCONFIG_FILE="$WORK/fonts.conf" "$@"
}
for _ in 1 2 3; do (genv "$B/user/stopwatch" "$G/bin/gtkbench"); done
echo "a line" > "$WORK/b.txt"
for _ in 1 2; do
  t0=$(date +%s%N)
  genv "$G/bin/gedit" --standalone "$WORK/b.txt" > "$WORK/gedit.log" 2>&1 &
  pid=$!
  until DISPLAY=$D xdotool search --onlyvisible --class gedit > /dev/null 2>&1; do sleep 0.02; done
  echo "xfocus: gedit up-ms $(( ($(date +%s%N) - t0) / 1000000 ))"
  kill $pid; wait $pid 2> /dev/null || true
  while DISPLAY=$D xdotool search --onlyvisible --class gedit > /dev/null 2>&1; do sleep 0.1; done # the window gone too
done
echo "gtkbench: host done"
