#!/usr/bin/env bash
# mesa-tools.sh - the two programs of Mesa's own that its Intel drivers'
# build runs on this machine (W61-S04): mesa_clc, which compiles the OpenCL
# parts of those drivers with clang, and vtn_bindgen2. Built from the source
# scripts/mesa.sh has unpacked into <out>/bin. They never go on Burrow.
# Debian and Ubuntu: llvm-19-dev libclang-19-dev libclang-cpp19-dev clang-19
# libclc-19-dev libllvmspirvlib-19-dev spirv-tools bison flex.
# Docs: docs/04-plan/waves/WAVE-61-bare-metal.md (S04), PORTING.md.
#
# Usage: scripts/mesa-tools.sh <mesa-source> <out-dir> <meson>
set -euo pipefail
SRC=$1 OUT=$2 MESON=$3
B="$OUT/build" LOG="$OUT/build.log"
mkdir -p "$OUT"
rm -rf "${B:?}"
# a build for this machine: nothing of the cross build's settings
export PATH="$(dirname "$MESON"):$PATH" # its python has the modules the generators want
unset CC CXX AR RANLIB STRIP CFLAGS CXXFLAGS CPPFLAGS LDFLAGS PKG_CONFIG_LIBDIR PKG_CONFIG_SYSROOT_DIR PKG_CONFIG_PATH
fail() { echo "mesa-tools: $1 failed (the packages are named in scripts/mesa-tools.sh); the end of $LOG:"; tail -30 "$LOG"; exit 1; }
for v in 22 21 20 19 18; do
  command -v "llvm-config-$v" > /dev/null && { printf "[binaries]\nllvm-config = 'llvm-config-%s'\n" "$v" > "$OUT/native.ini"; break; }
done
[ -f "$OUT/native.ini" ] || printf '[binaries]\n' > "$OUT/native.ini"
"$MESON" setup "$B" "$SRC" --native-file "$OUT/native.ini" --prefix="$OUT" --libdir=lib --buildtype=release --wrap-mode=nodownload \
  -Dmesa-clc=enabled -Dinstall-mesa-clc=true -Dllvm=enabled -Dshared-llvm=enabled -Dplatforms= -Dglx=disabled -Degl=disabled \
  -Dgbm=disabled -Dopengl=false -Dgles1=disabled -Dgles2=disabled -Dgallium-drivers= -Dvulkan-drivers= -Dvideo-codecs= \
  -Dzstd=disabled -Dlibunwind=disabled -Dvalgrind=disabled -Dxmlconfig=disabled > "$LOG" 2>&1 || fail setup
ninja -C "$B" -j"${JOBS:-$(nproc)}" src/compiler/clc/mesa_clc src/compiler/spirv/vtn_bindgen2 >> "$LOG" 2>&1 || fail build
mkdir -p "$OUT/bin"
cp "$B/src/compiler/clc/mesa_clc" "$B/src/compiler/spirv/vtn_bindgen2" "$OUT/bin/"
rm -rf "${B:?}"
echo "mesa-tools: mesa_clc and vtn_bindgen2 in $OUT/bin"
