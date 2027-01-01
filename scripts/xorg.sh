#!/usr/bin/env bash
# xorg.sh - fetch, verify and build Xorg 21.1 for Burrow's X disk (W32-S01):
# the X.Org server with xf86-video-fbdev and xf86-input-evdev, xkbcomp and
# xkeyboard-config, cross-built for musl with W30's GCC 14. Xorg is a
# dynamic program (musl's loader) because it loads its drivers with
# dlopen; the libraries it needs are linked in static and position-
# independent, so the drivers find them in the server. evdev's libudev is
# user/x11/xorg/udevstub.c (Burrow has no udev; devices are named in
# xorg.conf). Downloads go once into $GTK_CACHE/dl (default
# ~/.cache/burrow-gtk) and are refused unless their sha256 matches the pin
# (GNOME's and Debian's published sums where there are any; the rest as
# first downloaded on 2026-11-24); the X sources W16 pinned are reused from
# ~/.cache/burrow-x11, OpenSSL's libcrypto (Xorg's SHA-1) from W29's
# ~/.cache/burrow-python. Never run inside make test.
# W61-S05: once make mesa has built Mesa, the server has OpenGL: GLX, DRI3
# and Present, glamor, and the modesetting driver for /dev/dri (xorg-gl.sh).
# Output: <out>/bin/Xorg, xkbcomp; lib/xorg/modules; share/X11/xkb;
# etc/X11/xorg.conf: more of the tree for /opt/x11.
# Docs: docs/04-plan/waves/WAVE-32-gtk.md, PORTING.md's X11 section.
#
# Usage: scripts/xorg.sh <out-dir>   (after scripts/x11.sh <out-dir>)
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: xorg.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${GTK_CACHE:-$HOME/.cache/burrow-gtk}"
X11C="${X11_CACHE:-$HOME/.cache/burrow-x11}"
PYC="${PYTHON_CACHE:-$HOME/.cache/burrow-python}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
SYS="$CACHE/xorg-sys"     # static, -fPIC libraries the server and drivers link
STAGE="$CACHE/xorg-stage" # what installs under /opt/x11
MESON="$CACHE/venv/bin/meson"
P=/opt/x11

