#!/usr/bin/env bash
# 86box.sh - 86Box on Burrow (W40-S09): 86Box 6.0 by its CMake with the
# SDL front end (no Qt), the old dynamic recompiler, sound through FAudio
# (FNA's XAudio2, over SDL's audio, so OSS), libsndfile for CD audio; OpenAL,
# RtMidi, FluidSynth, Munt, the Sound Canvas, Discord and libslirp left out
# (user/emu/patches/86box-*.patch: SLiRP refused, musl's thread names). Its
# dynamic recompiler writes code it runs, so the binary carries
# .note.burrow.wxneeded (kernel/proc/wx.go).
# Only a free ROM goes into the tree: the Xi 8088's BIOS (Sergey Kiselev's,
# GPL) from 86Box's ROM set (roms v6.0). The VGA card's BIOS is IBM's,
# which is not free: it is never downloaded here, and 86box-run reads it
# from a disk the user makes from a folder of their own (make 86box-smoke's
# PC_ROMS). A FreeDOS boot floppy is made here from FreeDOS 1.4's packages:
# the 8086 kernel (KERNL86.SYS as KERNEL.SYS), FreeCOM's COMMAND.COM, TREE
# and MEM, and the boot sector assembled from the kernel's own source
# (boot/boot.asm, FAT12) by nasm and written by mformat (mtools), with
# tests/emu/dos's 8086 programs (bars.com, sb2tone.com) from make dosbox's
# share/dos. Cross-built with W30's GCC into <out>, the tree for /opt/emu:
# bin/86Box, bin/86box-run, share/pc/{roms,nvr,*.cfg,freedos*.img}. Downloads go
# once into $EMU_CACHE/dl (~/.cache/burrow-emu) and are refused unless their
# sha256 matches the pin (as first downloaded on 2026-11-30). Never run
# inside make test.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S09), PORTING.md.
#
# Usage: scripts/86box.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: 86box.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"
R=https://raw.githubusercontent.com/86Box/roms/v6.0
FD=https://www.ibiblio.org/pub/micro/pc-stuff/freedos/files/repositories/1.4/base

# file sha256 url directory-it-unpacks-to
SOURCES="
86Box-6.0.tar.gz 9c3c52b8587dac6adbfeab566d9543d37fec554ef00c147e39deebc418fab07c https://github.com/86Box/86Box/archive/refs/tags/v6.0.tar.gz 86Box-6.0
FAudio-26.11.tar.gz 8fcd197678ad1ab5c95f0901c3770d8d76c1d8b1da819f6873db599807ad7d03 https://github.com/FNA-XNA/FAudio/archive/refs/tags/26.11.tar.gz FAudio-26.11
libsndfile-1.2.2.tar.xz 3799ca9924d3125038880367bf1468e53a1b7e3686a934f098b7e1d286cdb80e https://github.com/libsndfile/libsndfile/releases/download/1.2.2/libsndfile-1.2.2.tar.xz libsndfile-1.2.2
86box-bios-xi8088.bin bfed620a166c28264d6f2da83eabc6c1557a252bc6813b93fcf12fa345fa35e1 $R/machines/xi8088/bios-xi8088.bin -
freedos-1.4-kernel.zip 43ed55fec6e795bb24e658302c7fae9eec9eb8dfeaba15734317b3f8302706d6 $FD/kernel.zip -
freedos-1.4-freecom.zip 3a7cfa03cce242031926cd67b69e1fd030d1c27127885d927629945f3137b6f0 $FD/freecom.zip -
freedos-1.4-tree.zip a3d11398d116654df293eccf6fbbcf543c799bced21f8045056a28cecccfa10b $FD/tree.zip -
freedos-1.4-mem.zip ec98eb5e7afa15f587e0f85f4a748611c398cbe88bf571b17e6341532b9b746d $FD/mem.zip -
"

