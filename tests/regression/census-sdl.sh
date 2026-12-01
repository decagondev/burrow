#!/usr/bin/env bash
# census-sdl.sh - W40-S01: which system calls do SDL2 programs make? Runs
# build/emu-root's sdltest (a key, a click, q) and SDL's testsprite2 (a few
# seconds of sprites, then a polite close), and since W40-S04 Chocolate
# Doom (E1M1) and OpenTyrian (its title) when built, since W40-S05 glxgears
# and sdltest through SDL's OpenGL renderer on Mesa, since W40-S06 DOSBox
# Staging (the dynamic core: sbtone, FreeDOS's TREE and MEM, then its exit),
# since W40-S07 ScummVM (Beneath a Steel Sky and Flight of the Amazon Queen),
# since W40-S08 Amiberry (an A1200 booting AROS, interpreted and on the JIT),
# since W40-S09 86Box (FreeDOS on the Xi 8088, and on the Pentium on its
# dynamic recompiler; only with the user's own ROMs in $USER_ROMS/pc),
# on the host's Xvfb under strace -f, through musl's loader with the tree's libraries, as burrow
# would run them. The host has no OSS device, so SDL's audio runs on its
# disk driver into a file (its thread and timing calls); /dev/dsp's own
# calls are Doom's (W22). Compares the names of their own calls
# (census-own.py: programs under build/emu-root) with
# tests/regression/census-sdl.txt:
#
#   new name   -> FAIL: add it to census-sdl.txt with its Linux number, and
#                 either implement it in kernel/proc or name the slice that
#                 will (kernel/proc's TestCensusSdl checks the file)
#   name gone  -> fine (reported, not a failure)
#
# Never writes outside build/ and a temporary directory it removes.
# Usage: tests/regression/census-sdl.sh [build-dir]
set -euo pipefail
B="$(cd "${1:-build}" && pwd)"
E="$B/emu-root"
EXPECT="tests/regression/census-sdl.txt"
for t in strace Xvfb xdotool; do command -v $t >/dev/null || { echo "SDL CENSUS FAIL: $t is not installed"; exit 1; }; done
[ -x "$E/bin/sdltest" ] || { echo "SDL CENSUS SKIP (make sdl builds it)"; exit 0; }
[ -e /lib/ld-musl-x86_64.so.1 ] || { echo "SDL CENSUS FAIL: no musl loader on the host (musl-tools)"; exit 1; }
WORK="$(mktemp -d /tmp/burrow-sdl-census.XXXXXX)"
D=:58
Xvfb $D -screen 0 1024x768x24 > "$WORK/xvfb.log" 2>&1 &
XV=$!
trap 'kill $XV 2> /dev/null; rm -rf "$WORK"' EXIT
for _ in $(seq 50); do DISPLAY=$D xdotool getdisplaygeometry > /dev/null 2>&1 && break; sleep 0.1; done

