#!/usr/bin/env bash
# dosbox.sh - DOSBox Staging on Burrow (W40-S06): DOSBox Staging 0.83.1
# with its CMake build (0.83's meson files are stale: a shader directory
# that is gone, midi_synth.cpp missing) against make sdl's SDL2, SDL2_image
# and SDL2_net and make mesa's libGL, and the libraries it needs that W40
# has not built yet: asio's headers, iir1, libogg, opus, opusfile,
# speexdsp, zlib-ng and FluidSynth (its CMake links FluidSynth always; no
# glib, no drivers). Munt, slirp and ALSA are left out. Its CMake is
# patched to make ALSA and Munt optional, and its dynamic core keeps
# per-page W^X and maps its code cache writable only
# (user/emu/patches/dosbox-*.patch). FreeDOS 1.4's TREE and
# MEM packages and tests/emu/dos's programs (assembled by the Makefile) go
# into share/dos. Cross-built with W30's GCC into <out>, the tree for
# /opt/emu. Downloads go once into $EMU_CACHE/dl (~/.cache/burrow-emu) and
# are refused unless their sha256 matches the pin (as first downloaded on
# 2026-11-30; DOSBox Staging and iir1 as GitHub's archives of their tags).
# Never run inside make test.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S06), PORTING.md.
#
# Usage: scripts/dosbox.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: dosbox.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"

# file sha256 url directory-it-unpacks-to
SOURCES="
dosbox-staging-0.83.1.tar.gz 14c3703369e56125a425aea8ebb1a425823df58f9769f3e48b1b8ebbf2c6cf09 https://github.com/dosbox-staging/dosbox-staging/archive/refs/tags/v0.83.1.tar.gz dosbox-staging-0.83.1
asio-1.30.2.tar.bz2 9f12cef05c0477eace9c68ccabd19f9e3a04b875d4768c323714cbd3a5fa3c2b https://downloads.sourceforge.net/project/asio/asio/1.30.2%20%28Stable%29/asio-1.30.2.tar.bz2 asio-1.30.2
iir1-1.9.5.tar.gz beb16142e08e5f68010c6e5014dea2276ea49b71a258439eff09c5ee3f781d88 https://github.com/berndporr/iir1/archive/refs/tags/1.9.5.tar.gz iir1-1.9.5
libogg-1.3.6.tar.xz 5c8253428e181840cd20d41f3ca16557a9cc04bad4a3d04cce84808677fa1061 https://downloads.xiph.org/releases/ogg/libogg-1.3.6.tar.xz libogg-1.3.6
opus-1.5.2.tar.gz 65c1d2f78b9f2fb20082c38cbe47c951ad5839345876e46941612ee87f9a7ce1 https://downloads.xiph.org/releases/opus/opus-1.5.2.tar.gz opus-1.5.2
opusfile-0.12.tar.gz 118d8601c12dd6a44f52423e68ca9083cc9f2bfe72da7a8c1acb22a80ae3550b https://downloads.xiph.org/releases/opus/opusfile-0.12.tar.gz opusfile-0.12
speexdsp-1.2.1.tar.gz 8c777343e4a6399569c72abc38a95b24db56882c83dbdb6c6424a5f4aeb54d3d https://downloads.xiph.org/releases/speex/speexdsp-1.2.1.tar.gz speexdsp-1.2.1
fluidsynth-2.6.3.tar.gz c51ebe04c8a445f4a7dd5a86e09a27b5c5af547756574edc52fc61c88ebe8427 https://github.com/FluidSynth/fluidsynth/archive/refs/tags/v2.6.3.tar.gz fluidsynth-2.6.3
zlib-ng-2.3.3.tar.gz f9c65aa9c852eb8255b636fd9f07ce1c406f061ec19a2e7d508b318ca0c907d1 https://github.com/zlib-ng/zlib-ng/archive/refs/tags/2.3.3.tar.gz zlib-ng-2.3.3
freedos-1.4-tree.zip a3d11398d116654df293eccf6fbbcf543c799bced21f8045056a28cecccfa10b https://www.ibiblio.org/pub/micro/pc-stuff/freedos/files/repositories/1.4/base/tree.zip -
freedos-1.4-mem.zip ec98eb5e7afa15f587e0f85f4a748611c398cbe88bf571b17e6341532b9b746d https://www.ibiblio.org/pub/micro/pc-stuff/freedos/files/repositories/1.4/base/mem.zip -
"