fail() { echo "86box: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libSDL2.so" ] || { echo "86box: no SDL in $STAGE (make sdl first)"; exit 1; }
[ -f "$OUT/share/dos/sb2tone.com" ] || { echo "86box: no share/dos/sb2tone.com in $OUT (make dosbox first)"; exit 1; }
for tool in nasm mformat mcopy; do
  command -v $tool > /dev/null || { echo "86box: needs $tool (nasm, mtools)"; exit 1; }
done
while read -r file sum url dir; do
  [ -n "$file" ] || continue
  src="$CACHE/dl/$file"
  if [ ! -f "$src" ]; then
    echo "86box: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "86box: $file does not match the pinned sha256"; exit 1; }
  [ "$dir" = - ] || [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner 2> /dev/null
done <<< "$SOURCES"

# 86Box's patches, once per unpacked tree.
D="$CACHE/src/86Box-6.0"
if [ ! -f "$D/.burrow-patched" ]; then
  for pa in "$ROOT"/user/emu/patches/86box-*.patch; do
    patch -d "$D" -p1 < "$pa" > "$CACHE/build/86box-patch.log" 2>&1 || fail "$(basename "$pa")" "$CACHE/build/86box-patch.log"
  done
  touch "$D/.burrow-patched"
fi

. "$ROOT/scripts/emu-build.sh"
cmk sndfile libsndfile-1.2.2 -DBUILD_SHARED_LIBS=ON -DBUILD_PROGRAMS=OFF -DBUILD_EXAMPLES=OFF -DBUILD_TESTING=OFF \
  -DENABLE_EXTERNAL_LIBS=OFF -DENABLE_MPEG=OFF -DENABLE_CPACK=OFF -DINSTALL_MANPAGES=OFF \
  -DPYTHON_EXECUTABLE="$(command -v python3)" # never a python from Windows's PATH
cmk faudio FAudio-26.11 -DBUILD_SDL3=OFF
cmk 86box 86Box-6.0 -DQT=OFF -DOPENAL=OFF -DRTMIDI=OFF -DFLUIDSYNTH=OFF -DMUNT=OFF -DSOUNDCANVAS=OFF \
  -DDISCORD=OFF -DDYNAREC=ON -DRELEASE=ON -DUSE_IMGUI=OFF -DUSE_SDL_SHADER=OFF

# The tree: 86Box and its libraries, the free ROM where 86Box looks for it
# under its ROM path, the machines' configurations, the floppy, the launcher.
S="$OUT/share/pc"
rm -rf "$S/roms" && mkdir -p "$OUT/bin" "$OUT/lib" "$S/roms/machines/xi8088"
cp "$STAGE$P/bin/86Box" "$OUT/bin/" && "$T-strip" --strip-unneeded "$OUT/bin/86Box"
# the dynamic recompiler (386 and later CPUs) maps its code buffer readable,
# writable and executable at once: the binary carries .note.burrow.wxneeded
printf 'Burrow\0\0' > "$OUT/bin/86Box.wxnote"
"$T-objcopy" --add-section .note.burrow.wxneeded="$OUT/bin/86Box.wxnote" \
  --set-section-flags .note.burrow.wxneeded=noload,readonly "$OUT/bin/86Box"
rm "$OUT/bin/86Box.wxnote"
cp -P "$L"/libFAudio.so* "$L"/libsndfile.so* "$CXXLIB"/libatomic.so.1* "$OUT/lib/"
cp "$CACHE/dl/86box-bios-xi8088.bin" "$S/roms/machines/xi8088/bios-xi8088.bin"
install -m 644 "$ROOT"/user/emu/86box/*.cfg "$S/"
install -m 755 "$ROOT/user/emu/86box/86box-run" "$OUT/bin/"

# The FreeDOS floppy: boot sector, kernel, shell, tools, test programs.
F="$CACHE/build/86box-floppy"
rm -rf "$F" && mkdir -p "$F/files"
python3 - "$F" "$CACHE/dl" <<'EOF'
import io, os, sys, zipfile
out, dl = sys.argv[1], sys.argv[2]
def take(zipname, member, name):
    z = zipfile.ZipFile(os.path.join(dl, zipname))
    data = z.read(member)
    if member.upper().endswith('SOURCES.ZIP'):
        src = zipfile.ZipFile(io.BytesIO(data))
        data = src.read('boot/boot.asm')
    with open(os.path.join(out, name), 'wb') as f:
        f.write(data)
take('freedos-1.4-kernel.zip', 'BIN/KERNL86.SYS', 'files/KERNEL.SYS')
take('freedos-1.4-kernel.zip', 'SOURCE/KERNEL/SOURCES.ZIP', 'boot.asm')
take('freedos-1.4-freecom.zip', 'BIN/COMMAND.COM', 'files/COMMAND.COM')
for zname in ('freedos-1.4-tree.zip', 'freedos-1.4-mem.zip'):
    z = zipfile.ZipFile(os.path.join(dl, zname))
    for i in z.infolist():
        n = i.filename.upper()
        if n.startswith('BIN/') and n.endswith(('.COM', '.EXE')):
            take(zname, i.filename, 'files/' + os.path.basename(n))
EOF
nasm -dISFAT12 "$F/boot.asm" -o "$F/boot.bin" -l "$F/boot.lst" > "$F/nasm.log" 2>&1 || fail "the boot sector" "$F/nasm.log"
cp "$OUT/share/dos/bars.com" "$OUT/share/dos/sb2tone.com" "$F/files/" # joy.com is 186 code
printf '@ECHO OFF\r\nPROMPT $P$G\r\nECHO burrow: dos ready\r\n' > "$F/files/AUTOEXEC.BAT"
# One floppy per drive the machines' BIOSes boot: 1.44 MB (the Xi 8088 and
# the Pentium), 1.2 MB (the IBM AT and the AMI 386 and 486, whose setup
# defaults to a 5.25" drive), 720 KB (the 1986 XT) and 360 KB (the PC1640).
for size in 1440 1200 720 360; do
  img="$F/freedos-$size.img"
  rm -f "$img"
  MTOOLS_NO_VFAT=1 mformat -i "$img" -C -f $size -v FREEDOS -B "$F/boot.bin" :: > "$F/mformat.log" 2>&1 \
    || fail "mformat $size" "$F/mformat.log"
  # KERNEL.SYS first: the boot sector finds it by name, anywhere in the root.
  for f in KERNEL.SYS COMMAND.COM; do mcopy -i "$img" "$F/files/$f" ::; done
  for f in "$F"/files/*; do
    case "$(basename "$f")" in KERNEL.SYS|COMMAND.COM) ;; *) mcopy -i "$img" "$f" :: ;; esac
  done
done
install -m 644 "$F/freedos-1440.img" "$S/freedos.img"
for size in 1200 720 360; do install -m 644 "$F/freedos-$size.img" "$S/"; done
# The IBM AT keeps its setup on a diagnostics disk, not in ROM: its CMOS is
# made here (64 bytes, the 15 Nov 1985 BIOS's file): the clock valid, a
# 1.2 MB drive A:, a VGA, 512 KiB, the standard checksum over 10h-2Dh. The
# other machines' CMOS are their own BIOSes' (86box-run keeps them in
# /opt/roms/nvr).
mkdir -p "$S/nvr/ibmat"
python3 - "$S/nvr/ibmat/ibm5170_111585.nvr" <<'EOF'
import sys
r = bytearray(64)
r[0x0A], r[0x0B], r[0x0D] = 0x26, 0x02, 0x80
r[0x10] = 2 << 4                    # drive A: 1.2 MB
r[0x14] = 0x01                      # a floppy drive, EGA/VGA
r[0x15], r[0x16] = 512 & 0xFF, 512 >> 8
r[0x32] = 0x19
s = sum(r[0x10:0x2E])
r[0x2E], r[0x2F] = s >> 8, s & 0xFF
open(sys.argv[1], 'wb').write(bytes(r))
EOF
echo "86box: $(du -sm "$OUT/bin/86Box" | cut -f1) MiB 86Box, floppies: $(mdir -i "$S/freedos.img" -b :: | tr '\n' ' ')"