# run <name> <window class> <program and arguments>: start it, drive it, close it.
run() {
  local name=$1 title=$2
  shift 2
  (cd "$E/share/sdl-tests" && env -i PATH=/usr/bin:/bin HOME="$WORK" DISPLAY=$D LD_LIBRARY_PATH="$E/lib" ${RUN_ENV:-} \
    SDL_AUDIODRIVER=disk SDL_DISKAUDIOFILE="$WORK/audio.raw" strace -f -qq -o "$B/census-sdl-$name.strace" "$@") \
    > "$B/census-sdl-$name.out" 2>&1 &
  local pid=$!
  local w=""
  for _ in $(seq 100); do
    w=$(DISPLAY=$D xdotool search --class "^$title$" 2> /dev/null | head -1 || true)
    [ -n "$w" ] || w=$(DISPLAY=$D xdotool search --name "^$title$" 2> /dev/null | head -1 || true) # glxgears has no class
    [ -n "$w" ] && break
    sleep 0.2
  done
  [ -n "$w" ] || { echo "SDL CENSUS FAIL: $name showed no window:"; cat "$B/census-sdl-$name.out"; exit 1; }
  if [ "$name" = sdltest ]; then
    sleep 1 # the window can be found before it is mapped (SetInputFocus: BadMatch)
    DISPLAY=$D xdotool windowfocus --sync "$w" sleep 2 key Right mousemove --window "$w" 300 200 click 1 sleep 1 key q
  elif [ "$name" = dosbox ]; then
    # DOSBox leaves by its own -c exit (a window destroyed under it ends in
    # SIGSEGV at its exit, on Linux too)
    for _ in $(seq 600); do kill -0 "$pid" 2> /dev/null || break; sleep 0.2; done
  else
    sleep "${WAIT_S:-5}" # WAIT_S: a slower start (ScummVM under strace)
    DISPLAY=$D xdotool windowclose "$w" 2> /dev/null || kill "$pid"
    sleep 1
    kill -0 "$pid" 2> /dev/null && kill "$pid" # Doom asks before it quits
  fi
  for _ in $(seq 50); do kill -0 "$pid" 2> /dev/null || break; sleep 0.1; done
  # W40-S05: a program drawing through OpenGL under strace can outlive its
  # close for minutes; $pid is only the subshell, so the tracer goes by name
  pkill -KILL -f "census-sdl-$name.strace" 2> /dev/null || true
  kill "$pid" 2> /dev/null || true
  wait "$pid" 2> /dev/null || true
  echo "sdl census: $name ran ($(grep -c . "$B/census-sdl-$name.strace") strace lines)"
  python3 tests/regression/census-own.py "$B/census-sdl-$name.strace" "$E/" >> "$B/census-sdl.seen.all"
}
: > "$B/census-sdl.seen.all"
run sdltest sdltest "$E/bin/sdltest"
for want in "video x11" "key Right" "click 300 200" "tone done" "bye"; do
  grep -q "sdltest: $want" "$B/census-sdl-sdltest.out" || { echo "SDL CENSUS FAIL: sdltest never said '$want':"; cat "$B/census-sdl-sdltest.out"; exit 1; }
done
run testsprite2 testsprite2 "$E/share/sdl-tests/testsprite2"
if [ -x "$E/bin/chocolate-doom" ]; then # W40-S04: the SDL games, when make sdl-games built them
  G="$E/share/games"
  run chocolate-doom chocolate-doom "$E/bin/chocolate-doom" -iwad "$G/doom/freedoom1.wad" -config "$G/doom/default.cfg" \
    -extraconfig "$G/doom/chocolate-doom.cfg" -warp 1 1
  run opentyrian opentyrian "$E/bin/opentyrian" -t "$G/tyrian"
fi
if [ -x "$E/bin/glxgears" ]; then # W40-S05: OpenGL in software, when make mesa built it
  run glxgears glxgears "$E/bin/glxgears"
  run sdltest-gl sdltest env SDLTEST_GL=1 "$E/bin/sdltest"
  grep -q "sdltest: renderer opengl" "$B/census-sdl-sdltest-gl.out" || { echo "SDL CENSUS FAIL: sdltest drew no OpenGL:"; cat "$B/census-sdl-sdltest-gl.out"; exit 1; }
