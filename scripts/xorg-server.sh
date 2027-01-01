# xorg-server.sh - the last steps of scripts/xorg.sh (W32-S01): the X.Org
# server (the Xorg DDX, and since W56-S06 Xvfb, a screen in memory for a
# desktop without a monitor; OpenGL and DRM as xorg-gl.sh says; no udev, logind or XDMCP), xkbcomp and xkeyboard-config into $STAGE under /opt/x11, then the
# fbdev and evdev drivers against the staged server, and the result copied
# into the X tree with user/x11/xorg/xorg.conf. Sourced by xorg-build.sh;
# never run on its own. Docs: docs/04-plan/waves/WAVE-32-gtk.md.

mes stage "xserver-xvfb$GL" xorg-server-21.1.26 -Dxorg=true -Dxvfb=true -Dxnest=false -Dxwin=false -Dxquartz=false \
  -Dxephyr=false -Ddri1=false "${GLOPTS[@]}" \
  -Dudev=false -Dudev_kms=false -Dhal=false -Dsystemd_logind=false -Dpciaccess=true -Dint10=false \
  -Dvgahw=false -Ddga=true -Dagp=false -Dxdmcp=false -Dxdm-auth-1=false -Dsecure-rpc=false \
  -Dxselinux=false -Dsha1=libcrypto -Ddocs=false -Ddevel-docs=false -Dlinux_apm=false -Dlinux_acpi=false \
  -Dxf86-input-inputtest=false -Dlisten_tcp=false -Dmitshm=true -Dxvmc=false -Dsuid_wrapper=false \
  -Dxkb_dir=$P/share/X11/xkb -Dxkb_output_dir=/tmp -Dxkb_bin_dir=$P/bin -Dlog_dir=/tmp \
  -Ddefault_font_path=$P/fonts/misc

# The drivers build against the staged server's headers and pkg-config file.
XPC="$SYS/lib/pkgconfig/xorg-server.pc"
sed "s|^prefix=.*|prefix=$STAGE$P|" "$STAGE$P/lib/pkgconfig/xorg-server.pc" > "$XPC"
drv() { # stamp src [configure arguments]
  local name=$1 src=$2
  shift 2
  [ -f "$CACHE/stamp/xorg-$name" ] && return
  local b="$CACHE/build/$name"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && "$CACHE/src/$src/configure" --host=x86_64-linux-musl --prefix=$P --enable-shared --disable-static \
    --with-xorg-module-dir=$P/lib/xorg/modules "$@" > configure.log 2>&1) || fail "$name configure" "$b/configure.log"
  make -C "$b" -j"$JOBS" > "$b/make.log" 2>&1 || fail "$name build" "$b/make.log"
  make -C "$b" install DESTDIR="$STAGE" > "$b/install.log" 2>&1 || fail "$name install" "$b/install.log"
  touch "$CACHE/stamp/xorg-$name" && echo "xorg: $name"
}
drv "fbdev$GL" xf86-video-fbdev-0.5.1
drv "evdev$GL" xf86-input-evdev-2.11.0 --with-sdkdir=$P/include/xorg

if [ ! -f "$CACHE/stamp/xorg-xkbcomp" ]; then
  b="$CACHE/build/xkbcomp" && rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && "$CACHE/src/xkbcomp-1.5.0/configure" --host=x86_64-linux-musl --prefix=$P LDFLAGS="$LDFLAGS -static" PKG_CONFIG="pkg-config --static" \
    > configure.log 2>&1 && make -j"$JOBS" > make.log 2>&1 && make install DESTDIR="$STAGE" > install.log 2>&1) ||
    fail xkbcomp "$b/make.log"
  touch "$CACHE/stamp/xorg-xkbcomp" && echo "xorg: xkbcomp"
fi
mes stage xkeyboard-config xkeyboard-config-2.48 -Dxorg-rules-symlinks=false -Dcompat-rules=false -Dnls=false \
  -Ddatadir=share

# Into the X tree: the server, xkbcomp, the drivers, the keyboard data.
mkdir -p "$OUT/bin" "$OUT/lib/xorg" "$OUT/share/X11" "$OUT/etc/X11"
cp "$STAGE$P/bin/Xorg" "$STAGE$P/bin/Xvfb" "$STAGE$P/bin/xkbcomp" "$OUT/bin/"
"$STRIP" "$OUT/bin/Xorg" "$OUT/bin/Xvfb" "$OUT/bin/xkbcomp"
rm -rf "$OUT/lib/xorg/modules" "$OUT/share/X11/xkb"
cp -R "$STAGE$P/lib/xorg/modules" "$OUT/lib/xorg/"
find "$OUT/lib/xorg/modules" -name '*.la' -delete
find "$OUT/lib/xorg/modules" -name '*.so' -exec "$STRIP" --strip-unneeded {} +
cp -R "$STAGE$P/share/xkeyboard-config-2" "$OUT/share/X11/xkb" # its X11/xkb link is absolute
cp "$ROOT/user/x11/xorg/xorg.conf" "$OUT/etc/X11/xorg.conf"
for x in Xorg Xvfb; do
  interp=$("$T-readelf" -l "$OUT/bin/$x" | grep -o '/lib/ld-musl-x86_64.so.1' || true)
  [ -n "$interp" ] || { echo "xorg: $x does not run through musl's loader"; exit 1; }
  needed=$("$T-readelf" -d "$OUT/bin/$x" | grep NEEDED | grep -v 'libc.so' || true)
  [ "$x$GL" != Xvfb-gl ] || needed=$(grep -v 'libGL.so.1' <<< "$needed" || true) # GLX is in it, not a module; remote-desktop's disk has libGL
  [ -z "$needed" ] || { echo "xorg: $x needs more than libc.so:"; echo "$needed"; exit 1; }
done
echo "xorg: $OUT/bin/Xorg ($(du -k "$OUT/bin/Xorg" | cut -f1) KiB), modules: $(cd "$OUT/lib/xorg/modules" && find . -name '*.so' | sort | tr '\n' ' ')"
