# mesa-build.sh - the build steps of scripts/mesa.sh (W40-S05), sourced by
# it with emu-build.sh's settings and the pinned sources unpacked in
# $CACHE/src: LLVM's static libraries and llvm-config into $STAGE, Mesa and
# mesa-demos with meson, then the tree for /opt/emu. Never run on its own.
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S05).

# LLVM: the X86 back end only, static, with RTTI (Mesa's C++ wants it);
# tablegen is built for the host by LLVM's own cross step. llvm-config is
# a tool, which LLVM_BUILD_TOOLS=OFF neither builds nor installs, so it is
# built by name and copied; it reports paths from where it is run. The
# cross build takes its compilers from the toolchain file; the host's
# tablegen is built by a CMake run of LLVM's own, which would take
# emu-build.sh's exported CC, CXX and flags, so both run without them.
if [ ! -f "$CACHE/stamp/emu-llvm" ]; then (
  unset CC CXX AR RANLIB STRIP CFLAGS CXXFLAGS CPPFLAGS LDFLAGS PKG_CONFIG_LIBDIR PKG_CONFIG_SYSROOT_DIR
  b="$CACHE/build/emu-llvm" log="$CACHE/build/emu-llvm.log"
  rm -rf "$b"
  cmake -S "$CACHE/src/llvm-project-22.1.6.src/llvm" -B "$b" -G Ninja -DCMAKE_TOOLCHAIN_FILE="$TOOLCHAIN" \
    -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX=$P -DLLVM_TARGETS_TO_BUILD=X86 \
    -DLLVM_HOST_TRIPLE=x86_64-unknown-linux-musl -DLLVM_DEFAULT_TARGET_TRIPLE=x86_64-unknown-linux-musl \
    -DLLVM_BUILD_TOOLS=OFF -DLLVM_INCLUDE_TESTS=OFF -DLLVM_INCLUDE_EXAMPLES=OFF -DLLVM_INCLUDE_BENCHMARKS=OFF \
    -DLLVM_INCLUDE_DOCS=OFF -DLLVM_ENABLE_ZLIB=OFF -DLLVM_ENABLE_ZSTD=OFF -DLLVM_ENABLE_LIBXML2=OFF \
    -DLLVM_ENABLE_TERMINFO=OFF -DLLVM_ENABLE_LIBEDIT=OFF -DLLVM_ENABLE_LIBPFM=OFF -DLLVM_ENABLE_BINDINGS=OFF \
    -DLLVM_ENABLE_RTTI=ON -DLLVM_ENABLE_PIC=ON -DLLVM_BUILD_LLVM_DYLIB=OFF > "$log" 2>&1 || fail "llvm configure" "$log"
  ninja -C "$b" -j"$JOBS" >> "$log" 2>&1 || fail "llvm build" "$log"
  ninja -C "$b" -j"$JOBS" llvm-config >> "$log" 2>&1 || fail "llvm-config" "$log"
  DESTDIR="$STAGE" ninja -C "$b" install >> "$log" 2>&1 || fail "llvm install" "$log"
  cp "$b/bin/llvm-config" "$STAGE$P/bin/llvm-config"
  touch "$CACHE/stamp/emu-llvm" && echo "emu: llvm"
) || exit 1; fi
LLVMC="$CACHE/build/llvm-config" # the target's llvm-config through musl's loader
printf '#!/bin/sh\nexec %s %s "$@"\n' "$RUNT" "$STAGE$P/bin/llvm-config" > "$LLVMC" && chmod +x "$LLVMC"

CROSS="$CACHE/build/emu-cross.ini"
cat > "$CROSS" <<EOF
[binaries]
c = '$T-gcc'
cpp = '$T-g++'
ar = '$T-ar'
strip = '$T-strip'
pkg-config = 'pkg-config'
llvm-config = '$LLVMC'
exe_wrapper = '$RUNT'
[built-in options]
c_args = ['-O2', '-I$STAGE$P/include']
cpp_args = ['-O2', '-I$STAGE$P/include']
c_link_args = ['-L$L', '-Wl,-rpath,$P/lib', '-Wl,-rpath-link,$L', '-Wl,-rpath-link,$CXXLIB']
cpp_link_args = ['-L$L', '-Wl,-rpath,$P/lib', '-Wl,-rpath-link,$L', '-Wl,-rpath-link,$CXXLIB']
[properties]
needs_exe_wrapper = true
sys_root = '$STAGE'
pkg_config_libdir = '$L/pkgconfig:$STAGE$P/share/pkgconfig'
[host_machine]
system = 'linux'
cpu_family = 'x86_64'
cpu = 'x86_64'
endian = 'little'
EOF