fail() { echo "dosbox: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libSDL2.so" ] || { echo "dosbox: no SDL in $STAGE (make sdl first)"; exit 1; }
while read -r file sum url dir; do
  [ -n "$file" ] || continue
  src="$CACHE/dl/$file"
  if [ ! -f "$src" ]; then
    echo "dosbox: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "dosbox: $file does not match the pinned sha256"; exit 1; }
  [ "$dir" = - ] || [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner 2> /dev/null
done <<< "$SOURCES"

. "$ROOT/scripts/emu-build.sh"
# The libraries: asio is headers (and asio.pc), the rest shared.
auto asio asio-1.30.2 --without-boost
cmk iir iir1-1.9.5 -DIIR1_BUILD_TESTING=OFF -DIIR1_BUILD_DEMO=OFF -DIIR1_INSTALL_STATIC=OFF
auto ogg libogg-1.3.6
auto opus opus-1.5.2 --disable-doc --disable-extra-programs
auto opusfile opusfile-0.12 --disable-http --disable-examples --disable-doc
auto speexdsp speexdsp-1.2.1 --disable-examples
cmk zlibng zlib-ng-2.3.3 -DBUILD_TESTING=OFF -DZLIB_COMPAT=OFF -DWITH_NATIVE_INSTRUCTIONS=OFF
# FluidSynth: DOSBox links it whatever its MIDI settings; the library alone,
# its C++11 OS layer (no glib), no audio drivers of its own, no programs.
cmk fluidsynth fluidsynth-2.6.3 -Dosal=cpp11 -Denable-alsa=OFF -Denable-aufile=OFF -Denable-dbus=OFF -Denable-jack=OFF \
  -Denable-ladspa=OFF -Denable-libsndfile=OFF -Denable-midishare=OFF -Denable-network=OFF -Denable-oss=OFF \
  -Denable-sdl3=OFF -Denable-pulseaudio=OFF -Denable-pipewire=OFF -Denable-readline=OFF -Denable-openmp=OFF \
  -Denable-systemd=OFF -Denable-signalsmith=OFF -Denable-native-dls=OFF -Denable-libinstpatch=OFF -DLIB_SUFFIX= \
  -Dfluid-programs=OFF

# DOSBox Staging's patches, once per unpacked tree.
D="$CACHE/src/dosbox-staging-0.83.1"
for pa in "$ROOT"/user/emu/patches/dosbox-*.patch; do
  [ -f "$D/.$(basename "$pa")" ] && continue
  patch -d "$D" -p1 < "$pa" > "$CACHE/build/dosbox-patch.log" 2>&1 || fail "$(basename "$pa")" "$CACHE/build/dosbox-patch.log"
  touch "$D/.$(basename "$pa")" && rm -f "$CACHE/stamp/emu-dosbox"
done
if [ ! -f "$CACHE/stamp/emu-dosbox" ]; then
  b="$CACHE/build/emu-dosbox" log="$CACHE/build/emu-dosbox.log"
  rm -rf "$b"
  cmake -S "$D" -B "$b" -G Ninja -DCMAKE_TOOLCHAIN_FILE="$TOOLCHAIN" -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX=$P \
    -DCMAKE_INSTALL_LIBDIR=lib -DOPT_TESTS=OFF -DOPT_MT32EMU=OFF -DOPT_ALSA=OFF -DOPT_MANYMOUSE=OFF -DOPT_OPENGL=ON -DUSE_SYSTEM_LIBS=ON \
    > "$log" 2>&1 || fail "dosbox configure" "$log"
  ninja -C "$b" -j"$JOBS" >> "$log" 2>&1 || fail "dosbox build" "$log"
  DESTDIR="$STAGE" ninja -C "$b" install >> "$log" 2>&1 || fail "dosbox install" "$log"
  touch "$CACHE/stamp/emu-dosbox" && echo "emu: dosbox"
fi

# The tree: dosbox and its resources, the libraries it added, the launcher
# and its configuration, FreeDOS's tools in share/dos/freedos.
mkdir -p "$OUT/bin" "$OUT/lib" "$OUT/share/dos/freedos"
cp "$STAGE$P/bin/dosbox" "$OUT/bin/" && "$T-strip" --strip-unneeded "$OUT/bin/dosbox"
# its resources: CMake installs them in share/dosbox-staging/resources,
# while dosbox looks for their directories in share/dosbox-staging itself
rm -rf "$OUT/share/dosbox-staging" && mkdir -p "$OUT/share/dosbox-staging"
cp -R "$STAGE$P/share/dosbox-staging/resources/." "$OUT/share/dosbox-staging/"
for l in libiir libogg libopus libopusfile libspeexdsp libz-ng libfluidsynth; do
  cp -P "$L/$l".so* "$OUT/lib/"
done
install -m 755 "$ROOT/user/emu/dos/dosbox-run" "$OUT/bin/"
cp "$ROOT/user/emu/dos/dosbox.conf" "$OUT/share/dos/"
python3 - "$OUT/share/dos/freedos" "$CACHE/dl/freedos-1.4-tree.zip" "$CACHE/dl/freedos-1.4-mem.zip" <<'EOF'
import os, sys, zipfile
for f in sys.argv[2:]:
    z = zipfile.ZipFile(f)
    for i in z.infolist():
        if i.filename.upper().startswith('BIN/') and not i.is_dir():
            with open(os.path.join(sys.argv[1], os.path.basename(i.filename).upper()), 'wb') as o:
                o.write(z.read(i))
EOF
echo "dosbox: $(du -sm "$OUT/bin/dosbox" | cut -f1) MiB dosbox, $(ls "$OUT/share/dos/freedos" | tr '\n' ' ')"
