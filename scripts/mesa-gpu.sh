# mesa-gpu.sh - Mesa for a graphics card (W61-S04), sourced by scripts/mesa.sh
# after mesa-build.sh, with its settings: libdrm, and Mesa 26.2 once more
# with EGL, GBM and GLES over /dev/dri and the drivers for virtio-gpu
# (virgl), Intel (iris for Gen8 and later, crocus for Gen4 to 7.5) and the
# CPU (llvmpipe) in one library. It is installed beside the X-only build, in
# a stage of its own, since that one's libGL needs no X server with GLX
# (W61-S05 puts this one in its place). Never run on its own.
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S04), ADR-0023.

GPUSTAGE="$CACHE/gpu-stage"
TOOLS="$CACHE/mesa-tools"
[ -x "$TOOLS/bin/mesa_clc" ] || "$ROOT/scripts/mesa-tools.sh" "$M" "$TOOLS" "$VENV/bin/meson"
export PATH="$TOOLS/bin:$PATH"

mes libdrm libdrm-2.4.134 -Dintel=disabled -Dradeon=disabled -Damdgpu=disabled -Dnouveau=disabled \
  -Dvmwgfx=disabled -Dtests=false -Dman-pages=disabled -Dcairo-tests=disabled -Dvalgrind=disabled
# Mesa's GLX asks the screen's rate through it
auto libXxf86vm libXxf86vm-1.1.7

if [ ! -f "$CACHE/stamp/emu-mesa-gpu" ]; then
  b="$CACHE/build/emu-mesa-gpu" log="$CACHE/build/emu-mesa-gpu.log"
  rm -rf "${b:?}" "${GPUSTAGE:?}"
  meson setup "$b" "$M" --cross-file "$CROSS" --prefix=$P --libdir=lib --buildtype=release --wrap-mode=nodownload \
    -Dplatforms=x11 -Dglx=dri -Degl=enabled -Dgbm=enabled -Dgles1=disabled -Dgles2=enabled -Dglvnd=disabled \
    -Dgallium-drivers=virgl,iris,crocus,llvmpipe,softpipe -Dvulkan-drivers= -Dllvm=enabled -Dshared-llvm=disabled \
    -Dmesa-clc=system -Dshader-cache=enabled -Dzstd=disabled -Dxmlconfig=disabled -Dlibunwind=disabled \
    -Dlmsensors=disabled -Dvalgrind=disabled -Dbuild-tests=false -Dexpat=disabled -Dgallium-va=disabled \
    -Dgallium-extra-hud=false -Dtools= -Dvideo-codecs= > "$log" 2>&1 || fail "mesa-gpu setup" "$log"
  ninja -C "$b" -j"$JOBS" >> "$log" 2>&1 || fail "mesa-gpu build" "$log"
  DESTDIR="$GPUSTAGE" ninja -C "$b" install >> "$log" 2>&1 || fail "mesa-gpu install" "$log"
  touch "$CACHE/stamp/emu-mesa-gpu" && echo "emu: mesa-gpu"
fi

G="$GPUSTAGE$P/lib"
cp -a "$L"/libdrm.so* "$G"/libEGL.so* "$G"/libgbm.so* "$G"/libGLESv2.so* "$G"/libgallium-*.so "$OUT/lib/"
mkdir -p "$OUT/lib/gbm"
cp -a "$G"/gbm/*.so "$OUT/lib/gbm/"
for so in "$OUT"/lib/libdrm.so* "$OUT"/lib/libEGL.so* "$OUT"/lib/libgbm.so* "$OUT"/lib/libGLESv2.so* "$OUT"/lib/libgallium-*.so "$OUT"/lib/gbm/*.so; do
  [ -L "$so" ] || "$T-strip" --strip-unneeded "$so"
done
# gltest: a scene on the card itself, for make gl-smoke
"$T-gcc" -O2 -Wall -Wextra -o "$OUT/bin/gltest" "$ROOT/user/emu/gltest.c" -I"$GPUSTAGE$P/include" -I"$STAGE$P/include" \
  -I"$STAGE$P/include/libdrm" -L"$G" -L"$L" -Wl,-rpath,$P/lib -Wl,-rpath-link,"$G" -Wl,-rpath-link,"$L" -Wl,-rpath-link,"$CXXLIB" \
  -lEGL -lGLESv2 -lgbm -ldrm -lm
"$T-strip" "$OUT/bin/gltest"
echo "mesa-gpu: $(du -m "$OUT"/lib/libgallium-*.so | cut -f1) MiB with virgl, iris, crocus and llvmpipe"