# mes: a meson package into $STAGE under /opt/emu.
mes() { # stamp src [meson options]
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/emu-$name" ] && return
  local b="$CACHE/build/emu-$name" log="$CACHE/build/emu-$name.log"
  rm -rf "$b"
  meson setup "$b" "$CACHE/src/$src" --cross-file "$CROSS" --prefix=$P --libdir=lib --buildtype=release \
    --wrap-mode=nodownload "$@" > "$log" 2>&1 || fail "$name setup" "$log"
  ninja -C "$b" -j"$JOBS" >> "$log" 2>&1 || fail "$name build" "$log"
  DESTDIR="$STAGE" ninja -C "$b" install >> "$log" 2>&1 || fail "$name install" "$log"
  touch "$CACHE/stamp/emu-$name" && echo "emu: $name"
}

# libxshmfence: how a program and the X server wait for each other (DRI3).
auto libxshmfence libxshmfence-1.3.3 --with-shared-memory-dir=/dev/shm

# Mesa's patches (user/emu/patches/mesa-*.patch), once per unpacked tree.
M="$CACHE/src/mesa-26.2.8"
for pa in "$ROOT"/user/emu/patches/mesa-*.patch; do
  [ -f "$M/.$(basename "$pa")" ] && continue
  patch -d "$M" -p1 < "$pa" > "$CACHE/build/mesa-patch.log" 2>&1 || fail "$(basename "$pa")" "$CACHE/build/mesa-patch.log"
  touch "$M/.$(basename "$pa")" && rm -f "$CACHE/stamp/emu-mesa-dri"
done

# Mesa itself: OpenGL for graphics cards and for the CPU (W61-S04, S05).
. "$ROOT/scripts/mesa-gpu.sh"

# GLU, which mesa-demos and older GL programs want.
mes glu glu-9.0.3 -Dgl_provider=gl

# mesa-demos: glxinfo and glxgears only.
if [ ! -f "$CACHE/stamp/emu-mesa-demos" ]; then
  b="$CACHE/build/emu-mesa-demos" log="$CACHE/build/emu-mesa-demos.log"
  rm -rf "$b"
  meson setup "$b" "$CACHE/src/mesa-demos-9.0.0" --cross-file "$CROSS" --prefix=$P --libdir=lib --buildtype=release \
    --wrap-mode=nodownload -Dgles1=disabled -Dgles2=disabled -Degl=disabled -Dglut=disabled -Dosmesa=disabled \
    -Dlibdrm=disabled -Dvulkan=disabled -Dwayland=disabled -Dx11=enabled > "$log" 2>&1 || fail "mesa-demos setup" "$log"
  ninja -C "$b" -j"$JOBS" src/xdemos/glxinfo src/xdemos/glxgears >> "$log" 2>&1 || fail "mesa-demos build" "$log"
  mkdir -p "$STAGE$P/bin" && cp "$b/src/xdemos/glxinfo" "$b/src/xdemos/glxgears" "$STAGE$P/bin/"
  touch "$CACHE/stamp/emu-mesa-demos" && echo "emu: mesa-demos"
fi

# The tree: Mesa's libraries (libgallium has the drivers and LLVM in it,
# never LLVM's static libraries themselves), what an X server's GLX loads
# (dri/), GLU, the two demos, and gltest, make gl-smoke's scene.
mkdir -p "$OUT/lib/gbm" "$OUT/lib/dri" "$OUT/bin"
rm -f "$OUT"/lib/libGL.so* "$OUT"/lib/libgallium*.so*
for so in libGL libEGL libgbm libGLESv2 libdrm libGLU libxshmfence libXxf86vm; do cp -a "$L/$so".so* "$OUT/lib/"; done
cp -a "$L"/libgallium-*.so "$OUT/lib/"
cp -a "$L"/gbm/*.so "$OUT/lib/gbm/"
cp -a "$L"/dri/*.so "$OUT/lib/dri/"
"$T-gcc" -O2 -Wall -Wextra -o "$OUT/bin/gltest" "$ROOT/user/emu/gltest.c" -I"$STAGE$P/include" \
  -I"$STAGE$P/include/libdrm" $LDFLAGS -lEGL -lGLESv2 -lgbm -ldrm -lm
# LLVM and Mesa are C++: libstdc++ and libgcc_s from W30's cross toolchain,
# as GTK's disk ships them (the emulators of S06-S09 use them too)
cp -L "$CXXLIB/libstdc++.so.6" "$CXXLIB/libgcc_s.so.1" "$OUT/lib/"
cp "$STAGE$P/bin/glxinfo" "$STAGE$P/bin/glxgears" "$OUT/bin/"
for so in "$OUT"/lib/libGL*.so* "$OUT"/lib/libEGL.so* "$OUT"/lib/libgbm.so* "$OUT"/lib/libdrm.so* "$OUT"/lib/libxshmfence.so* \
  "$OUT"/lib/libXxf86vm.so* "$OUT"/lib/libgallium-*.so "$OUT"/lib/gbm/*.so "$OUT"/lib/dri/*.so "$OUT/bin/glxinfo" "$OUT/bin/glxgears" "$OUT/bin/gltest"; do
  [ -L "$so" ] || "$T-strip" --strip-unneeded "$so"
done
echo "mesa: $(du -m "$OUT"/lib/libgallium-*.so | cut -f1) MiB with virgl, iris, crocus and llvmpipe (now make xorg, for a server with GLX)"
