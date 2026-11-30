#!/usr/bin/env bash
# sdl.sh - fetch, verify and build SDL2 for Burrow (W40-S01): SDL2 with its
# X11 and OSS drivers, SDL2_mixer (its built-in decoders), SDL2_net,
# SDL2_image (PNG) and SDL2_ttf (over FreeType), and the X client libraries
# SDL links, cross-built for musl with W30's GCC 14 as shared libraries
# under /opt/emu (found through their rpath, as GTK's under /opt/gtk);
# SDL's own test programs and user/emu/*.c in /opt/emu/bin. Mesa's GL
# headers (only its headers: make mesa builds Mesa) let SDL build its GLX
# support, which loads libGL.so.1 when a program asks for OpenGL (W40-S05). Downloads go
# once into $EMU_CACHE/dl (default ~/.cache/burrow-emu) and are refused
# unless their sha256 matches the pin (SDL's tarballs as first downloaded
# on 2026-11-29; the X sources from ~/.cache/burrow-x11 and FreeType,
# libpng and zlib from ~/.cache/burrow-gtk with their pins). X11 is linked,
# not loaded (SDL_X11_SHARED off: musl's dlopen would look in the
# program's rpath, not SDL's). Never run inside make test.
# Output: <out>, the tree for /opt/emu (lib/, bin/, share/sdltest/), and
# $EMU_CACHE/emu-stage, the same under opt/emu with headers and pkg-config
# files for the later ports (the games, Mesa, the emulators).
# Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md, PORTING.md.
#
# Usage: scripts/sdl.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: sdl.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
X11C="${X11_CACHE:-$HOME/.cache/burrow-x11}"
GTKC="${GTK_CACHE:-$HOME/.cache/burrow-gtk}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"

# from file sha256 url (X: the X cache's, G: the GTK cache's, pinned there)
SOURCES="
- SDL2-2.32.10.tar.gz 5f5993c530f084535c65a6879e9b26ad441169b3e25d789d83287040a9ca5165 https://github.com/libsdl-org/SDL/releases/download/release-2.32.10/SDL2-2.32.10.tar.gz
- SDL2_mixer-2.8.1.tar.gz cb760211b056bfe44f4a1e180cc7cb201137e4d1572f2002cc1be728efd22660 https://github.com/libsdl-org/SDL_mixer/releases/download/release-2.8.1/SDL2_mixer-2.8.1.tar.gz
- SDL2_net-2.2.0.tar.gz 4e4a891988316271974ff4e9585ed1ef729a123d22c08bd473129179dc857feb https://github.com/libsdl-org/SDL_net/releases/download/release-2.2.0/SDL2_net-2.2.0.tar.gz
- SDL2_image-2.8.8.tar.gz 2213b56fdaff2220d0e38c8e420cbe1a83c87374190cba8c70af2156097ce30a https://github.com/libsdl-org/SDL_image/releases/download/release-2.8.8/SDL2_image-2.8.8.tar.gz
- SDL2_ttf-2.24.0.tar.gz 0b2bf1e7b6568adbdbc9bb924643f79d9dedafe061fa1ed687d1d9ac4e453bfd https://github.com/libsdl-org/SDL_ttf/releases/download/release-2.24.0/SDL2_ttf-2.24.0.tar.gz
- mesa-26.2.8.tar.xz 58878dbad3a4bf7ec29639f5db8e2905631a52169729282a2f2614adf3cecbcf https://archive.mesa3d.org/mesa-26.2.8.tar.xz
G freetype-2.15.0.tar.xz 93cd47eb719c325107f2d3cf087d06299e944c3b48a40b55537302304dea1dd5 -
G libpng-1.6.59.tar.xz d80dd2a38a37f803cb9b6ac7b14bd6e74ddc3b654780a8380bdf93523fdb4389 -
G libXrandr-1.5.5.tar.xz 72b922c2e765434e9e9f0960148070bd4504b288263e2868a4ccce1b7cf2767a -
G libXcursor-1.2.3.tar.xz fde9402dd4cfe79da71e2d96bb980afc5e6ff4f8a7d74c159e1966afb2b2c2c0 -
X zlib-1.3.1.tar.gz 9a93b2b7dfdac77ceba5a558a580e74667dd6fede4585b91eefb60f03b72df23 -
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

fail() { echo "sdl: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -x "$T-gcc" ] || { echo "sdl: no $T-gcc (make gcc builds W30's cross toolchain)"; exit 1; }
mkdir -p "$CACHE/dl" "$CACHE/src" "$CACHE/build" "$CACHE/stamp" "$STAGE"
while read -r from file sum url; do
  [ -n "$from" ] || continue
  src="$CACHE/dl/$file"
  [ "$from" = X ] && src="$X11C/dl/$file"
  [ "$from" = G ] && src="$GTKC/dl/$file"
  if [ ! -f "$src" ]; then
    [ "$from" = X ] && { echo "sdl: $src is missing (make x11 fetches it)"; exit 1; }
    [ "$from" = G ] && { echo "sdl: $src is missing (make gtk fetches it)"; exit 1; }
    echo "sdl: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "sdl: $file does not match the pinned sha256"; exit 1; }
  dir="${file%.tar.*}"
  [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner
done <<< "$SOURCES"

. "$ROOT/scripts/emu-build.sh"
. "$ROOT/scripts/sdl-libs.sh"