# dir file sha256 url ("-" for the dir: $CACHE/dl)
SOURCES="
- xorg-server-21.1.26.tar.xz c8609f9cdafde14de7ec7cb406dac9507add1d536df8d3c3e3d3d9c1cd864066 https://www.x.org/releases/individual/xserver/xorg-server-21.1.26.tar.xz
- pixman-0.46.4.tar.xz a098c33924754ad43f981b740f6d576c70f9ed1006e12221b1845431ebce1239 https://www.x.org/releases/individual/lib/pixman-0.46.4.tar.xz
- libxkbfile-1.2.0.tar.xz 7f71884e5faf56fb0e823f3848599cf9b5a9afce51c90982baeb64f635233ebf https://www.x.org/releases/individual/lib/libxkbfile-1.2.0.tar.xz
- libXfont2-2.0.10.tar.xz cef1f4ad9cd69f439bb1ac484bdc8f9d7f8e70215b92d8ca86b96e31513e5f9c https://www.x.org/releases/individual/lib/libXfont2-2.0.10.tar.xz
- libxcvt-0.1.3.tar.xz a929998a8767de7dfa36d6da4751cdbeef34ed630714f2f4a767b351f2442e01 https://www.x.org/releases/individual/lib/libxcvt-0.1.3.tar.xz
- xkbcomp-1.5.0.tar.xz 2ac31f26600776db6d9cd79b3fcd272263faebac7eb85fb2f33c7141b8486060 https://www.x.org/releases/individual/app/xkbcomp-1.5.0.tar.xz
- xkeyboard-config-2.48.tar.xz b77041324f0109f77161ee43743fe04baa485866af8460d31e476ad3f7648fd5 https://www.x.org/releases/individual/data/xkeyboard-config/xkeyboard-config-2.48.tar.xz
- xf86-video-fbdev-0.5.1.tar.xz 9c2bc0fb9af092804138e8d5cb5627cabf2919ef60f0d1544a95c4ac2047f387 https://www.x.org/releases/individual/driver/xf86-video-fbdev-0.5.1.tar.xz
- xf86-input-evdev-2.11.0.tar.xz 730022de934cc366bb12439daf202a7bfff52a028cf4573e457642e25a071315 https://www.x.org/releases/individual/driver/xf86-input-evdev-2.11.0.tar.xz
- libevdev-1.14.0.tar.xz 5a0966c7110648665983848bad696c7acba614a2160d2865d535397101007332 https://www.freedesktop.org/software/libevdev/libevdev-1.14.0.tar.xz
- libpciaccess-0.19.tar.xz 3c55aa86c82e54a4e3109786f0463530d53b36b6d1cfd14616454f985dd2aa43 https://www.x.org/releases/individual/lib/libpciaccess-0.19.tar.xz
- mtdev-1.1.7.tar.gz a55bd02a9af4dd266c0042ec608744fff3a017577614c057da09f1f4566ea32c https://deb.debian.org/debian/pool/main/m/mtdev/mtdev_1.1.7.orig.tar.gz
X zlib-1.3.1.tar.gz 9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23 -
X freetype-2.13.3.tar.xz 0550350666d427c74daeb85d5ac7bb353acba5f76956395995311a9c6f063289 -
X xorgproto-2024.1.tar.xz 372225fd40815b8423547f5d890c5debc72e88b91088fbfb13158c20495ccb59 -
X xtrans-1.5.2.tar.xz 5c5cbfe34764a9131d048f03c31c19e57fb4c682d67713eab6a65541b4dff86c -
X libXau-1.0.12.tar.xz 74d0e4dfa3d39ad8939e99bda37f5967aba528211076828464d2777d477fc0fb -
X libXdmcp-1.1.5.tar.xz d8a5222828c3adab70adf69a5583f1d32eb5ece04304f7f8392b6a353aa2228c -
X libpthread-stubs-0.5.tar.xz 59da566decceba7c2a7970a4a03b48d9905f1262ff94410a649224e33d2442bc -
X xcb-proto-1.17.0.tar.xz 2c1bacd2110f4799f74de6ebb714b94cf6f80fb112316b1219480fd22562148c -
X libxcb-1.17.0.tar.xz 599ebf9996710fea71622e6e184f3a8ad5b43d0e5fa8c4e407123c88a59a6d55 -
X libX11-1.8.12.tar.xz fa026f9bb0124f4d6c808f9aef4057aad65e7b35d8ff43951cef0abe06bb9a9a -
X libfontenc-1.1.8.tar.xz 7b02c3d405236e0d86806b1de9d6868fe60c313628b38350b032914aa4fd14c6 -
- libepoxy-1.5.10.tar.gz a7ced37f4102b745ac86d6a70a9da399cc139ff168ba6b8002b4d8d43c900c15 https://github.com/anholt/libepoxy/archive/refs/tags/1.5.10.tar.gz
Y openssl-3.5.9.tar.gz 603f5602e2eef00d77fbd429d34dcd5822bb301757a1bc9cdb24c670f1eb859a -
"

fail() { echo "xorg: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -x "$T-gcc" ] || { echo "xorg: no $T-gcc (make gcc builds W30's cross toolchain)"; exit 1; }
[ -x "$OUT/bin/Xfbdev" ] || { echo "xorg: $OUT is not an X tree (make x11 first)"; exit 1; }
mkdir -p "$CACHE/dl" "$CACHE/src" "$CACHE/build" "$CACHE/stamp" "$SYS"
[ "$("$MESON" --version 2> /dev/null)" = 1.12.1 ] || # the one meson scripts/gtk.sh pins too
  { python3 -m venv "$CACHE/venv" && "$CACHE/venv/bin/pip" -q install meson==1.12.1; }
while read -r from file sum url; do
  [ -n "$from" ] || continue
  case $from in
  X) src="$X11C/dl/$file" ;;
  Y) src="$PYC/dl/$file" ;; # W29's pin (scripts/python.sh)
  *) src="$CACHE/dl/$file"
     if [ ! -f "$src" ]; then
       echo "xorg: downloading $url"
       curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
     fi ;;
  esac
  [ -f "$src" ] || { echo "xorg: $src is missing (make x11 python fetch it)"; exit 1; }
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "xorg: $file does not match the pinned sha256"; exit 1; }
  dir="${file%.tar.*}"
  [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner
done <<< "$SOURCES"

export CC="$T-gcc" AR="$T-ar" RANLIB="$T-ranlib" STRIP="$T-strip"
export CFLAGS="-O2 -fPIC" CPPFLAGS="-I$SYS/include" LDFLAGS="-L$SYS/lib"
export PKG_CONFIG_LIBDIR="$SYS/lib/pkgconfig:$SYS/share/pkgconfig" PKG_CONFIG_PATH=
export CC_FOR_BUILD=gcc
. "$ROOT/scripts/xorg-build.sh"
