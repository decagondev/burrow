#!/usr/bin/env bash
# gtk.sh - fetch, verify and build GTK 3 for Burrow (W32-S02): glib, the
# font and drawing libraries (FreeType, fontconfig, HarfBuzz, FriBidi,
# pixman, cairo, pango), gdk-pixbuf, libepoxy, atk (at-spi2-core) and GTK
# 3.24 with its demos, and since W32-S04 gedit with its libraries and the
# Adwaita icons as PNGs (gtk-gedit.sh, gtk-icons.sh), cross-built for musl with W30's GCC 14 as shared
# libraries under /opt/gtk (found through their rpath), and the X client
# libraries GTK links, shared too. glib's code generators run on the host
# from a host build of the same glib. Downloads go once into
# $GTK_CACHE/dl (default ~/.cache/burrow-gtk) and are refused unless their
# sha256 matches the pin (GNOME's and fontconfig's published sums; the rest
# as first downloaded on 2026-11-24; gedit's own libraries publish no
# tarballs, so GitLab's archives of their tags, as first downloaded on
# 2026-11-25; ICU's matched its published SHA-512); W16's X sources come from
# ~/.cache/burrow-x11 with their pins. Never run inside make test.
# Output: <out>, the tree for /opt/gtk (lib/, bin/gtk3-widget-factory,
# gtk3-demo, share/), and $GTK_CACHE/gtk-stage, the same under opt/gtk
# with headers and pkg-config files for later ports (gedit, S04).
# Docs: docs/04-plan/waves/WAVE-32-gtk.md, PORTING.md's GTK section.
#
# Usage: scripts/gtk.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: gtk.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${GTK_CACHE:-$HOME/.cache/burrow-gtk}"
X11C="${X11_CACHE:-$HOME/.cache/burrow-x11}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/gtk
STAGE="$CACHE/gtk-stage" # installs as /opt/gtk would, headers and all
HOST="$CACHE/host"       # glib's tools for the host
MESON="$CACHE/venv/bin/meson"

