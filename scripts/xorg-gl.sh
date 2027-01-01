# xorg-gl.sh - what Xorg's OpenGL is built on (W61-S05), sourced by
# xorg-build.sh before the server: libdrm, libxshmfence and libepoxy, static
# into $SYS, and pkg-config files for the Mesa make mesa has built, whose
# libraries the server loads from /opt/emu/lib when it runs. Sets GL to "-gl"
# and GLOPTS to the server's options; without a Mesa both leave the server
# as W32 had it, with fbdev alone. Never run on its own.
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S05), DESKTOP.md.

EMUC="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
EMU="$EMUC/emu-stage/opt/emu"
GL="" GLOPTS=(-Dglamor=false -Dglx=false -Ddri2=false -Ddri3=false -Ddrm=false)
if [ -f "$EMUC/stamp/emu-mesa-dri" ]; then
  GL=-gl
  for d in libdrm-2.4.134 libxshmfence-1.3.3; do # make mesa's pins (scripts/mesa.sh)
    [ -d "$CACHE/src/$d" ] || tar -xf "$EMUC/dl/$d.tar.xz" -C "$CACHE/src" --no-same-owner
  done
  mes libdrm libdrm-2.4.134 -Dintel=disabled -Dradeon=disabled -Damdgpu=disabled -Dnouveau=disabled \
    -Dvmwgfx=disabled -Dtests=false -Dman-pages=disabled -Dcairo-tests=disabled -Dvalgrind=disabled
  auto libxshmfence libxshmfence-1.3.3 --with-shared-memory-dir=/dev/shm
  for pc in gl glx egl gbm dri; do # the server wants headers and -lgbm, not what those need in turn
    sed -e "s|^prefix=.*|prefix=$EMU|" -e '/^Requires.private\|^Libs.private/d' "$EMU/lib/pkgconfig/$pc.pc" > "$SYS/lib/pkgconfig/$pc.pc"
  done
  # GLX's indirect drawing calls libGL. Linked against the real one, the
  # linker would fetch what that wants of libX11 from the static libX11, over
  # the server's own functions of the same names; so against one that has
  # libGL's names and nothing else, and the real one is loaded on Burrow
  mkdir -p "$SYS/lib/gl-names"
  "$T-nm" -D --defined-only "$EMU/lib/libGL.so.1" | sed -n 's/.* T \([a-zA-Z0-9_]*\)$/void \1(void) {}/p' > "$CACHE/build/gl-names.c"
  $CC -fPIC -fno-builtin -w -shared -nostdlib -Wl,-soname,libGL.so.1 -o "$SYS/lib/gl-names/libGL.so" "$CACHE/build/gl-names.c"
  sed -i '/^Libs/d' "$SYS"/lib/pkgconfig/{gl,glx,egl}.pc
  echo "Libs: -L$SYS/lib/gl-names -lGL" >> "$SYS/lib/pkgconfig/gl.pc"
  mes libepoxy libepoxy-1.5.10 -Dglx=yes -Degl=yes -Dx11=true -Dtests=false -Ddocs=false
  # glamor's libepoxy opens libEGL by name, and musl looks where the
  # program, not the module, says
  GLOPTS=(-Dglamor=true -Dglx=true -Ddri2=true -Ddri3=true -Ddrm=true
    "-Dc_link_args=['-L$SYS/lib', '-Wl,-rpath,/opt/emu/lib', '-Wl,-rpath-link,$EMU/lib', '-Wl,-rpath-link,$GCCC/build/cross/x86_64-linux-musl/lib64']")
fi
