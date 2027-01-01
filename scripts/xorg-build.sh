# xorg-build.sh - the build steps of scripts/xorg.sh (W32-S01), sourced by
# it with the toolchain in CC/AR and the pinned sources unpacked in
# $CACHE/src. Libraries go static and -fPIC into $SYS; the server, its
# drivers and the keyboard tools install under /opt/x11 into $STAGE, which
# is copied into the X tree at the end. Each step leaves a stamp, so a rerun
# picks up where a failure stopped. Never run on its own.
# Docs: docs/04-plan/waves/WAVE-32-gtk.md.

CROSS="$CACHE/build/cross.ini"
cat > "$CROSS" <<EOF
[binaries]
c = '$T-gcc'
cpp = '$T-g++'
ar = '$T-ar'
strip = '$T-strip'
pkg-config = 'pkg-config'
[built-in options]
c_args = ['-O2', '-fPIC', '-I$SYS/include']
c_link_args = ['-L$SYS/lib']
[properties]
pkg_config_libdir = '$SYS/lib/pkgconfig:$SYS/share/pkgconfig'
[host_machine]
system = 'linux'
cpu_family = 'x86_64'
cpu = 'x86_64'
endian = 'little'
EOF

# auto: an autotools package from $CACHE/src/<src>, static into $SYS.
auto() { # stamp src [configure arguments]
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/xorg-$name" ] && return
  local b="$CACHE/build/$name"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && "$CACHE/src/$src/configure" --host=x86_64-linux-musl --prefix="$SYS" \
    --disable-shared --enable-static "$@" > configure.log 2>&1) || fail "$name configure" "$b/configure.log"
  make -C "$b" -j"$JOBS" > "$b/make.log" 2>&1 || fail "$name build" "$b/make.log"
  make -C "$b" install > "$b/install.log" 2>&1 || fail "$name install" "$b/install.log"
  touch "$CACHE/stamp/xorg-$name" && echo "xorg: $name"
}

# mes: a meson package, static into $SYS, or with prefix=/opt/x11 into
# $STAGE when its first argument is "stage".
mes() { # [stage] stamp src [meson options]
  local where=sys
  [ "$1" = stage ] && { where=stage; shift; }
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/xorg-$name" ] && return
  local b="$CACHE/build/$name" prefix="$SYS" dest=""
  [ $where = stage ] && { prefix=$P; dest="$STAGE"; }
  rm -rf "$b"
  "$MESON" setup "$b" "$CACHE/src/$src" --cross-file "$CROSS" --prefix="$prefix" --libdir=lib \
    --default-library=static -Dprefer_static=true --buildtype=release "$@" > "$CACHE/build/$name.log" 2>&1 || fail "$name setup" "$CACHE/build/$name.log"
  ninja -C "$b" -j"$JOBS" >> "$CACHE/build/$name.log" 2>&1 || fail "$name build" "$CACHE/build/$name.log"
  DESTDIR="$dest" ninja -C "$b" install >> "$CACHE/build/$name.log" 2>&1 || fail "$name install" "$CACHE/build/$name.log"
  touch "$CACHE/stamp/xorg-$name" && echo "xorg: $name"
}

if [ ! -f "$CACHE/stamp/xorg-zlib" ]; then
  rm -rf "$CACHE/build/zlib" && cp -R "$CACHE/src/zlib-1.3.1" "$CACHE/build/zlib"
  (cd "$CACHE/build/zlib" && ./configure --static --prefix="$SYS" > configure.log 2>&1 && make -j"$JOBS" > make.log 2>&1 &&
    make install > install.log 2>&1) || fail zlib "$CACHE/build/zlib/make.log"
  touch "$CACHE/stamp/xorg-zlib" && echo "xorg: zlib"
fi
if [ ! -f "$CACHE/stamp/xorg-libcrypto" ]; then # SHA-1 for the server's glyph cache
  b="$CACHE/build/openssl" && rm -rf "$b" && cp -R "$CACHE/src/openssl-3.5.9" "$b"
  (cd "$b" && ./Configure linux-x86_64 --prefix="$SYS" --libdir=lib no-shared no-module no-tests no-apps no-docs \
    no-engine no-dso no-async -fPIC > configure.log 2>&1 && make -j"$JOBS" build_libs > make.log 2>&1 &&
    make install_dev > install.log 2>&1) || fail libcrypto "$b/make.log"
  touch "$CACHE/stamp/xorg-libcrypto" && echo "xorg: libcrypto"
fi
auto freetype freetype-2.13.3 --with-zlib=yes --with-png=no --with-bzip2=no --with-harfbuzz=no --with-brotli=no
auto xorgproto xorgproto-2024.1
auto xtrans xtrans-1.5.2
auto libXau libXau-1.0.12
auto libXdmcp libXdmcp-1.1.5 --disable-docs
auto pthread-stubs libpthread-stubs-0.5
auto xcb-proto xcb-proto-1.17.0 PYTHON=python3
auto libxcb libxcb-1.17.0 --disable-devel-docs --without-doxygen PYTHON=python3
auto libX11 libX11-1.8.12 --enable-malloc0returnsnull --disable-specs --without-xmlto --without-fop --disable-xf86bigfont
auto libfontenc libfontenc-1.1.8 --with-encodingsdir=$P/fonts/encodings
auto libXfont2 libXfont2-2.0.10 --disable-devel-docs --without-xmlto --disable-fc --enable-freetype
mes pixman pixman-0.46.4 -Dtests=disabled -Ddemos=disabled -Dgtk=disabled -Dlibpng=disabled
mes libxkbfile libxkbfile-1.2.0
mes libxcvt libxcvt-0.1.3
# libxcvt's meson makes only a shared library: the same one file, static.
if [ ! -f "$CACHE/stamp/xorg-libxcvt-static" ]; then
  $CC $CFLAGS -I"$CACHE/src/libxcvt-0.1.3/include" -c -o "$CACHE/build/libxcvt.o" "$CACHE/src/libxcvt-0.1.3/lib/libxcvt.c"
  rm -f "$SYS"/lib/libxcvt.so* && $AR rcs "$SYS/lib/libxcvt.a" "$CACHE/build/libxcvt.o"
  touch "$CACHE/stamp/xorg-libxcvt-static" && echo "xorg: libxcvt static"
fi
mes libevdev libevdev-1.14.0 -Dtests=disabled -Ddocumentation=disabled
auto mtdev mtdev-1.1.7
# libpciaccess: xf86-video-fbdev's maintained path assumes a server built
# with it. Burrow has no /sys, so it finds no PCI devices, and fbdev probes
# /dev/fb0 by name.
mes libpciaccess libpciaccess-0.19 -Dzlib=disabled
if [ ! -f "$CACHE/stamp/xorg-udevstub" ]; then
  $CC $CFLAGS -c -o "$CACHE/build/udevstub.o" "$ROOT/user/x11/xorg/udevstub.c"
  $AR rcs "$SYS/lib/libudev.a" "$CACHE/build/udevstub.o"
  cp "$ROOT/user/x11/xorg/libudev.h" "$SYS/include/"
  printf 'prefix=%s\nName: libudev\nDescription: Burrow stub\nVersion: 252\nLibs: -L${prefix}/lib -ludev\nCflags: -I${prefix}/include\n' \
    "$SYS" > "$SYS/lib/pkgconfig/libudev.pc"
  touch "$CACHE/stamp/xorg-udevstub" && echo "xorg: udevstub"
fi

mkdir -p "$STAGE"
. "$ROOT/scripts/xorg-gl.sh"
. "$ROOT/scripts/xorg-server.sh"
