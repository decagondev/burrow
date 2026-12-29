# qt-xcb.sh - what Qt's xcb platform links (W32-S05), sourced by
# scripts/qt.sh before the Burrow build: the xcb-util libraries (xcb-util,
# -image, -keysyms, -wm for ICCCM, -renderutil, -cursor, which Qt 6.5 and
# later want for its cursors) and libxkbcommon with its X11 half, static
# for musl with the ports' toolchain into $XCBP, over libxcb and its
# extensions in W16's X sysroot. libxkbcommon reads Xorg's keymap data at
# /opt/x11/share/X11/xkb (on the X disk since W32-S01) and its grammar
# needs bison, built for the host here. The xcb-util sources and pins are
# W24's (scripts/browser.sh), the others as first downloaded on
# 2026-11-25 (bison's matches GNU's published sum). Each step leaves a
# stamp; never run on its own. Docs: WAVE-32-gtk.md, PORTING.md's Qt section.

XSYS="${X11_CACHE:-$HOME/.cache/burrow-x11}/sysroot"
XCBP="$CACHE/xcb-prefix"
NETDL="${NET_CACHE:-$HOME/.cache/burrow-net}/dl"
# file sha256 url
XCB_SOURCES="
xcb-util-0.4.1.tar.xz 5abe3bbbd8e54f0fa3ec945291b7e8fa8cfd3cccc43718f8758430f94126e512 https://xorg.freedesktop.org/archive/individual/lib/xcb-util-0.4.1.tar.xz
xcb-util-image-0.4.1.tar.xz ccad8ee5dadb1271fd4727ad14d9bd77a64e505608766c4e98267d9aede40d3d https://xorg.freedesktop.org/archive/individual/lib/xcb-util-image-0.4.1.tar.xz
xcb-util-keysyms-0.4.1.tar.xz 7c260a5294412aed429df1da2f8afd3bd07b7cba3fec772fba15a613a6d5c638 https://xorg.freedesktop.org/archive/individual/lib/xcb-util-keysyms-0.4.1.tar.xz
xcb-util-wm-0.4.2.tar.xz 62c34e21d06264687faea7edbf63632c9f04d55e72114aa4a57bb95e4f888a0b https://xorg.freedesktop.org/archive/individual/lib/xcb-util-wm-0.4.2.tar.xz
xcb-util-renderutil-0.3.10.tar.xz 3e15d4f0e22d8ddbfbb9f5d77db43eacd7a304029bf25a6166cc63caa96d04ba https://xorg.freedesktop.org/archive/individual/lib/xcb-util-renderutil-0.3.10.tar.xz
xcb-util-cursor-0.1.6.tar.xz fdeb8bd127873519be5cc70dcd0d3b5d33b667877200f9925a59fdcad8f7a933 https://xorg.freedesktop.org/archive/individual/lib/xcb-util-cursor-0.1.6.tar.xz
libxkbcommon-xkbcommon-1.13.2.tar.gz acc4d5f7c3cbba5f9f8d08d8bdbeede84ecede46792f47929aa9321873385528 https://github.com/xkbcommon/libxkbcommon/archive/refs/tags/xkbcommon-1.13.2.tar.gz
bison-3.8.2.tar.xz 9bba0214ccf7f1079c5d59210045227bcf619519840ebfa80cd3849cff5a5bf2 https://ftp.gnu.org/gnu/bison/bison-3.8.2.tar.xz
"
[ -f "$XSYS/lib/libxcb.a" ] || { echo "qt: no static libxcb in $XSYS (make x11 builds it)"; exit 1; }
MESON="$CACHE/venv/bin/meson" # libxkbcommon builds with meson: the same pin as scripts/gtk.sh's
[ "$("$MESON" --version 2> /dev/null)" = 1.12.1 ] || { python3 -m venv "$CACHE/venv" && "$CACHE/venv/bin/pip" -q install meson==1.12.1; }
while read -r file sum url; do
  [ -n "$file" ] || continue
  [ -f "$CACHE/dl/$file" ] || [ ! -f "$NETDL/$file" ] || cp "$NETDL/$file" "$CACHE/dl/$file"
  fetch "$url" "$file" "$sum"
  [ -f "$CACHE/src/.$file" ] || { tar -xf "$CACHE/dl/$file" -C "$CACHE/src" --no-same-owner && touch "$CACHE/src/.$file"; }
done <<< "$XCB_SOURCES"