fi
if [ -x "$E/bin/dosbox" ]; then # W40-S06: DOSBox Staging, when make dosbox built it
  mkdir -p "$WORK/dos" "$WORK/dosbox-config"
  cp "$E"/share/dos/*.com "$E"/share/dos/freedos/* "$WORK/dos/"
  run dosbox org.dosbox_staging.dosbox_staging env XDG_CONFIG_HOME="$WORK/dosbox-config" "$E/bin/dosbox" --noprimaryconf     --nolocalconf --conf "$E/share/dos/dosbox.conf" --set core=dynamic -c "mount c $WORK/dos" -c c: -c sbtone     -c "tree /f > tree.txt" -c "mem > mem.txt" -c exit
  grep -q "Directory PATH listing" "$WORK/dos/TREE.TXT" || { echo "SDL CENSUS FAIL: DOSBox ran no TREE:"; tail -20 "$B/census-sdl-dosbox.out"; exit 1; }
fi
if [ -x "$E/bin/scummvm" ]; then # W40-S07: ScummVM and its two freeware games, when make scummvm built them
  mkdir -p "$WORK/scummvm"
  sed "s|@SAVES@|$WORK/scummvm|; s|/opt/emu|$E|g" "$E/share/games/scummvm.ini" > "$WORK/scummvm.ini"
  for g in sky queen; do
    WAIT_S=15 run scummvm-$g scummvm "$E/bin/scummvm" --config="$WORK/scummvm.ini" $g
    f=sky.dsk; [ $g = sky ] || f=queen.1 # its output is buffered, and it may be killed: its game's data file read
    grep -q "$f" "$B/census-sdl-scummvm-$g.strace" || { echo "SDL CENSUS FAIL: ScummVM did not start $g:"; tail -20 "$B/census-sdl-scummvm-$g.out"; exit 1; }
  done
fi
if [ -x "$E/bin/amiberry" ]; then # W40-S08: Amiberry booting AROS, when make amiberry built it
  mkdir -p "$WORK/amiberry/conf" "$WORK/.local/share/amiberry/whdboot" # with no whdboot Amiberry fetches WHDLoad with wget
  for c in a1200 a1200-jit; do
    sed "s|/opt/emu|$E|g" "$E/share/amiga/$c.uae" > "$WORK/amiberry/conf/$c.uae"
    RUN_ENV="AMIBERRY_HOME_DIR=$WORK/amiberry AMIBERRY_CONFIG_DIR=$WORK/amiberry/conf AMIBERRY_DATA_DIR=$E/share/amiberry/data"       WAIT_S=60 run amiberry-$c amiberry "$E/bin/amiberry" -G -f "$WORK/amiberry/conf/$c.uae"
    grep -q "S/Startup-Sequence" "$B/census-sdl-amiberry-$c.strace" || { echo "SDL CENSUS FAIL: Amiberry did not boot AROS ($c):"; tail -20 "$B/census-sdl-amiberry-$c.out"; exit 1; }
  done
fi
UR="${USER_ROMS:-$HOME/.cache/burrow-emu/roms}"
if [ -x "$E/bin/86Box" ] && [ -f "$UR/pc/video/vga/ibm_vga.bin" ]; then # W40-S09: 86Box, with the user's own ROMs
  for m in xi8088 pentium; do
    V="$WORK/86box-$m"
    mkdir -p "$V/nvr"
    cp "$E/share/pc/$m.cfg" "$V/86box.cfg"
    for f in $(sed -n 's/^fdd_[0-9]*_fn = //p' "$E/share/pc/$m.cfg"); do cp "$E/share/pc/$f" "$V/"; done
    [ ! -d "$UR/nvr/$m" ] || cp "$UR/nvr/$m"/* "$V/nvr/"
    WAIT_S=45 run 86box-$m 86Box "$E/bin/86Box" -P "$V" -R "$E/share/pc/roms" -R "$UR/pc" -N
    grep -q "freedos" "$B/census-sdl-86box-$m.strace" || { echo "SDL CENSUS FAIL: 86Box did not open its floppy ($m):"; tail -20 "$B/census-sdl-86box-$m.out"; exit 1; }
  done
else
  echo "sdl census: 86Box skipped (make 86box, and ibm_vga.bin in $UR/pc/video/vga)"
fi
sort -u "$B/census-sdl.seen.all" > "$B/census-sdl.seen"
grep -v '^#' "$EXPECT" | awk 'NF {print $1}' | sort -u > "$B/census-sdl.expected"
new=$(comm -23 "$B/census-sdl.seen" "$B/census-sdl.expected")
gone=$(comm -13 "$B/census-sdl.seen" "$B/census-sdl.expected")
if [ -n "$gone" ]; then echo "sdl census: no longer used: $(echo $gone)"; fi
if [ -n "$new" ]; then
  echo "SDL CENSUS FAIL: new syscalls: $(echo $new)"
  echo "  add them to $EXPECT with their numbers (and implement them or name the slice)"
  exit 1
fi
echo "SDL CENSUS PASS ($(wc -l < "$B/census-sdl.seen") syscalls; kernel/proc's TestCensusSdl checks each is served)"
