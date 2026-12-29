# gtk-stack.sh - the last steps of scripts/gtk.sh (W32-S02): the text and
# drawing stack, gdk-pixbuf, atk and GTK 3 into $STAGE, then the tree for
# /opt/gtk: the shared libraries, the demos, GTK's data, compiled GSettings
# schemas, DejaVu (W15's pinned download) with a fontconfig of its own, and
# a check that every library a program needs is in the tree or musl's;
# since W32-S04 also gedit (gtk-gedit.sh) and Adwaita as PNGs (gtk-icons.sh),
# since W34-S05 Geany (gtk-geany.sh), since W56-S08 libcups for the print
# dialog (libcups.sh), since W50-S04 notifications
# (gtk-notify.sh).
# Sourced by gtk-libs.sh; never run on its own. Docs: WAVE-32-gtk.md.

auto freetype freetype-2.15.0 --with-zlib=yes --with-png=yes --with-bzip2=no --with-harfbuzz=no --with-brotli=no
mes fontconfig fontconfig-2.18.4 -Ddoc=disabled -Dnls=disabled -Dtests=disabled -Dtools=disabled -Dcache-build=disabled \
  --sysconfdir=$P/etc -Ddefault-fonts-dirs=$P/share/fonts -Dcache-dir=/tmp/fontconfig # pango 1.58 wants 2.17 or newer
mes fribidi fribidi-1.0.18 -Ddocs=false -Dtests=false -Dbin=false
mes harfbuzz harfbuzz-15.2.0 -Dfreetype=enabled -Dglib=enabled -Dgobject=disabled -Dcairo=disabled -Dicu=disabled \
  -Dtests=disabled -Ddocs=disabled -Dutilities=disabled -Dintrospection=disabled
mes cairo cairo-1.18.6 -Dxlib=enabled -Dxcb=enabled -Dfreetype=enabled -Dfontconfig=enabled -Dpng=enabled \
  -Dglib=enabled -Dtests=disabled -Dspectre=disabled -Dsymbol-lookup=disabled -Dlzo=disabled
mes pango pango-1.58.2 -Dintrospection=disabled -Dfontconfig=enabled -Dfreetype=enabled -Dcairo=enabled -Dxft=disabled \
  -Dlibthai=disabled -Dsysprof=disabled -Dbuild-testsuite=false -Dbuild-examples=false -Ddocumentation=false -Dman-pages=false
mes gdk-pixbuf gdk-pixbuf-2.44.8 -Dpng=enabled -Djpeg=disabled -Dtiff=disabled -Dothers=disabled -Dbuiltin_loaders=png \
  -Dintrospection=disabled -Dman=false -Dtests=false -Dinstalled_tests=false -Dglycin=disabled -Dgio_sniffing=false -Dthumbnailer=disabled
mes libepoxy libepoxy-1.5.10 -Dglx=yes -Degl=no -Dx11=true -Dtests=false -Ddocs=false # GTK includes epoxy/glx.h; libGL is loaded only if GL is asked for
mes libxml2 libxml2-2.15.4 -Dpython=disabled -Dzlib=enabled -Dicu=disabled -Dreadline=disabled -Dhistory=disabled -Dhttp=disabled -Ddocs=disabled # atk, and gtksourceview later
mes atk at-spi2-core-2.62.2 -Datk_only=true -Dintrospection=disabled -Ddocs=false
if [ ! -f "$CACHE/stamp/gtk-patched" ]; then # each patch says why
  for p in "$ROOT"/user/gtk/patches/gtk3-*.patch; do patch -d "$CACHE/src/gtk-3.24.52" -p1 -s < "$p"; done
  touch "$CACHE/stamp/gtk-patched"
fi
if [ ! -f "$CACHE/stamp/gtk-libcups" ]; then # W56-S08: GTK's print dialog speaks to cupsd; a GTK without it is rebuilt
  . "$ROOT/scripts/libcups.sh"
  DSOFLAGS="$LDFLAGS" libcups "$CACHE/dl" "$CACHE/build/gtk-libcups" "$P" "$STAGE" --enable-shared --disable-static || exit 1
  rm -f "${CACHE:?}/stamp/gtk-gtk"
  touch "$CACHE/stamp/gtk-libcups" && echo "gtk: libcups"
fi
mes gtk gtk-3.24.52 -Dx11_backend=true -Dwayland_backend=false -Dbroadway_backend=false -Dprint_backends=file,cups \
  -Dcolord=no -Dintrospection=false -Ddemos=true -Dexamples=false -Dtests=false -Dinstalled_tests=false \
  -Dgtk_doc=false -Dman=false -Dtracker3=false -Dcloudproviders=false -Dxinerama=yes