# dir file sha256 url (X: from the X cache, pinned there)
SOURCES="
- glib-2.90.1.tar.xz 93c941aa17d5eb1d53fe838365f29a8b4e539c222a256d974ec8f30fc413e396 https://download.gnome.org/sources/glib/2.90/glib-2.90.1.tar.xz
- pango-1.58.2.tar.xz 342385b6ca3b7c73455d7c80a13b7dbe4489e00bc3bd4c5bd6ed4dce421e374a https://download.gnome.org/sources/pango/1.58/pango-1.58.2.tar.xz
- gdk-pixbuf-2.44.8.tar.xz 919f529512961a12e81cd4b4b466a48c3933469e7f9a310c6513cd4fb252ba3c https://download.gnome.org/sources/gdk-pixbuf/2.44/gdk-pixbuf-2.44.8.tar.xz
- at-spi2-core-2.62.2.tar.xz 7ce81820ddf873b8d930177e0790f730f60d22d8e0acee9ba8f75d8202598de3 https://download.gnome.org/sources/at-spi2-core/2.62/at-spi2-core-2.62.2.tar.xz
- gtk-3.24.52.tar.xz 80931fa472a77b9a164f6740e3c0b444fac6770054632d35a7ff9d679e5e7b9f https://download.gnome.org/sources/gtk/3.24/gtk-3.24.52.tar.xz
- cairo-1.18.6.tar.xz 1c767308174337a74694da0f3ec069c271452163a1ef4540964c50c301f157d4 https://cairographics.org/releases/cairo-1.18.6.tar.xz
- pixman-0.46.4.tar.xz a098c33924754ad43f981b740f6d576c70f9ed1006e12221b1845431ebce1239 https://www.x.org/releases/individual/lib/pixman-0.46.4.tar.xz
- freetype-2.15.0.tar.xz 93cd47eb719c325107f2d3cf087d06299e944c3b48a40b55537302304dea1dd5 https://download.savannah.gnu.org/releases/freetype/freetype-2.15.0.tar.xz
- harfbuzz-15.2.0.tar.xz e2ec49090744383cdbe7df808c1cedaafba06a97be8dc4211fe546ba585f12cb https://github.com/harfbuzz/harfbuzz/releases/download/15.2.0/harfbuzz-15.2.0.tar.xz
- fribidi-1.0.18.tar.xz 1de5e8073d035388b71d0b2d452b1da1f8caeea8a7702997b401fe1b6250727f https://github.com/fribidi/fribidi/releases/download/v1.0.18/fribidi-1.0.18.tar.xz
- libepoxy-1.5.10.tar.gz a7ced37f4102b745ac86d6a70a9da399cc139ff168ba6b8002b4d8d43c900c15 https://github.com/anholt/libepoxy/archive/refs/tags/1.5.10.tar.gz
- libffi-3.8.1.tar.gz 81e879c094cc5ec3186c48510c6385ac6b3e866192e8bc71a35245703757ee40 https://github.com/libffi/libffi/releases/download/v3.8.1/libffi-3.8.1.tar.gz
- pcre2-10.49.tar.bz2 53c156e1ba416a20da8e65395daa132da0d80e76910424caca3fcdae7831d384 https://github.com/PCRE2Project/pcre2/releases/download/pcre2-10.49/pcre2-10.49.tar.bz2
- fontconfig-2.18.4.tar.xz 95013637eff5f81d4871dd16cd098c273264c16d0f9f0b27cc43b81b2794bee3 https://gitlab.freedesktop.org/api/v4/projects/890/packages/generic/fontconfig/2.18.4/fontconfig-2.18.4.tar.xz
- libxml2-2.15.4.tar.xz 98087fd181d9070724f3fbc65c7377db03038eb92bd882374daff44940138821 https://download.gnome.org/sources/libxml2/2.15/libxml2-2.15.4.tar.xz
- libpng-1.6.59.tar.xz d80dd2a38a37f803cb9b6ac7b14bd6e74ddc3b654780a8380bdf93523fdb4389 https://download.sourceforge.net/libpng/libpng-1.6.59.tar.xz
- libXrandr-1.5.5.tar.xz 72b922c2e765434e9e9f0960148070bd4504b288263e2868a4ccce1b7cf2767a https://www.x.org/releases/individual/lib/libXrandr-1.5.5.tar.xz
- libXcursor-1.2.3.tar.xz fde9402dd4cfe79da71e2d96bb980afc5e6ff4f8a7d74c159e1966afb2b2c2c0 https://www.x.org/releases/individual/lib/libXcursor-1.2.3.tar.xz
- libXdamage-1.1.7.tar.xz 127067f521d3ee467b97bcb145aeba1078e2454d448e8748eb984d5b397bde24 https://www.x.org/releases/individual/lib/libXdamage-1.1.7.tar.xz
- libXcomposite-0.4.7.tar.xz 8bdf310967f484503fa51714cf97bff0723d9b673e0eecbf92b3f97c060c8ccb https://www.x.org/releases/individual/lib/libXcomposite-0.4.7.tar.xz
- libXtst-1.2.6.tar.xz f94f0b37c07d80d877f3eda2c2405cc7e62aa9842f6310354aa349e3d66a4fe5 https://www.x.org/releases/individual/lib/libXtst-1.2.6.tar.xz
- libICE-1.1.2.tar.xz 974e4ed414225eb3c716985df9709f4da8d22a67a2890066bc6dfc89ad298625 https://www.x.org/releases/individual/lib/libICE-1.1.2.tar.xz
- libSM-1.2.6.tar.xz be7c0abdb15cbfd29ac62573c1c82e877f9d4047ad15321e7ea97d1e43d835be https://www.x.org/releases/individual/lib/libSM-1.2.6.tar.xz
- gedit-51.1.tar.gz 9374c31a7acab13c0d6b734261da21c721bee781eaa1fdbcdc1b63ef9765e562 https://gitlab.gnome.org/World/gedit/gedit/-/archive/51.1/gedit-51.1.tar.gz
- libgedit-gtksourceview-299.8.0.tar.gz f6a3384e12c6355ad66d38aed3c89ed8303487382f397d4408038ca9be38ccaf https://gitlab.gnome.org/World/gedit/libgedit-gtksourceview/-/archive/299.8.0/libgedit-gtksourceview-299.8.0.tar.gz
- libgedit-amtk-5.11.0.tar.gz 173c79288f8fff59f35863f117a1910aa0e9620e50378ca8d26da54d0a222a76 https://gitlab.gnome.org/World/gedit/libgedit-amtk/-/archive/5.11.0/libgedit-amtk-5.11.0.tar.gz
- libgedit-tepl-6.15.0.tar.gz 20a861c0973d81478eb305b1655d5b0bfd1f8f6fef409ba3cd079443e260abcf https://gitlab.gnome.org/World/gedit/libgedit-tepl/-/archive/6.15.0/libgedit-tepl-6.15.0.tar.gz
- geany-2.1.tar.gz 8da944e82f78f3c4c6e6b054b7c562ab64ea37d4a3e7dc8576bed8a8160d3c2a https://github.com/geany/geany/releases/download/2.1.0/geany-2.1.tar.gz
- libXScrnSaver-1.2.5.tar.xz 5057365f847253e0e275871441e10ff7846c8322a5d88e1e187d326de1cd8d00 https://www.x.org/releases/individual/lib/libXScrnSaver-1.2.5.tar.xz
- dbus-1.16.6.tar.xz b22886548ec21a2a8347b47f32f0b97ec911c4cac86c421dc1e9ac52ed4d354a https://dbus.freedesktop.org/releases/dbus/dbus-1.16.6.tar.xz
- libnotify-0.8.9.tar.xz c906bb084027ea512f94a60fbfc0cc8d4f17e4b4d525bed370d07a6d8714c923 https://download.gnome.org/sources/libnotify/0.8/libnotify-0.8.9.tar.xz
- dunst-1.13.2.tar.gz c68645cecef4a45840cd67c19a18a3a21ecae6b331e9864c2b745c31aee5fc85 https://github.com/dunst-project/dunst/archive/refs/tags/v1.13.2.tar.gz
- libgedit-gfls-0.5.1.tar.gz 3241232b73706fe6b4ba484681f9fed165c6f8aacd0f29099c191454739af7be https://gitlab.gnome.org/World/gedit/libgedit-gfls/-/archive/0.5.1/libgedit-gfls-0.5.1.tar.gz
- libpeas-1.38.1.tar.xz e82fd328adcac1aba34b64136bdfcbbacf2b3258a8bc4e5f480a72502a611ae9 https://download.gnome.org/sources/libpeas/1.38/libpeas-1.38.1.tar.xz
- gspell-1.14.6.tar.xz d02a6f1ff3cf324798f184062a6777302ef4b325deab277d8469d3816c69282d https://download.gnome.org/sources/gspell/1.14/gspell-1.14.6.tar.xz
- libhandy-1.8.3.tar.xz 05b497229073ff557f10b326e074c5066f8743a302d4820ab97bcb5cd2dab087 https://download.gnome.org/sources/libhandy/1.8/libhandy-1.8.3.tar.xz
- gsettings-desktop-schemas-51.0.tar.xz 1e2419a5f21d26c324b28ae1c00e29e9175e8b596fff385a04c2172b36652226 https://download.gnome.org/sources/gsettings-desktop-schemas/51/gsettings-desktop-schemas-51.0.tar.xz
- adwaita-icon-theme-51.0.tar.xz ba561cf3c96305a47179fa5605856ad695c9238ea07f7093aebd9ba80c4e323b https://download.gnome.org/sources/adwaita-icon-theme/51/adwaita-icon-theme-51.0.tar.xz
- enchant-2.8.21.tar.gz dd2a762697c463148a8f59867089a5ebf2dd1449d869f93764b76c12bcf8acc0 https://github.com/rrthomas/enchant/releases/download/v2.8.21/enchant-2.8.21.tar.gz
- icu4c-79.1-sources.tgz 06fa63ecb521048f8082f12ad988f6b678d90cbd88aafce24cbc94902b191d99 https://github.com/unicode-org/icu/releases/download/release-79.1/icu4c-79.1-sources.tgz
- gettext-1.0.tar.xz 71132a3fb71e68245b8f2ac4e9e97137d3e5c02f415636eb508ae607bc01add7 https://ftp.gnu.org/gnu/gettext/gettext-1.0.tar.xz
X zlib-1.3.1.tar.gz 9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23 -
X expat-2.6.4.tar.xz a695629dae047055b37d50a0ff4776d1d45d0a4c842cf4ccee158441f55ff7ee -
X xorgproto-2024.1.tar.xz 372225fd40815b8423547f5d890c5debc72e88b91088fbfb13158c20495ccb59 -
X xtrans-1.5.2.tar.xz 5c5cbfe34764a9131d048f03c31c19e57fb4c682d67713eab6a65541b4dff86c -
X libXau-1.0.12.tar.xz 74d0e4dfa3d39ad8939e99bda37f5967aba528211076828464d2777d477fc0fb -
X libXdmcp-1.1.5.tar.xz d8a5222828c3adab70adf69a5583f1d32eb5ece04304f7f8392b6a353aa2228c -
X libpthread-stubs-0.5.tar.xz 59da566decceba7c2a7970a4a03b48d9905f1262ff94410a649224e33d2442bc -
X xcb-proto-1.17.0.tar.xz 2c1bacd2110f4799f74de6ebb714b94cf6f80fb112316b1219480fd22562148c -
X libxcb-1.17.0.tar.xz 599ebf9996710fea71622e6e184f3a8ad5b43d0e5fa8c4e407123c88a59a6d55 -
X libX11-1.8.12.tar.xz fa026f9bb0124f4d6c808f9aef4057aad65e7b35d8ff43951cef0abe06bb9a9a -
X libXext-1.3.6.tar.xz edb59fa23994e405fdc5b400afdf5820ae6160b94f35e3dc3da4457a16e89753 -
X libXrender-0.9.12.tar.xz b832128da48b39c8d608224481743403ad1691bf4e554e4be9c174df171d1b97 -
X libXinerama-1.1.5.tar.xz 5094d1f0fcc1828cb1696d0d39d9e866ae32520c54d01f618f1a3c1e30c2085c -
X libXfixes-6.0.2.tar.xz 39f115d72d9c5f8111e4684164d3d68cc1fd21f9b27ff2401b08fddfc0f409ba -
X libXi-1.8.4.tar.xz ddd6057b89a91903bc2f884d55c8467440906945e482c36547260dff28661afc -
"

