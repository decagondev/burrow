#!/usr/bin/env bash
# sdl-games.sh - SDL's first users on Burrow (W40-S04): Chocolate Doom 3.1.1
# (SDL2, SDL2_mixer, SDL2_net; Freedoom's WAD as W11's Doom has it; its
# music by its own OPL emulation through SDL's audio) and OpenTyrian 2.1
# with Tyrian 2.1's freeware data, cross-built for musl with W30's GCC
# against the SDL of make sdl (scripts/sdl.sh's staging tree), into <out>,
# the tree for /opt/emu (bin/, share/games/). Downloads go once into
# $EMU_CACHE/dl (~/.cache/burrow-emu) and are refused unless their sha256
# matches the pin (as first downloaded on 2026-11-29; Chocolate Doom
# publishes no source tarball, so GitHub's archive of its tag). Never run
# inside make test.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S04), PORTING.md.
#
# Usage: scripts/sdl-games.sh <out-dir> <freedoom1.wad>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: sdl-games.sh <out-dir> <freedoom1.wad>}" && cd "$1" && pwd)"
WAD="${2:?usage: sdl-games.sh <out-dir> <freedoom1.wad>}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"

SOURCES="
chocolate-doom-3.1.1.tar.gz 1edcc41254bdc194beb0d33e267fae306556c4d24110a1d3d3f865717f25da23 https://github.com/chocolate-doom/chocolate-doom/archive/refs/tags/chocolate-doom-3.1.1.tar.gz
v2.1.20221123.tar.gz e0e8a8b0d61de10a3a65789ace9ea8e8c5d8dc67f3e423d2c852d64da38aeeb9 https://github.com/opentyrian/opentyrian/archive/refs/tags/v2.1.20221123.tar.gz
tyrian21.zip 7790d09a2a3addcd33c66ef063d5900eb81cc9c342f4807eb8356364dd1d9277 https://camanis.net/tyrian/tyrian21.zip
"

fail() { echo "sdl-games: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libSDL2.so" ] || { echo "sdl-games: no SDL in $STAGE (make sdl first)"; exit 1; }
[ -f "$WAD" ] || { echo "sdl-games: no $WAD (make doom fetches Freedoom)"; exit 1; }
while read -r file sum url; do
  [ -n "$file" ] || continue
  src="$CACHE/dl/$file"
  if [ ! -f "$src" ]; then
    echo "sdl-games: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "sdl-games: $file does not match the pinned sha256"; exit 1; }
done <<< "$SOURCES"
for fd in chocolate-doom-3.1.1.tar.gz:chocolate-doom-chocolate-doom-3.1.1 v2.1.20221123.tar.gz:opentyrian-2.1.20221123; do
  [ -d "$CACHE/src/${fd#*:}" ] || tar -xzf "$CACHE/dl/${fd%%:*}" -C "$CACHE/src" --no-same-owner
done

. "$ROOT/scripts/emu-build.sh"
L="$STAGE$P/lib"

# Chocolate Doom: its CMake build has no install target, so Doom and its
# setup program are taken from the build tree; no libsamplerate, libpng or
# FluidSynth (OPL music is its own).
if [ ! -f "$CACHE/stamp/emu-chocolate-doom" ]; then
  b="$CACHE/build/emu-chocolate-doom" log="$CACHE/build/emu-chocolate-doom.log"
  rm -rf "$b"
  cmake -S "$CACHE/src/chocolate-doom-chocolate-doom-3.1.1" -B "$b" -G Ninja -DCMAKE_TOOLCHAIN_FILE="$TOOLCHAIN" \
    -DCMAKE_BUILD_TYPE=Release -DENABLE_SDL2_NET=ON -DENABLE_SDL2_MIXER=ON -DCMAKE_DISABLE_FIND_PACKAGE_SampleRate=ON \
    -DCMAKE_DISABLE_FIND_PACKAGE_PNG=ON -DCMAKE_DISABLE_FIND_PACKAGE_FluidSynth=ON > "$log" 2>&1 || fail "chocolate-doom configure" "$log"
  ninja -C "$b" -j"$JOBS" chocolate-doom chocolate-setup >> "$log" 2>&1 || fail "chocolate-doom build" "$log"
  mkdir -p "$STAGE$P/bin"
  cp "$b/src/chocolate-doom" "$STAGE$P/bin/" && cp "$b/src/chocolate-setup" "$STAGE$P/bin/chocolate-doom-setup"
  touch "$CACHE/stamp/emu-chocolate-doom" && echo "emu: chocolate-doom"
fi

# OpenTyrian: its own Makefile, SDL's flags by hand (sdl2.pc's rpath names
# the staging tree), its data under /opt/emu/share/games/tyrian.
if [ ! -f "$CACHE/stamp/emu-opentyrian" ]; then
  b="$CACHE/build/emu-opentyrian" && rm -rf "$b" && cp -R "$CACHE/src/opentyrian-2.1.20221123" "$b"
  make -C "$b" -j"$JOBS" CC="$T-gcc" PKG_CONFIG=pkg-config TYRIAN_DIR=$P/share/games/tyrian \
    SDL_LDFLAGS="-L$L -Wl,-rpath,$P/lib -Wl,-rpath-link,$L" > "$b/make.log" 2>&1 || fail opentyrian "$b/make.log"
  mkdir -p "$STAGE$P/bin" && cp "$b/opentyrian" "$STAGE$P/bin/"
  touch "$CACHE/stamp/emu-opentyrian" && echo "emu: opentyrian"
fi

# The tree: the two games, Freedoom, Tyrian's data (its documents and DOS
# programs left out), a Doom config with OPL music.
mkdir -p "$OUT/bin" "$OUT/share/games/doom" "$OUT/share/games/tyrian"
cp "$STAGE$P/bin/chocolate-doom" "$STAGE$P/bin/chocolate-doom-setup" "$STAGE$P/bin/opentyrian" "$OUT/bin/"
"$T-strip" --strip-unneeded "$OUT/bin/chocolate-doom" "$OUT/bin/chocolate-doom-setup" "$OUT/bin/opentyrian"
cp "$WAD" "$OUT/share/games/doom/freedoom1.wad"
cp "$ROOT/user/emu/doom/default.cfg" "$ROOT/user/emu/doom/chocolate-doom.cfg" "$OUT/share/games/doom/"
install -m 755 "$ROOT/user/emu/doom/cdoom" "$ROOT/user/emu/tyrian" "$OUT/bin/"
python3 - "$CACHE/dl/tyrian21.zip" "$OUT/share/games/tyrian" <<'EOF'
import os, sys, zipfile
z = zipfile.ZipFile(sys.argv[1])
for i in z.infolist():
    name = os.path.basename(i.filename)
    if not name or name.lower().endswith(('.exe', '.doc', '.ovl', '.diz', '.txt')):
        continue
    with open(os.path.join(sys.argv[2], name.lower()), 'wb') as f:
        f.write(z.read(i))
EOF
echo "sdl-games: $(du -sm "$OUT/share/games" | cut -f1) MiB of game data in $OUT/share/games"