. "$ROOT/scripts/gtk-gedit.sh" # W32-S04
. "$ROOT/scripts/gtk-geany.sh" # W34-S05
. "$ROOT/scripts/gtk-notify.sh" # W50-S04
. "$ROOT/scripts/gtk-icons.sh"

# The tree for /opt/gtk: no headers, static archives or pkg-config files.
rm -rf "$OUT" && mkdir -p "$OUT/bin" "$OUT/lib" "$OUT/share/fonts" "$OUT/etc/fonts"
cp -P "$L"/*.so* "$OUT/lib/"
cp "$CXXLIB/libstdc++.so.6" "$CXXLIB/libgcc_s.so.1" "$OUT/lib/" # HarfBuzz is C++
for d in gtk-3.0 gdk-pixbuf-2.0 gedit libpeas-1.0 enchant-2 geany; do [ -d "$L/$d" ] && cp -R "$L/$d" "$OUT/lib/"; done
for b in gtk3-widget-factory gtk3-demo gtk3-demo-application gtk3-icon-browser gtk-query-immodules-3.0 \
  gtk-update-icon-cache gedit geany \
  dbus-daemon dbus-run-session dbus-send dbus-monitor dbus-uuidgen dunst dunstctl dunstify notify-send; do # W50-S04
  [ -f "$STAGE$P/bin/$b" ] && cp "$STAGE$P/bin/$b" "$OUT/bin/"
done
for d in glib-2.0 gtk-3.0 themes icons gedit libgedit-gtksourceview-300 libgedit-tepl-6 gspell enchant-2 geany; do
  [ -d "$STAGE$P/share/$d" ] && cp -R "$STAGE$P/share/$d" "$OUT/share/"
done
glib-compile-schemas "$OUT/share/glib-2.0/schemas"
# W50-S04: the session bus's configuration and service files (dunst is
# activated through them) and dunstrc
cp -R "$STAGE$P/share/dbus-1" "$OUT/share/" && mkdir -p "$OUT/etc/xdg"
cp -R "$STAGE$P/etc/dbus-1" "$OUT/etc/" && cp -R "$STAGE$P/etc/xdg/dunst" "$OUT/etc/xdg/"
"$RUNT" "$STAGE$P/bin/gtk-update-icon-cache" -q -f "$OUT/share/icons/Adwaita" # S04: no scan at start
find "$OUT/bin" "$OUT/lib" -type f \( -name '*.so*' -o -perm -u+x \) -exec "$STRIP" --strip-unneeded {} + 2> /dev/null || true
tar -xjf "$X11C/dl/dejavu-fonts-ttf-2.37.tar.bz2" -C "$CACHE/build" --no-same-owner
cp "$CACHE/build/dejavu-fonts-ttf-2.37/ttf/"DejaVuSans*.ttf "$OUT/share/fonts/" # Sans and Sans Mono
cp "$ROOT/user/gtk/fonts.conf" "$OUT/etc/fonts/fonts.conf"
cp "$ROOT/user/gtk/gtk.env" "$OUT/gtk.env"
# user/gtk's own programs (W32-S06: gtkbench for make gtk-bench)
for c in "$ROOT"/user/gtk/*.c; do
  # shellcheck disable=SC2046 # pkg-config's words are separate flags
  "$CC" $CFLAGS $CPPFLAGS -o "$OUT/bin/$(basename "$c" .c)" "$c" $(pkg-config --cflags --libs gtk+-3.0) $LDFLAGS
  "$STRIP" "$OUT/bin/$(basename "$c" .c)"
done

# Every NEEDED library of every program and library is in the tree, or musl's.
missing=$(for f in "$OUT"/bin/* "$OUT"/lib/*.so* $(find "$OUT/lib" -mindepth 2 -name '*.so'); do
  [ -L "$f" ] && continue
  "$T-readelf" -d "$f" 2> /dev/null | sed -n 's/.*NEEDED.*\[\(.*\)\]/\1/p'
done | sort -u | while read -r n; do [ "$n" = libc.so ] || [ -e "$OUT/lib/$n" ] || [ -e "$OUT/lib/gedit/$n" ] || echo "$n"; done)
[ -z "$missing" ] || { echo "gtk: not in the tree: $missing"; exit 1; }
echo "gtk: $(ls "$OUT/lib" | grep -c '\.so') libraries, $(ls "$OUT/bin" | tr '\n' ' '), $(du -sh "$OUT" | cut -f1) -> $OUT"
