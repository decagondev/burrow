# gtk-libs.sh - the packages of scripts/gtk.sh (W32-S02) in build order,
# sourced by gtk-build.sh with auto and mes defined: the host's glib tools,
# the X client libraries, the C libraries, glib, the text and drawing
# stack, gdk-pixbuf, atk, GTK 3, then the tree for /opt/gtk. Never run on
# its own. Docs: docs/04-plan/waves/WAVE-32-gtk.md.

# glib's generators (glib-compile-resources, glib-mkenums, ...) for the host,
# with libffi and PCRE2 of their own so nothing depends on the host's.
if [ ! -f "$CACHE/stamp/gtk-host-glib" ]; then
  for d in libffi-3.8.1 pcre2-10.49; do
    b="$CACHE/build/host-$d" && rm -rf "$b" && mkdir -p "$b"
    (cd "$b" && env -u CC -u CXX -u AR -u RANLIB -u CFLAGS -u CPPFLAGS -u LDFLAGS -u PKG_CONFIG_LIBDIR -u PKG_CONFIG_SYSROOT_DIR \
      "$CACHE/src/$d/configure" --prefix="$HOST" --libdir="$HOST/lib" --disable-shared --enable-static --with-pic > configure.log 2>&1 &&
      make -j"$JOBS" > make.log 2>&1 && make install > install.log 2>&1) || fail "host $d" "$b/make.log"
  done
  b="$CACHE/build/host-glib" && rm -rf "$b"
  env -u CC -u CXX -u AR -u RANLIB -u CFLAGS -u CPPFLAGS -u LDFLAGS -u PKG_CONFIG_SYSROOT_DIR \
    PKG_CONFIG_LIBDIR="$HOST/lib/pkgconfig:/usr/lib/x86_64-linux-gnu/pkgconfig:/usr/share/pkgconfig" \
    "$MESON" setup "$b" "$CACHE/src/glib-2.90.1" --prefix="$HOST" --libdir=lib --default-library=static --buildtype=release \
    --wrap-mode=nodownload -Dtests=false -Dintrospection=disabled -Dnls=disabled -Dlibmount=disabled -Dselinux=disabled \
    -Dlibelf=disabled -Dsysprof=disabled -Dman-pages=disabled -Ddocumentation=false > "$b.log" 2>&1 || fail "host glib setup" "$b.log"
  (ninja -C "$b" -j"$JOBS" && ninja -C "$b" install) >> "$b.log" 2>&1 || fail "host glib" "$b.log"
  touch "$CACHE/stamp/gtk-host-glib" && echo "gtk: host glib tools"
fi

# The X client libraries, shared this time.
auto xorgproto xorgproto-2024.1
auto xtrans xtrans-1.5.2
auto libXau libXau-1.0.12
auto libXdmcp libXdmcp-1.1.5 --disable-docs
auto pthread-stubs libpthread-stubs-0.5
auto xcb-proto xcb-proto-1.17.0 PYTHON=python3
auto libxcb libxcb-1.17.0 --disable-devel-docs --without-doxygen PYTHON=python3
auto libX11 libX11-1.8.12 --enable-malloc0returnsnull --disable-specs --without-xmlto --without-fop --disable-xf86bigfont
for x in libXext-1.3.6 libXrender-0.9.12 libXfixes-6.0.2 libXi-1.8.4 libXrandr-1.5.5 libXcursor-1.2.3 libXdamage-1.1.7 \
  libXcomposite-0.4.7 libXinerama-1.1.5 libXtst-1.2.6; do
  auto "${x%-*}" "$x" --enable-malloc0returnsnull --disable-specs --disable-docs --without-xmlto --without-fop --without-asciidoc
done
# W48-S08: X session management, which Avalonia's X11 platform loads at start.
auto libICE libICE-1.1.2 --disable-docs --disable-specs --without-xmlto --without-fop
auto libSM libSM-1.2.6 --disable-docs --without-xmlto --without-fop --without-libuuid

# The C libraries.
if [ ! -f "$CACHE/stamp/gtk-zlib" ]; then
  b="$CACHE/build/gtk-zlib" && rm -rf "$b" && cp -R "$CACHE/src/zlib-1.3.1" "$b"
  (cd "$b" && ./configure --prefix=$P --shared > configure.log 2>&1 && make -j"$JOBS" > make.log 2>&1 &&
    make install DESTDIR="$STAGE" > install.log 2>&1) || fail zlib "$b/make.log"
  touch "$CACHE/stamp/gtk-zlib" && echo "gtk: zlib"
fi
auto expat expat-2.6.4 --without-docbook --without-examples --without-tests --without-xmlwf
auto libffi libffi-3.8.1 --libdir=$P/lib # its default is lib64
auto pcre2 pcre2-10.49 --enable-jit
auto libpng libpng-1.6.59
mes pixman pixman-0.46.4 -Dtests=disabled -Ddemos=disabled -Dgtk=disabled -Dlibpng=disabled
mes glib glib-2.90.1 -Dtests=false -Dintrospection=disabled -Dnls=disabled -Dlibmount=disabled -Dselinux=disabled \
  -Dlibelf=disabled -Dsysprof=disabled -Dman-pages=disabled -Ddocumentation=false
# Builds find glib's generators through glib's pkg-config file, in the
# staging tree: there they are the host's, as a Burrow program run on the
# host would load the host's libglib (never shipped: /opt/gtk/bin is GTK's).
for g in glib-compile-resources glib-compile-schemas glib-genmarshal glib-mkenums gdbus-codegen gio-querymodules; do
  [ -e "$HOST/bin/$g" ] && ln -sf "$HOST/bin/$g" "$STAGE$P/bin/$g"
done

. "$ROOT/scripts/gtk-stack.sh"
