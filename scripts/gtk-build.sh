# gtk-build.sh - the build steps of scripts/gtk.sh (W32-S02), sourced by it
# with the pinned sources unpacked in $CACHE/src. Everything installs with
# prefix /opt/gtk into $STAGE (DESTDIR), and pkg-config looks there through
# its sysroot; every shared object gets the rpath /opt/gtk/lib. Programs the
# build runs for the target (meson's checks) run on the host through musl's
# loader with $STAGE's libraries; glib's generators run from $HOST. Each
# step leaves a stamp. Never run on its own. Docs: WAVE-32-gtk.md.

L="$STAGE$P/lib"
export PATH="$HOST/bin:$PATH"
export CC="$T-gcc" CXX="$T-g++" AR="$T-ar" RANLIB="$T-ranlib" STRIP="$T-strip" CC_FOR_BUILD=gcc
export CFLAGS="-O2" CPPFLAGS="-I$STAGE$P/include" LDFLAGS="-L$L -Wl,-rpath,$P/lib -Wl,-rpath-link,$L -Wl,-rpath-link,$GCCC/build/cross/x86_64-linux-musl/lib64"
export PKG_CONFIG_LIBDIR="$L/pkgconfig:$STAGE$P/share/pkgconfig" PKG_CONFIG_SYSROOT_DIR="$STAGE" PKG_CONFIG_PATH=
RUNT="$CACHE/build/run-target"
CXXLIB="$GCCC/build/cross/x86_64-linux-musl/lib64" # libstdc++ and libgcc_s, for HarfBuzz (shipped in /opt/gtk/lib)
printf '#!/bin/sh\nLD_LIBRARY_PATH=%s:%s exec "$@"\n' "$L" "$CXXLIB" > "$RUNT" && chmod +x "$RUNT"

CROSS="$CACHE/build/gtk-cross.ini"
cat > "$CROSS" <<EOF
[binaries]
c = '$T-gcc'
cpp = '$T-g++'
ar = '$T-ar'
strip = '$T-strip'
pkg-config = 'pkg-config'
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

# auto: an autotools package, shared, into $STAGE under /opt/gtk.
auto() { # stamp src [configure arguments]
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/gtk-$name" ] && return
  local b="$CACHE/build/gtk-$name"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && "$CACHE/src/$src/configure" --host=x86_64-linux-musl --prefix=$P --enable-shared --disable-static \
    "$@" > configure.log 2>&1) || fail "$name configure" "$b/configure.log"
  make -C "$b" -j"$JOBS" > "$b/make.log" 2>&1 || fail "$name build" "$b/make.log"
  make -C "$b" install DESTDIR="$STAGE" > "$b/install.log" 2>&1 || fail "$name install" "$b/install.log"
  [ ! -d "$L" ] || find "$L" -name '*.la' -delete # their /opt/gtk paths would send libtool to the build machine's /opt
  touch "$CACHE/stamp/gtk-$name" && echo "gtk: $name"
}

# mes: a meson package, shared, into $STAGE under /opt/gtk.
mes() { # stamp src [meson options]
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/gtk-$name" ] && return
  local b="$CACHE/build/gtk-$name" log="$CACHE/build/gtk-$name.log"
  rm -rf "$b"
  "$MESON" setup "$b" "$CACHE/src/$src" --cross-file "$CROSS" --prefix=$P --libdir=lib --buildtype=release \
    --wrap-mode=nodownload "$@" > "$log" 2>&1 || fail "$name setup" "$log"
  ninja -C "$b" -j"$JOBS" >> "$log" 2>&1 || fail "$name build" "$log"
  DESTDIR="$STAGE" ninja -C "$b" install >> "$log" 2>&1 || fail "$name install" "$log"
  touch "$CACHE/stamp/gtk-$name" && echo "gtk: $name"
}

. "$ROOT/scripts/gtk-libs.sh"
