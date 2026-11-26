# gtk-geany.sh - Geany (W34-S05), sourced by scripts/gtk-stack.sh after
# gedit, once GTK is in $STAGE: Geany 2.1 with its own Scintilla and
# Lexilla (C++: libstdc++.so.6 is already in /opt/gtk/lib for HarfBuzz) and
# its core plugins, shared under /opt/gtk like the rest. No VTE (no
# terminal inside Geany: Build > Execute runs in st), no translations, no
# documentation builds (rst2html, Doxygen). Its own C plugins load from
# /opt/gtk/lib/geany. Binreloc finds the prefix from where libgeany was
# loaded (/proc/self/maps; user/gtk/patches/geany-binreloc-rodata.patch), so
# the host's census runs it from build/gtk-root.
# Leaves a stamp; never run on its own.
# Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S05), PORTING.md.

if [ ! -f "$CACHE/stamp/gtk-geany-patched" ]; then # each patch says why
  for p in "$ROOT"/user/gtk/patches/geany-*.patch; do patch -d "$CACHE/src/geany-2.1" -p1 -s < "$p"; done
  touch "$CACHE/stamp/gtk-geany-patched"
fi
auto geany geany-2.1 --disable-vte --disable-nls --disable-html-docs --disable-pdf-docs --disable-api-docs \
  --disable-gtkdoc-header --disable-socket --enable-binreloc
