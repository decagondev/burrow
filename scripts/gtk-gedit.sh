# gtk-gedit.sh - gedit and the libraries it needs (W32-S04), sourced by
# scripts/gtk-stack.sh once GTK is in $STAGE: ICU (a host build first, which
# the cross build takes its tools and data from), enchant with no providers
# (gspell asks it; no dictionaries, so nothing is marked misspelt), gspell,
# libhandy, gsettings-desktop-schemas, libpeas 1 (C plugins only: no Python
# or Lua loaders), gedit's own libgedit-gfls, -amtk, -gtksourceview and
# -tepl, and gedit with its C plugins. gettext's msgfmt runs on the host
# (gedit merges translations into its .desktop and plugin files). Each step
# leaves a stamp; never run on its own. Docs: WAVE-32-gtk.md, PORTING.md.

if [ ! -x "$HOST/bin/msgfmt" ]; then # the host's, for meson's i18n module
  b="$CACHE/build/gettext-host"
  rm -rf "$b" && mkdir -p "$b"
  (cd "$b" && env -u CC -u CXX -u AR -u RANLIB -u STRIP -u CFLAGS -u CPPFLAGS -u LDFLAGS \
    "$CACHE/src/gettext-1.0/configure" --prefix="$HOST" --disable-java --disable-csharp --disable-openmp \
    --without-emacs --disable-libasprintf --disable-shared > configure.log 2>&1) || fail "gettext configure" "$b/configure.log"
  env -u CC -u CXX -u AR -u RANLIB -u STRIP -u CFLAGS -u CPPFLAGS -u LDFLAGS make -C "$b" -j"$JOBS" > "$b/make.log" 2>&1 &&
    make -C "$b" install > "$b/install.log" 2>&1 || fail "gettext build" "$b/make.log"
  echo "gtk: gettext for the host"
fi

ICUH="$CACHE/build/icu-host" # ICU's cross build runs these tools
if [ ! -f "$CACHE/stamp/gtk-icu-host" ]; then
  rm -rf "$ICUH" && mkdir -p "$ICUH"
  (cd "$ICUH" && env -u CC -u CXX -u AR -u RANLIB -u STRIP -u CFLAGS -u CPPFLAGS -u LDFLAGS \
    "$CACHE/src/icu/source/configure" --disable-tests --disable-samples > configure.log 2>&1) || fail "icu host configure" "$ICUH/configure.log"
  env -u CC -u CXX -u AR -u RANLIB -u STRIP -u CFLAGS -u CPPFLAGS -u LDFLAGS make -C "$ICUH" -j"$JOBS" > "$ICUH/make.log" 2>&1 ||
    fail "icu host build" "$ICUH/make.log"
  touch "$CACHE/stamp/gtk-icu-host"
fi
auto icu icu/source --with-cross-build="$ICUH" --disable-tests --disable-samples --disable-extras \
  --with-data-packaging=library # tepl and gspell want icu-uc and icu-i18n; without its tools ICU builds only a stub of its data
NOGROFF="$CACHE/build/nogroff" # enchant's Makefile runs groff -Thtml for its manual page, which Burrow does not ship
mkdir -p "$L/enchant-2" # its install cds into the providers' directory, which none of them makes here
mkdir -p "$NOGROFF" && printf '#!/bin/sh\nexit 0\n' > "$NOGROFF/groff" && chmod +x "$NOGROFF/groff"
PATH="$NOGROFF:$PATH" auto enchant enchant-2.8.21 --without-aspell --without-hunspell --without-nuspell --without-hspell --without-voikko \
  --without-applespell --without-zemberek --disable-relocatable
mes gspell gspell-1.14.6 -Dgspell_app=false -Dgobject_introspection=false -Dvapi=false -Dgtk_doc=false -Dtests=false \
  -Dinstall_tests=false
mes libhandy libhandy-1.8.3 -Dintrospection=disabled -Dvapi=false -Dgtk_doc=false -Dtests=false -Dexamples=false \
  -Dglade_catalog=disabled
mes gsettings-desktop-schemas gsettings-desktop-schemas-51.0 -Dintrospection=false
mes libpeas libpeas-1.38.1 -Dlua51=false -Dpython3=false -Dintrospection=false -Dvapi=false -Dwidgetry=true \
  -Dglade_catalog=false -Ddemos=false -Dgtk_doc=false
for l in gfls-0.5.1 amtk-5.11.0 gtksourceview-299.8.0 tepl-6.15.0; do # tepl needs the others, gtksourceview gfls and amtk
  mes "libgedit-${l%-*}" "libgedit-$l" -Dgobject_introspection=false -Dgtk_doc=false -Dtests=false
done
if [ ! -f "$CACHE/stamp/gtk-gedit-patched" ]; then # each patch says why
  for p in "$ROOT"/user/gtk/patches/gedit-*.patch; do patch -d "$CACHE/src/gedit-51.1" -p1 -s < "$p"; done
  touch "$CACHE/stamp/gtk-gedit-patched"
fi
mes gedit gedit-51.1 -Dgtk_doc=false -Duser_documentation=false -Dintrospection=false
