# vnc-build.sh - x11vnc and LibVNCServer for /opt/emu (W56-S06), sourced by
# scripts/rdp.sh after FreeRDP with emu-build.sh's auto and cmk defined, the
# X libraries and OpenSSL in $STAGE and the sources unpacked: x11vnc shares
# a running X display over VNC, `remote-desktop vnc on` runs it on loopback
# only, and ssh carries it. x11vnc links OpenSSL because its sources do not
# build without; LibVNCServer does not, as VNC's password check is DES, which
# OpenSSL has only in the legacy provider scripts/rdp.sh leaves out (every
# password was refused): its own DES is used. x11vnc's published archive has no configure; autoreconf on the
# host makes it (autoconf, automake, pkg-config).
# Never run on its own. Docs: docs/06-guides/REMOTE_DESKTOP.md.

cmk libvncserver "libvncserver-LibVNCServer-$LIBVNC" \
  -DWITH_LZO=OFF -DWITH_JPEG=OFF -DWITH_PNG=OFF -DWITH_SDL=OFF -DWITH_GTK=OFF -DWITH_LIBSSHTUNNEL=OFF \
  -DWITH_GNUTLS=OFF -DWITH_OPENSSL=OFF -DWITH_SYSTEMD=OFF -DWITH_GCRYPT=OFF -DWITH_FFMPEG=OFF \
  -DWITH_TIGHTVNC_FILETRANSFER=OFF -DWITH_WEBSOCKETS=OFF -DWITH_SASL=OFF -DWITH_XCB=OFF \
  -DWITH_EXAMPLES=OFF -DWITH_TESTS=OFF -DWITH_QT=OFF
if [ ! -f "$CACHE/src/x11vnc-$X11VNC/configure" ]; then
  command -v autoreconf > /dev/null || { echo "vnc: no autoreconf on the host (autoconf, automake)"; exit 1; }
  (cd "$CACHE/src/x11vnc-$X11VNC" && autoreconf -fi > "$CACHE/build/x11vnc-autoreconf.log" 2>&1) ||
    fail "x11vnc autoreconf" "$CACHE/build/x11vnc-autoreconf.log"
fi
auto x11vnc "x11vnc-$X11VNC" --with-x --x-includes="$STAGE$P/include" --x-libraries="$L" --with-ssl --with-crypto \
  --without-avahi --without-v4l --without-uinput --without-fbdev --without-drm --without-xcomposite

cp "$STAGE$P/bin/x11vnc" "$OUT/bin/" && "$T-strip" --strip-unneeded "$OUT/bin/x11vnc"
for f in "$L"/libvncserver.so* "$L"/libvncclient.so*; do
  cp -P "$f" "$OUT/lib/"
  [ -L "$f" ] || "$T-strip" --strip-unneeded "$OUT/lib/$(basename "$f")"
done
echo "vnc: x11vnc $X11VNC over LibVNCServer $LIBVNC -> $OUT/bin/x11vnc"
