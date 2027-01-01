# mesa-gpu.sh - Mesa 26.2 itself (W61-S04, S05), sourced by mesa-build.sh
# with its settings: libdrm, and GLX, EGL, GBM and GLES over /dev/dri, with
# the drivers for virtio-gpu (virgl), Intel (iris for Gen8 and later, crocus
# for Gen4 to 7.5) and the CPU (llvmpipe, softpipe) in one library. Its GLX
# needs an X server with GLX: Xorg as make xorg builds it once this is there
# (scripts/xorg-gl.sh). Never run on its own.
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S04, S05), ADR-0023.

TOOLS="$CACHE/mesa-tools"
[ -x "$TOOLS/bin/mesa_clc" ] || "$ROOT/scripts/mesa-tools.sh" "$M" "$TOOLS" "$VENV/bin/meson"
export PATH="$TOOLS/bin:$PATH"

mes libdrm libdrm-2.4.134 -Dintel=disabled -Dradeon=disabled -Damdgpu=disabled -Dnouveau=disabled \
  -Dvmwgfx=disabled -Dtests=false -Dman-pages=disabled -Dcairo-tests=disabled -Dvalgrind=disabled
# Mesa's GLX asks the screen's rate through it
auto libXxf86vm libXxf86vm-1.1.7

mes mesa-dri mesa-26.2.8 \
  -Dplatforms=x11 -Dglx=dri -Degl=enabled -Dgbm=enabled -Dgles1=disabled -Dgles2=enabled -Dglvnd=disabled \
  -Dgallium-drivers=virgl,iris,crocus,llvmpipe,softpipe -Dvulkan-drivers= -Dllvm=enabled -Dshared-llvm=disabled \
  -Dmesa-clc=system -Dshader-cache=enabled -Dzstd=disabled -Dxmlconfig=disabled -Dlibunwind=disabled \
  -Dlmsensors=disabled -Dvalgrind=disabled -Dbuild-tests=false -Dexpat=disabled -Dgallium-va=disabled \
  -Dgallium-extra-hud=false -Dtools= -Dvideo-codecs=
