#!/usr/bin/env bash
# scummvm.sh - ScummVM on Burrow (W40-S07): ScummVM 2026.4.0 by its own
# configure against make sdl's SDL2 (and freetype, libpng, zlib), with
# libvorbis added for games whose sound is Ogg Vorbis; MP3, FLAC, MIDI
# synthesizers (FluidSynth, Munt), networking, text to speech and the cloud
# left out. Only the engines the freeware games need are built in: sky
# (Beneath a Steel Sky) and queen (Flight of the Amazon Queen). The games
# are Revolution's and the authors' freeware releases from scummvm.org:
# Beneath a Steel Sky's CD version 1.2 (speech uncompressed in sky.dsk) and
# Flight of the Amazon Queen's floppy release (its talkies' speech is MP3).
# Cross-built with W30's GCC into <out>, the tree for /opt/emu: bin/scummvm,
# share/scummvm (themes, engine data), share/games/{sky,queen}. Downloads go
# once into $EMU_CACHE/dl (~/.cache/burrow-emu) and are refused unless their
# sha256 matches the pin (as first downloaded on 2026-11-30). Never run
# inside make test.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S07), PORTING.md.
#
# Usage: scripts/scummvm.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: scummvm.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"

# file sha256 url directory-it-unpacks-to
SOURCES="
scummvm-2026.4.0.tar.xz cd660b34104da7f85ed0a11b7c6c2320c629bb87ee297935711ebc1e09731f12 https://downloads.scummvm.org/frs/scummvm/2026.4.0/scummvm-2026.4.0.tar.xz scummvm-2026.4.0
libvorbis-1.3.7.tar.xz b33cc4934322bcbf6efcbacf49e3ca01aadbea4114ec9589d1b1e9d20f72954b https://downloads.xiph.org/releases/vorbis/libvorbis-1.3.7.tar.xz libvorbis-1.3.7
bass-cd-1.2.zip 53209b9400eab6fd7fa71518b2f357c8de75cfeaa5ba57024575ab79cc974593 https://downloads.scummvm.org/frs/extras/Beneath%20a%20Steel%20Sky/bass-cd-1.2.zip -
FOTAQ_Floppy.zip 2e59de85f708cdb32bf85c85b394ac091c05f7647e856b71f5b3ae73fde761e0 https://downloads.scummvm.org/frs/extras/Flight%20of%20the%20Amazon%20Queen/FOTAQ_Floppy.zip -
"

fail() { echo "scummvm: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libSDL2.so" ] || { echo "scummvm: no SDL in $STAGE (make sdl first)"; exit 1; }
while read -r file sum url dir; do
  [ -n "$file" ] || continue
  src="$CACHE/dl/$file"
  if [ ! -f "$src" ]; then
    echo "scummvm: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "scummvm: $file does not match the pinned sha256"; exit 1; }
  [ "$dir" = - ] || [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner 2> /dev/null
done <<< "$SOURCES"

. "$ROOT/scripts/emu-build.sh"
auto vorbis libvorbis-1.3.7 --disable-docs --disable-examples --disable-oggtest

# ScummVM's configure finds SDL through an sdl2-config on PATH: one that
# asks pkg-config, which looks in $STAGE.
W="$CACHE/build/scummvm-bin"
mkdir -p "$W"
printf '#!/bin/sh\nfor a; do case "$a" in\n--version) pkg-config --modversion sdl2;;\n--cflags) pkg-config --cflags sdl2;;\n--libs|--static-libs) pkg-config --libs sdl2;;\n--prefix) echo %s;;\nesac; done\n' "$STAGE$P" > "$W/sdl2-config"
chmod +x "$W/sdl2-config"
S="$CACHE/src/scummvm-2026.4.0"
if [ ! -f "$CACHE/stamp/emu-scummvm" ]; then
  b="$CACHE/build/emu-scummvm" log="$CACHE/build/emu-scummvm.log"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && PATH="$W:$PATH" "$S/configure" --host=x86_64-linux-musl --prefix=$P --backend=sdl --enable-release \
    --disable-debug --enable-optimizations --disable-all-engines --enable-engine=sky,queen --disable-detection-full \
    --enable-vorbis --disable-tremor --disable-mad --disable-flac --disable-fluidsynth --disable-fluidlite \
    --disable-mt32emu --disable-timidity --disable-seq-midi --disable-alsa --disable-sndio --disable-sdlnet \
    --disable-libcurl --disable-cloud --disable-tts --disable-gtk --disable-discord --disable-fribidi \
    --disable-jpeg --disable-gif --disable-theoradec --disable-faad --disable-mpeg2 --disable-a52 \
    --disable-updates --disable-eventrecorder --disable-readline --disable-lua > configure.log 2>&1) \
    || fail "scummvm configure" "$b/configure.log"
  make -C "$b" -j"$JOBS" > "$b/make.log" 2>&1 || fail "scummvm build" "$b/make.log"
  make -C "$b" install DESTDIR="$STAGE" > "$b/install.log" 2>&1 || fail "scummvm install" "$b/install.log"
  touch "$CACHE/stamp/emu-scummvm" && echo "emu: scummvm"
fi

# The tree: scummvm, its data (the themes, sky.cpt and queen.tbl among the
# engine data), libvorbis, the games, the launcher's configuration.
mkdir -p "$OUT/bin" "$OUT/lib" "$OUT/share/games/sky" "$OUT/share/games/queen"
cp "$STAGE$P/bin/scummvm" "$OUT/bin/" && "$T-strip" --strip-unneeded "$OUT/bin/scummvm"
rm -rf "$OUT/share/scummvm" && cp -R "$STAGE$P/share/scummvm" "$OUT/share/"
rm -f "$OUT/share/scummvm/fonts-cjk.dat" # 37 MiB of fonts for Chinese, Japanese and Korean games
cp -P "$L"/libvorbis.so* "$L"/libvorbisfile.so* "$OUT/lib/"
python3 - "$OUT/share/games" "$CACHE/dl/bass-cd-1.2.zip" sky "$CACHE/dl/FOTAQ_Floppy.zip" queen <<'EOF'
import os, sys, zipfile
out = sys.argv[1]
for f, d in zip(sys.argv[2::2], sys.argv[3::2]):
    z = zipfile.ZipFile(f)
    for i in z.infolist():
        if not i.is_dir():
            with open(os.path.join(out, d, os.path.basename(i.filename)), 'wb') as o:
                o.write(z.read(i))
EOF
install -m 644 "$ROOT/user/emu/scummvm/scummvm.ini" "$OUT/share/games/"
install -m 755 "$ROOT/user/emu/scummvm/scummvm-run" "$OUT/bin/"
echo "scummvm: $(du -sm "$OUT/bin/scummvm" | cut -f1) MiB scummvm, $(du -sm "$OUT/share/games" | cut -f1) MiB of games"
