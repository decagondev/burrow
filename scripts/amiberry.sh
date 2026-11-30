#!/usr/bin/env bash
# amiberry.sh - Amiberry and AROS on Burrow (W40-S08): Amiberry 7.1.1, the
# last release on SDL2 (8.0 moved to SDL3), by its CMake against make sdl's
# SDL2, SDL2_image, SDL2_ttf, libpng and zlib, with FLAC and mpg123 added;
# PCem, libserialport, ENet, PortMidi, libmpeg2, pcap and zstd left out
# (user/emu/patches/amiberry-*.patch: those two off, and musl's ucontext). Its
# 68k JIT writes code it runs, so the binary carries .note.burrow.wxneeded
# (kernel/proc/wx.go). The Amiga's operating system is AROS, free: a
# nightly build's m68k Live CD, whose system (less its 330 MiB of developer
# files and the OpenGL libraries) scripts/isoextract.py copies into
# share/amiga/aros, which Amiberry mounts as the boot volume "AROS Live CD"
# (a directory: no CD drive, and a 450 MiB image stays off the disk). The
# ROMs are that build's own (boot/amiga/aros-rom.bin, aros-ext.bin): the
# 2025 ones in Amiberry's roms/ crash the newer system. S:User-Startup is
# Burrow's: AROS says a line at every boot (narrator.device on Paula).
# AROS's site keeps only the recent nightlies, so the pin below names one
# that may disappear: then pick a newer one and pin its sha256. Cross-built
# with W30's GCC into <out>, the tree for /opt/emu: bin/amiberry,
# share/amiberry (its data and controllers), share/amiga (AROS, the
# configurations), and the launcher bin/amiberry-run. Downloads go once into $EMU_CACHE/dl
# (~/.cache/burrow-emu) and are refused unless their sha256 matches the pin
# (as first downloaded on 2026-11-30). Never run inside make test.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S08), PORTING.md.
#
# Usage: scripts/amiberry.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: amiberry.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"
AROS=AROS-20261129-amiga-m68k-boot-iso

# file sha256 url directory-it-unpacks-to
SOURCES="
amiberry-7.1.1.tar.gz 5baa70ea42fa7e3d5b3cbec56cbd49585869600f054cf7285a8a33463e8ad2fa https://github.com/BlitterStudio/amiberry/archive/refs/tags/v7.1.1.tar.gz amiberry-7.1.1
flac-1.5.0.tar.xz f2c1c76592a82ffff8413ba3c4a1299b6c7ab06c734dee03fd88630485c2b920 https://downloads.xiph.org/releases/flac/flac-1.5.0.tar.xz flac-1.5.0
mpg123-1.33.7.tar.bz2 31d0e35a4ca567ec9b5ebda6c3062bb4435d6d3eacd6ef0d95cadd7854dc03ee https://www.mpg123.de/download/mpg123-1.33.7.tar.bz2 mpg123-1.33.7
$AROS.zip 59ccad7fa11c0d3c5cae51dd1dd3734d495fc5bc953674c00592830c2d5620da https://downloads.sourceforge.net/project/aros/nightly2/20261129/Binaries/$AROS.zip -
"

fail() { echo "amiberry: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libSDL2.so" ] || { echo "amiberry: no SDL in $STAGE (make sdl first)"; exit 1; }
while read -r file sum url dir; do
  [ -n "$file" ] || continue
  src="$CACHE/dl/$file"
  if [ ! -f "$src" ]; then
    echo "amiberry: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "amiberry: $file does not match the pinned sha256"; exit 1; }
  [ "$dir" = - ] || [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner 2> /dev/null
done <<< "$SOURCES"

. "$ROOT/scripts/emu-build.sh"
auto flac flac-1.5.0 --disable-ogg --disable-cpplibs --disable-programs --disable-examples --disable-doxygen-docs \
  --disable-xmms-plugin --disable-thorough-tests
auto mpg123 mpg123-1.33.7 --with-audio=dummy --with-default-audio=dummy --disable-modules --disable-components \
  --enable-libmpg123 --with-cpu=x86-64
# Amiberry's patches, once per unpacked tree.
D="$CACHE/src/amiberry-7.1.1"
for pa in "$ROOT"/user/emu/patches/amiberry-*.patch; do
  [ -f "$D/.$(basename "$pa")" ] && continue
  patch -d "$D" -p1 < "$pa" > "$CACHE/build/amiberry-patch.log" 2>&1 || fail "$(basename "$pa")" "$CACHE/build/amiberry-patch.log"
  touch "$D/.$(basename "$pa")" && rm -f "$CACHE/stamp/emu-amiberry"
done
cmk amiberry amiberry-7.1.1 -DUSE_PCEM=OFF -DUSE_LIBSERIALPORT=OFF -DUSE_LIBENET=OFF -DUSE_PORTMIDI=OFF \
  -DUSE_LIBMPEG2=OFF -DUSE_UAENET_PCAP=OFF -DUSE_ZSTD=OFF -DUSE_GPIOD=OFF -DUSE_DBUS=OFF -DUSE_OPENGL=OFF

# The tree: amiberry (stripped, then marked for W^X: its JIT), its data,
# FLAC's and mpg123's libraries, AROS and the configurations.
mkdir -p "$OUT/bin" "$OUT/lib" "$OUT/share/amiga"
cp "$STAGE$P/bin/amiberry" "$OUT/bin/" && "$T-strip" --strip-unneeded "$OUT/bin/amiberry"
printf 'Burrow\0\0' > "$OUT/bin/amiberry.wxnote"
"$T-objcopy" --add-section .note.burrow.wxneeded="$OUT/bin/amiberry.wxnote" \
  --set-section-flags .note.burrow.wxneeded=noload,readonly "$OUT/bin/amiberry"
rm "$OUT/bin/amiberry.wxnote"
rm -rf "$OUT/share/amiberry" && mkdir -p "$OUT/share/amiberry"
for d in data controllers; do cp -R "$STAGE$P/share/amiberry/$d" "$OUT/share/amiberry/"; done
[ -d "$STAGE$P/lib/amiberry" ] && cp -R "$STAGE$P/lib/amiberry" "$OUT/lib/"
cp -P "$L"/libFLAC.so* "$L"/libmpg123.so* "$OUT/lib/"
if [ ! -f "$OUT/share/amiga/aros/.$AROS" ]; then
  iso="$CACHE/build/aros-m68k.iso"
  python3 -c 'import sys, zipfile; z = zipfile.ZipFile(sys.argv[1]); open(sys.argv[3], "wb").write(z.read(sys.argv[2]))'     "$CACHE/dl/$AROS.zip" "$AROS/aros-amiga-m68k.iso" "$iso"
  rm -rf "$OUT/share/amiga/aros"
  python3 "$ROOT/scripts/isoextract.py" "$iso" "$OUT/share/amiga/aros" -x Developer -x Developer.info     -x Libs/mesa3dgl26-2.library -x Libs/egl.library -x Libs/glu.library
  rm "$iso" && touch "$OUT/share/amiga/aros/.$AROS"
fi
install -m 644 "$ROOT/user/emu/amiberry/User-Startup" "$OUT/share/amiga/aros/S/"
install -m 644 "$ROOT"/user/emu/amiberry/*.uae "$OUT/share/amiga/"
install -m 755 "$ROOT/user/emu/amiberry/amiberry-run" "$OUT/bin/"
echo "amiberry: $(du -sm "$OUT/bin/amiberry" | cut -f1) MiB amiberry, $(du -sm "$OUT/share/amiga/aros" | cut -f1) MiB of AROS"