fail() { echo "gtk: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -x "$T-gcc" ] || { echo "gtk: no $T-gcc (make gcc builds W30's cross toolchain)"; exit 1; }
mkdir -p "$CACHE/dl" "$CACHE/src" "$CACHE/build" "$CACHE/stamp" "$STAGE" "$HOST"
[ "$("$MESON" --version 2> /dev/null)" = 1.12.1 ] || # fontconfig 2.18 wants meson 1.11 or newer
  { python3 -m venv "$CACHE/venv" && "$CACHE/venv/bin/pip" -q install meson==1.12.1; }
while read -r from file sum url; do
  [ -n "$from" ] || continue
  src="$CACHE/dl/$file"
  [ "$from" = X ] && src="$X11C/dl/$file"
  if [ ! -f "$src" ]; then
    [ "$from" = X ] && { echo "gtk: $src is missing (make x11 fetches it)"; exit 1; }
    echo "gtk: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "gtk: $file does not match the pinned sha256"; exit 1; }
  dir="${file%.tar.*}"
  [ -d "$CACHE/src/$dir" ] || [ -f "$CACHE/src/.$file" ] || # ICU unpacks into icu/
    { tar -xf "$src" -C "$CACHE/src" --no-same-owner && touch "$CACHE/src/.$file"; }
done <<< "$SOURCES"

. "$ROOT/scripts/gtk-build.sh"
