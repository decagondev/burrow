#!/usr/bin/env bash
# census-rdp.sh - W49-S01: which system calls do FreeRDP's clients make?
# FreeRDP's shadow server (build/emu-root's freerdp-shadow-cli, the host's
# test server, not traced: it never runs on Burrow) shares an Xvfb of its
# own with an xterm-free picture (xsetroot's colour) behind NLA with a test
# user in a SAM file and a certificate it makes; xfreerdp and then
# sdl-freerdp (SDL's X11 driver), on a second Xvfb under strace -f through
# musl's loader with the tree's libraries, log in, take typed keys and a
# click, and are closed. Compares the names of their own calls
# (census-own.py: programs under build/emu-root) with
# tests/regression/census-rdp.txt:
#
#   new name   -> FAIL: add it to census-rdp.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusRdp checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes. The
# servers listen on the host's loopback only.
# Usage: tests/regression/census-rdp.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
E="$B/emu-root"
EXPECT="tests/regression/census-rdp.txt"
for t in strace Xvfb xdotool; do command -v $t >/dev/null || { echo "RDP CENSUS FAIL: $t is not installed"; exit 1; }; done
[ -x "$E/bin/xfreerdp" ] || { echo "RDP CENSUS SKIP (make rdp builds it)"; exit 0; }
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "RDP CENSUS FAIL: no musl loader on the host (musl-tools)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-rdp-census.XXXXXX)"
SD=:61 CD=:62 PORT=${RDP_CENSUS_PORT:-33891}
LIBS="$E/lib"
Xvfb $SD -screen 0 800x600x24 > "$WORK/xvfb-server.log" 2>&1 &
XS=$!
Xvfb $CD -screen 0 1024x768x24 > "$WORK/xvfb-client.log" 2>&1 &
XC=$!
SRV=""
trap 'kill $XS $XC $SRV 2> /dev/null; rm -rf "$WORK"' EXIT
for d in $SD $CD; do
  for _ in $(seq 50); do DISPLAY=$d xdotool getdisplaygeometry > /dev/null 2>&1 && break; sleep 0.1; done
done

# The test user: winpr-hash prints its SAM line.
env LD_LIBRARY_PATH="$LIBS" "$E/bin/winpr-hash" -u burrow -p rdp-census -f sam > "$WORK/sam" ||
  { echo "RDP CENSUS FAIL: winpr-hash made no SAM line"; exit 1; }
mkdir -p "$WORK/home"
env -i PATH=/usr/bin:/bin HOME="$WORK/home" DISPLAY=$SD LD_LIBRARY_PATH="$LIBS" \
  "$E/bin/freerdp-shadow-cli" /bind-address:127.0.0.1 /port:$PORT /sam-file:"$WORK/sam" /sec:nla \
  > "$WORK/server.log" 2>&1 &
SRV=$!
for _ in $(seq 100); do (exec 3<> /dev/tcp/127.0.0.1/$PORT) 2> /dev/null && break; sleep 0.1; done
(exec 3<> /dev/tcp/127.0.0.1/$PORT) 2> /dev/null || { echo "RDP CENSUS FAIL: the shadow server did not listen:"; cat "$WORK/server.log"; exit 1; }

# run <name> <program> [arguments]: log in, type, click, close.
run() {
  local name=$1
  shift
  env -i PATH=/usr/bin:/bin HOME="$WORK/home" DISPLAY=$CD LD_LIBRARY_PATH="$LIBS" SDL_VIDEODRIVER=x11 \
    strace -f -qq -o "$B/census-rdp-$name.strace" "$@" /v:127.0.0.1:$PORT /u:burrow /p:rdp-census /sec:nla \
    /cert:ignore /size:800x600 /log-level:INFO > "$B/census-rdp-$name.out" 2>&1 &
  local pid=$! w=""
  for _ in $(seq 150); do
    w=$(DISPLAY=$CD xdotool search --name "FreeRDP|127.0.0.1" 2> /dev/null | head -1 || true)
    [ -n "$w" ] || w=$(DISPLAY=$CD xdotool search --class "freerdp" 2> /dev/null | head -1 || true)
    [ -n "$w" ] && break
    sleep 0.2
  done
  [ -n "$w" ] || { echo "RDP CENSUS FAIL: $name showed no window:"; tail -20 "$B/census-rdp-$name.out"; exit 1; }
  sleep 3 # the session's first picture
  DISPLAY=$CD xdotool windowfocus --sync "$w" type --delay 50 "burrow" 2> /dev/null || true
  DISPLAY=$CD xdotool mousemove --window "$w" 200 150 click 1 sleep 2 2> /dev/null || true
  DISPLAY=$CD xdotool windowclose "$w" 2> /dev/null || kill "$pid"
  # the client's log is stdio's, written when it exits: wait for the client
  # itself (by its path), not only for strace
  for _ in $(seq 100); do pgrep -f "^$1 /v:" > /dev/null || break; sleep 0.1; done
  pkill -TERM -f "^$1 /v:" 2> /dev/null || true
  for _ in $(seq 50); do pgrep -f "^$1 /v:" > /dev/null || break; sleep 0.1; done
  pkill -KILL -f "census-rdp-$name.strace" 2> /dev/null || true
  wait "$pid" 2> /dev/null || true
  echo "rdp census: $name ran ($(grep -c . "$B/census-rdp-$name.strace") strace lines)"
  python3 tests/regression/census-own.py "$B/census-rdp-$name.strace" "$E/" >> "$B/census-rdp.seen.all"
}
: > "$B/census-rdp.seen.all"
run xfreerdp "$E/bin/xfreerdp"
run sdl-freerdp "$E/bin/sdl-freerdp"
# Both must have got past NLA to the session: the framebuffer is made after
# the server's capabilities (the server's own log is cut when it is killed).
cp "$WORK/server.log" "$B/census-rdp-server.log"
for c in xfreerdp sdl-freerdp; do
  grep -q "Remote framebuffer format" "$B/census-rdp-$c.out" || { echo "RDP CENSUS FAIL: $c never reached a session:"; tail -20 "$B/census-rdp-$c.out"; exit 1; }
done

sort -u "$B/census-rdp.seen.all" > "$B/census-rdp.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-rdp.expected"
new=$(comm -23 "$B/census-rdp.seen" "$B/census-rdp.expected")
gone=$(comm -13 "$B/census-rdp.seen" "$B/census-rdp.expected")
if [ -n "$gone" ]; then echo "rdp census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "RDP CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "RDP CENSUS PASS ($(wc -l < "$B/census-rdp.seen") syscalls; kernel/proc's TestCensusRdp checks each is served)"
