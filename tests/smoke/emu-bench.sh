#!/usr/bin/env bash
# emu-bench.sh - what the emulators cost on Burrow (W40-S10, make emu-bench):
# Chocolate Doom's timedemo of demo1 (frames a second), glxgears on
# llvmpipe (its last rate after 22 s), and DOSBox Staging running
# tests/emu/dos/spin.asm on its dynamic core at cycles=max (blocks of
# emulated work in 2 s), first from build/emu-root on the host's Xvfb
# through musl's loader, then the same builds in dwm on <img> (go-dev.img
# with the X and EMUDATA disks, keys/emu-bench.keys);
# tests/smoke/emu-budgets.py compares them per accel. Not in make test.
# Never writes outside build/ (or SMOKE_OUT) and a temporary directory it
# removes.
# Usage: tests/smoke/emu-bench.sh <build-dir> <img> <accel>
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S10).
set -euo pipefail
B="$(cd "$1" && pwd)" IMG="$2" ACCEL_NAME="${3:-tcg}"
W="${SMOKE_OUT:-$B}"
E="$B/emu-root"
G="$E/share/games/doom"
T="$(mktemp -d /tmp/burrow-emu-bench.XXXXXX)"
D=:55
Xvfb $D -screen 0 1024x768x24 > /dev/null 2>&1 &
XV=$!
trap 'kill $XV 2> /dev/null; rm -rf "$T"' EXIT
sleep 1
host() { (cd "$T" && env -i PATH=/usr/bin:/bin HOME="$T" DISPLAY=$D LD_LIBRARY_PATH="$E/lib" SDL_AUDIODRIVER=dummy \
  MESA_SHADER_CACHE_DIR="$T/mesa" XDG_CONFIG_HOME="$T/config" /lib/ld-musl-x86_64.so.1 "$@"); }
H="$W/emu-bench-host.log"
host "$E/bin/chocolate-doom" -iwad "$G/freedoom1.wad" -config "$G/default.cfg" -extraconfig "$G/chocolate-doom.cfg" \
  -nogui -timedemo demo1 2>&1 | grep -a "timed " > "$H" || true
(host "$E/bin/glxgears" > "$T/gears.log" 2>&1 & p=$!; sleep 22; kill $p) || true
grep -a "frames in" "$T/gears.log" >> "$H" || true
mkdir -p "$T/dos"
cp "$E/share/dos/spin.com" "$T/dos/"
host "$E/bin/dosbox" --noprimaryconf --nolocalconf --conf "$E/share/dos/dosbox.conf" --set core=dynamic --set cycles=max \
  -c "mount c $T/dos" -c c: -c spin -c exit > /dev/null 2>&1 || true
cat "$T/dos/SPIN.TXT" >> "$H" 2> /dev/null || true
cat "$H"
tests/smoke/smoke.sh "$IMG" tests/smoke/expect/emu-bench.txt 400 tests/smoke/keys/emu-bench.keys
python3 tests/smoke/emu-budgets.py "$H" "$W/smoke-emu-bench.log" "$ACCEL_NAME"
