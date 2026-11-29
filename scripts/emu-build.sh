# emu-build.sh - the build steps W40's ports share (W40-S01), sourced by
# scripts/sdl.sh and the later emulator scripts with $CACHE, $STAGE, $P
# (/opt/emu), $T (W30's cross compiler) and $JOBS set and the pinned
# sources unpacked in $CACHE/src. Everything installs with prefix /opt/emu
# into $STAGE (DESTDIR), and pkg-config and CMake look there; every shared
# object gets the rpath /opt/emu/lib. Programs a build runs for the target
# run on the host through musl's loader with $STAGE's libraries. Each step
# leaves a stamp. Never run on its own. Docs: WAVE-40-sdl-emulators.md.

L="$STAGE$P/lib"
export CC="$T-gcc" CXX="$T-g++" AR="$T-ar" RANLIB="$T-ranlib" STRIP="$T-strip" CC_FOR_BUILD=gcc
CXXLIB="$GCCC/build/cross/x86_64-linux-musl/lib64" # libstdc++ and libgcc_s for the C++ ports (shipped in /opt/emu/lib)
export CFLAGS="-O2" CXXFLAGS="-O2" CPPFLAGS="-I$STAGE$P/include"
export LDFLAGS="-L$L -Wl,-rpath,$P/lib -Wl,-rpath-link,$L -Wl,-rpath-link,$CXXLIB"
export PKG_CONFIG_LIBDIR="$L/pkgconfig:$STAGE$P/share/pkgconfig" PKG_CONFIG_SYSROOT_DIR="$STAGE" PKG_CONFIG_PATH=
RUNT="$CACHE/build/run-target"
printf '#!/bin/sh\nLD_LIBRARY_PATH=%s:%s exec "$@"\n' "$L" "$CXXLIB" > "$RUNT" && chmod +x "$RUNT"

TOOLCHAIN="$CACHE/build/emu-toolchain.cmake"
cat > "$TOOLCHAIN" <<EOF
set(CMAKE_SYSTEM_NAME Linux)
set(CMAKE_SYSTEM_PROCESSOR x86_64)
set(CMAKE_C_COMPILER $T-gcc)
set(CMAKE_CXX_COMPILER $T-g++)
set(CMAKE_AR $T-ar)
set(CMAKE_RANLIB $T-ranlib)
set(CMAKE_STRIP $T-strip)
set(CMAKE_FIND_ROOT_PATH $STAGE)
set(CMAKE_PREFIX_PATH $P)
set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)
set(CMAKE_FIND_ROOT_PATH_MODE_LIBRARY ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_INCLUDE ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_PACKAGE ONLY)
set(CMAKE_CROSSCOMPILING_EMULATOR $RUNT)
set(CMAKE_INSTALL_RPATH $P/lib)
set(CMAKE_BUILD_WITH_INSTALL_RPATH ON) # what is installed keeps /opt/emu/lib (SDL's tests had none)
EOF

# auto: an autotools package, shared, into $STAGE under /opt/emu.
auto() { # stamp src [configure arguments]
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/emu-$name" ] && return
  local b="$CACHE/build/emu-$name"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && "$CACHE/src/$src/configure" --host=x86_64-linux-musl --prefix=$P --libdir=$P/lib --enable-shared --disable-static \
    "$@" > configure.log 2>&1) || fail "$name configure" "$b/configure.log"
  make -C "$b" -j"$JOBS" > "$b/make.log" 2>&1 || fail "$name build" "$b/make.log"
  make -C "$b" install DESTDIR="$STAGE" > "$b/install.log" 2>&1 || fail "$name install" "$b/install.log"
  [ ! -d "$L" ] || find "$L" -name '*.la' -delete # their /opt/emu paths would send libtool to the build machine's /opt
  touch "$CACHE/stamp/emu-$name" && echo "emu: $name"
}

# cmk: a CMake package into $STAGE under /opt/emu.
cmk() { # stamp src [cmake options]
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/emu-$name" ] && return
  local b="$CACHE/build/emu-$name" log="$CACHE/build/emu-$name.log"
  rm -rf "$b"
  cmake -S "$CACHE/src/$src" -B "$b" -G Ninja -DCMAKE_TOOLCHAIN_FILE="$TOOLCHAIN" -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_INSTALL_PREFIX=$P -DCMAKE_INSTALL_LIBDIR=lib "$@" > "$log" 2>&1 || fail "$name configure" "$log"
  ninja -C "$b" -j"$JOBS" >> "$log" 2>&1 || fail "$name build" "$log"
  DESTDIR="$STAGE" ninja -C "$b" install >> "$log" 2>&1 || fail "$name install" "$log"
  touch "$CACHE/stamp/emu-$name" && echo "emu: $name"
}