if [ ! -x "$CACHE/host-tools/bin/bison" ]; then # libxkbcommon's parser
  b="$CACHE/build/bison" && rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && "$CACHE/src/bison-3.8.2/configure" --prefix="$CACHE/host-tools" > configure.log 2>&1 &&
    make -j"$JOBS" > make.log 2>&1 && make install > install.log 2>&1) || { tail -30 "$b"/*.log; exit 1; }
  echo "qt: bison for the host"
fi

XPC="$XCBP/lib/pkgconfig:$XSYS/lib/pkgconfig:$XSYS/share/pkgconfig"
xauto() { # stamp src: a static autotools package into $XCBP
  [ -f "$CACHE/stamp/xcb-$1" ] && return
  local b="$CACHE/build/xcb-$1"
  rm -rf "$b" && mkdir -p "$b" "$CACHE/stamp"
  (cd "$b" && PKG_CONFIG_LIBDIR="$XPC" PKG_CONFIG_PATH= CC="$CROSS/bin/x86_64-linux-musl-gcc" \
    "$CACHE/src/$2/configure" --host=x86_64-linux-musl --prefix="$XCBP" --enable-static --disable-shared > configure.log 2>&1 &&
    make -j"$JOBS" > make.log 2>&1 && make install > install.log 2>&1) || { tail -30 "$b"/*.log; exit 1; }
  touch "$CACHE/stamp/xcb-$1" && echo "qt: $1"
}
xauto util xcb-util-0.4.1
xauto image xcb-util-image-0.4.1
xauto keysyms xcb-util-keysyms-0.4.1
xauto wm xcb-util-wm-0.4.2
xauto renderutil xcb-util-renderutil-0.3.10
xauto cursor xcb-util-cursor-0.1.6

if [ ! -f "$CACHE/stamp/xcb-xkbcommon" ]; then
  cat > "$CACHE/xkb-cross.ini" <<EOF
[binaries]
c = '$CROSS/bin/x86_64-linux-musl-gcc'
ar = '$CROSS/bin/x86_64-linux-musl-ar'
strip = '$CROSS/bin/x86_64-linux-musl-strip'
pkg-config = 'pkg-config'
[properties]
pkg_config_libdir = '$XPC'
[host_machine]
system = 'linux'
cpu_family = 'x86_64'
cpu = 'x86_64'
endian = 'little'
EOF
  b="$CACHE/build/xcb-xkbcommon"
  rm -rf "$b"
  PATH="$CACHE/host-tools/bin:$PATH" "$MESON" setup "$b" "$CACHE/src/libxkbcommon-xkbcommon-1.13.2" \
    --cross-file "$CACHE/xkb-cross.ini" --prefix="$XCBP" --libdir=lib --buildtype=release -Ddefault_library=static \
    -Denable-x11=true -Denable-wayland=false -Denable-docs=false -Denable-tools=false -Denable-xkbregistry=false \
    -Denable-bash-completion=false -Dxkb-config-root=/opt/x11/share/X11/xkb \
    -Dx-locale-root=/opt/x11/share/X11/locale > "$b.log" 2>&1 &&
    PATH="$CACHE/host-tools/bin:$PATH" ninja -C "$b" -j"$JOBS" libxkbcommon.a libxkbcommon-x11.a >> "$b.log" 2>&1 &&
    "$MESON" install -C "$b" --no-rebuild >> "$b.log" 2>&1 || # only the libraries: its tests link static libxcb without libXau
    { tail -30 "$b.log"; exit 1; }
  touch "$CACHE/stamp/xcb-xkbcommon" && echo "qt: libxkbcommon"
fi

if [ ! -f "$CACHE/stamp/xcb-libcups" ]; then # W56-S08: Qt's print dialog
  . "$ROOT/scripts/libcups.sh"
  CC="$CROSS/bin/x86_64-linux-musl-gcc" CXX="$CROSS/bin/x86_64-linux-musl-g++" AR="$CROSS/bin/x86_64-linux-musl-ar" \
    RANLIB="$CROSS/bin/x86_64-linux-musl-ranlib" libcups "$CACHE/dl" "$CACHE/build/libcups" "$XCBP" "" --enable-static --disable-shared
  touch "$CACHE/stamp/xcb-libcups" && echo "qt: libcups"
fi

# One sysroot for Qt's CMake (CMAKE_FIND_ROOT_PATH in qt.sh's toolchain):
# the X sysroot's and the prefix's libraries, headers and pkg-config files,
# the latter rewritten to name it as /, as CMake looks for every path under
# its roots and never on the build machine (a root of / found the host's
# /usr/include/X11).
XROOT="$CACHE/xcb-sysroot"
rm -rf "$XROOT" && mkdir -p "$XROOT/lib/pkgconfig" "$XROOT/share/pkgconfig" "$XROOT/include"
for d in "$XSYS" "$XCBP"; do
  cp -a "$d/include/." "$XROOT/include/"
  cp -a "$d"/lib/*.a "$XROOT/lib/"
  cp -a "$d/lib/pkgconfig/." "$XROOT/lib/pkgconfig/"
  [ ! -d "$d/share/pkgconfig" ] || cp -a "$d/share/pkgconfig/." "$XROOT/share/pkgconfig/"
done
sed -i "s|$XSYS|/|g; s|$XCBP|/|g" "$XROOT"/lib/pkgconfig/*.pc "$XROOT"/share/pkgconfig/*.pc
XPC="$XROOT/lib/pkgconfig:$XROOT/share/pkgconfig"
# libxcb is static and needs libXau and libXdmcp (its Requires.private);
# Qt's FindXCB links only the libxcb.a it finds, so their objects go into
# this sysroot's copy of it
a="$CACHE/build/xcb-auth-objs" && rm -rf "$a" && mkdir -p "$a"
(cd "$a" && "$CROSS/bin/x86_64-linux-musl-ar" x "$XSYS/lib/libXau.a" && "$CROSS/bin/x86_64-linux-musl-ar" x "$XSYS/lib/libXdmcp.a" &&
  "$CROSS/bin/x86_64-linux-musl-ar" rs "$XROOT/lib/libxcb.a" ./*.o) || { echo "qt: could not add libXau to libxcb.a"; exit 1; }
