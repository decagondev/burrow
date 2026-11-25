# gtk-icons.sh - the Adwaita icon theme as PNGs (W32-S04), sourced by
# scripts/gtk-stack.sh: Adwaita 51 draws its icons in SVG, and Burrow has no
# SVG loader (librsvg is Rust; the user chose build-time PNGs, 2026-11-25),
# so the host's gtk-encode-symbolic-svg (GTK 3's, with the host's SVG pixbuf
# loader) turns every symbolic icon into GTK 3's .symbolic.png, which GTK
# recolours as it does an SVG, at 16, 24, 32 and 48 pixels. Adwaita's own
# 16x16 PNGs and its X cursors are copied; its few full-colour SVGs are
# left out. index.theme lists what is there. hicolor, which every theme
# falls back to, gets no index: GTK keeps its own icons (image-missing among
# them) in its resources laid out as hicolor, and finds them only while no
# index.theme names hicolor's directories (with a two-directory one, the
# widget factory aborted on image-missing). Never run on its own.
# Docs: WAVE-32-gtk.md, PORTING.md's GTK section.

ICONS_SIZES="16 24 32 48"
if [ ! -f "$CACHE/stamp/gtk-icons" ]; then
  command -v gtk-encode-symbolic-svg > /dev/null ||
    { echo "gtk: no gtk-encode-symbolic-svg on the host (Debian's libgtk-3-bin, with librsvg2-common)"; exit 1; }
  src="$CACHE/src/adwaita-icon-theme-51.0/Adwaita" dst="$STAGE$P/share/icons/Adwaita"
  rm -rf "$dst" && mkdir -p "$dst"
  cp -R "$src/16x16" "$src/cursors" "$dst/"
  for s in $ICONS_SIZES; do
    for c in "$src"/symbolic/*/; do mkdir -p "$dst/${s}x$s/$(basename "$c")"; done
    (cd "$src/symbolic" && find . -name '*.svg' -printf '%h\n%p\n') | paste - - |
      xargs -P "$JOBS" -L 1 sh -c 'gtk-encode-symbolic-svg -o "$0/$1/$4" "$2/$5" "$3"' "$dst" "${s}x$s" "$src/symbolic" \
      "${s}x$s" > /dev/null 2>&1 || true
    # paste gives "context path" per icon, which xargs appends as $4 and $5
  done
  n=$(find "$dst" -name '*.symbolic.png' | wc -l)
  [ "$n" -ge 2000 ] || { echo "gtk: only $n symbolic icons encoded"; exit 1; }
  ctx() { case $1 in actions) echo Actions ;; apps) echo Applications ;; mimetypes) echo MimeTypes ;; ui) echo UI ;;
    *) echo "$(printf %s "${1:0:1}" | tr a-z A-Z)${1:1}" ;; esac; }
  dirs=$(cd "$dst" && find . -mindepth 2 -maxdepth 2 -type d ! -path './cursors*' | sed 's|^\./||' | sort)
  {
    printf '[Icon Theme]\nName=Adwaita\nComment=Adwaita as PNGs for Burrow\nInherits=hicolor\nExample=folder\n'
    printf 'Directories=%s\n' "$(echo "$dirs" | paste -sd, -)"
    for d in $dirs; do printf '\n[%s]\nContext=%s\nSize=%s\nType=Fixed\n' "$d" "$(ctx "${d#*/}")" "${d%%x*}"; done
  } > "$dst/index.theme"
  rm -rf "$STAGE$P/share/icons/hicolor" # an index there would hide GTK's own icons (below)
  touch "$CACHE/stamp/gtk-icons" && echo "gtk: Adwaita, $n symbolic icons as PNGs"
fi
