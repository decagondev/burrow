#!/usr/bin/env bash
# rdp.sh - FreeRDP on Burrow (W49-S01): FreeRDP 3 by its CMake against make
# sdl's SDL2 and X client libraries, with OpenSSL 3 (W44's pin, built shared
# here with its headers) and the X libraries FreeRDP adds (XTest and
# XDamage, pinned by make gtk; without xkbfile the layout is FreeRDP's /kbd:
# or US). Cross-built with W30's GCC into <out>, the tree for /opt/emu (the
# EMUDATA disk; the user, 2026-12-14): bin/xfreerdp, bin/sdl-freerdp,
# lib/libfreerdp3 and friends, libssl and libcrypto, and FreeRDP's own
# servers, freerdp-shadow-cli and sfreerdp-server, which the smokes and the census run on the host through
# musl's loader as test servers (never on Burrow, never the host's Windows).
# Sound is OSS; FFmpeg, PulseAudio, ALSA, CUPS, smart cards, USB redirection,
# Kerberos and Azure AD are left out. Downloads go once into $EMU_CACHE/dl
# (~/.cache/burrow-emu) and are refused unless their sha256 matches the pin
# (FreeRDP's as published beside its release, 2026-12-07). Never run inside
# make test.
# Docs: docs/04-plan/waves/WAVE-49-rdp.md (S01), PORTING.md.
#
# Usage: scripts/rdp.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: rdp.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GTKC="${GTK_CACHE:-$HOME/.cache/burrow-gtk}"
RTC="${RUNTIMES_CACHE:-$HOME/.cache/burrow-runtimes}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"
FREERDP=3.34.2

# from file sha256 url (G: the GTK cache's, R: the runtimes cache's, pinned there)
SOURCES="
- freerdp-$FREERDP.tar.gz 190007b45a08cccc9a46cd1f792e7e67680a2c545398a3a9a3e99b142e64ba94 https://github.com/FreeRDP/FreeRDP/releases/download/$FREERDP/freerdp-$FREERDP.tar.gz
G libXtst-1.2.6.tar.xz f94f0b37c07d80d877f3eda2c2405cc7e62aa9842f6310354aa349e3d66a4fe5 -
G libXdamage-1.1.7.tar.xz 127067f521d3ee467b97bcb145aeba1078e2454d448e8748eb984d5b397bde24 -
R openssl-3.5.9.tar.gz 603f5602e2eef00d77fbd429d34dcd5822bb301757a1bc9cdb24c670f1eb859a -
"

fail() { echo "rdp: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libSDL2.so" ] || { echo "rdp: no SDL in $STAGE (make sdl first)"; exit 1; }
while read -r from file sum url; do
  [ -n "$from" ] || continue
  src="$CACHE/dl/$file"
  [ "$from" = G ] && src="$GTKC/dl/$file"
  [ "$from" = R ] && src="$RTC/dl/$file"
  if [ ! -f "$src" ]; then
    [ "$from" = - ] || { echo "rdp: $src is missing (make gtk xorg runtimes fetch it)"; exit 1; }
    echo "rdp: downloading $url"
    curl -fsSL -o "$src.part" "$url" && mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "rdp: $file does not match the pinned sha256"; exit 1; }
  dir="${file%.tar.*}"
  [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner
done <<< "$SOURCES"

. "$ROOT/scripts/emu-build.sh"
for x in libXtst-1.2.6 libXdamage-1.1.7; do
  auto "${x%-*}" "$x" --enable-malloc0returnsnull --disable-specs --disable-docs --without-xmlto --without-fop
done

# OpenSSL 3 shared with its headers (W44 keeps only the libraries); its
# configuration directory is Burrow's /etc/ssl, its legacy provider not
# needed (FreeRDP brings its own MD4, MD5 and RC4 for NTLM).
if [ ! -f "$CACHE/stamp/emu-openssl" ]; then
  b="$CACHE/build/emu-openssl" log="$CACHE/build/emu-openssl.log"
  rm -rf "$b" && cp -R "$CACHE/src/openssl-3.5.9" "$b"
  (cd "$b" && ./Configure linux-x86_64 shared no-tests no-docs no-legacy --prefix=$P --libdir=lib \
      --openssldir=/etc/ssl CC="$T-gcc" AR="$T-ar" -O2 -Wl,-rpath,$P/lib > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install_sw DESTDIR="$STAGE" >> "$log" 2>&1) || fail openssl "$log"
  touch "$CACHE/stamp/emu-openssl" && echo "emu: openssl"
fi

. "$ROOT/scripts/rdp-build.sh"
