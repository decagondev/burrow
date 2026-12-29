#!/usr/bin/env bash
# cups.sh - printing (W56-S07): CUPS 2.4 (cupsd, lp, lpstat, lpadmin, its
# web page, the ipp backend, ippeveprinter for tests) and Burrow's one
# filter, burrowtoraster (user/cups), over MuPDF built as a static library
# with all its fonts, into <out>, the tree for /opt/emu (the EMUDATA disk).
# Driverless only: no PPD collection, no cups-filters, no Avahi, D-Bus, PAM,
# Kerberos or USB. Cross-built with W30's GCC against make rdp's OpenSSL.
# Downloads go once into $EMU_CACHE/dl and are kept only after their sha256
# matches the pin (CUPS's as its release page gives it, 2026-12-29).
# Installs nothing outside <out>. Never run inside make test.
# Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S07).
#
# Usage: scripts/cups.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: cups.sh <out-dir>}" && cd "$1" && pwd)"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${EMU_CACHE:-$HOME/.cache/burrow-emu}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
JOBS="${JOBS:-$(nproc)}"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
P=/opt/emu
STAGE="$CACHE/emu-stage"
CUPS=2.4.21
MUPDF=1.28.7

SOURCES="
cups-$CUPS-source.tar.gz 7ec48cf2a818266a31f8c38cb4c986c689f7776605de83b352a55e7281bea70f https://github.com/OpenPrinting/cups/releases/download/v$CUPS/cups-$CUPS-source.tar.gz
mupdf-$MUPDF-source.tar.gz 4052527c5064dc15033f8c2d842665afd409be520c9f52945ef703e5dec9d3ea https://mupdf.com/downloads/archive/mupdf-$MUPDF-source.tar.gz
"

fail() { echo "cups: $1 failed; the end of $2:"; tail -30 "$2"; exit 1; }
[ -f "$STAGE$P/lib/libssl.so" ] || { echo "cups: no OpenSSL in $STAGE (make rdp first)"; exit 1; }
while read -r file sum url; do
  [ -n "$file" ] || continue
  src="$CACHE/dl/$file"
  if [ ! -f "$src" ]; then
    echo "cups: downloading $url"
    curl -fsSL --retry 3 -o "$src.part" "$url"
    echo "$sum  $src.part" | sha256sum -c --quiet - || { echo "cups: $file does not match the pinned sha256"; exit 1; }
    mv "$src.part" "$src"
  fi
  echo "$sum  $src" | sha256sum -c --quiet - || { echo "cups: $file does not match the pinned sha256"; exit 1; }
  dir="${file%.tar.*}"
  [ -d "$CACHE/src/${dir%-source}" ] || [ -d "$CACHE/src/$dir" ] || tar -xf "$src" -C "$CACHE/src" --no-same-owner
done <<< "$SOURCES"

. "$ROOT/scripts/emu-build.sh"

# CUPS builds in its source tree. Its configuration is /etc/cups and its
# state /var, on the root disk, which `printing on` fills; what it installs
# there now is kept beside its data as the first configuration.
if [ ! -f "$CACHE/stamp/emu-cups" ]; then
  b="$CACHE/build/emu-cups" log="$CACHE/build/emu-cups.log"
  rm -rf "$b" "$CACHE/build/emu-cups-root" && cp -R "$CACHE/src/cups-$CUPS" "$b"
  (cd "$b" && patch -s -p1 < "$ROOT/user/cups/cups-backside.patch")
  (cd "$b" && ./configure --host=x86_64-linux-musl --prefix=$P --libdir=$P/lib --sysconfdir=/etc --localstatedir=/var \
      --with-rundir=/run/cups --with-domainsocket=/run/cups/cups.sock --with-tls=openssl --with-dnssd=no \
      --disable-dbus --disable-pam --disable-gssapi --disable-libusb --disable-browsing --enable-webif \
      --with-systemd=no --with-rcdir=no --with-languages=none --with-cups-user=lp --with-cups-group=lp \
      --with-system-groups=root --with-optim=-O2 > "$log" 2>&1 &&
    make -j"$JOBS" >> "$log" 2>&1 && make install BUILDROOT="$CACHE/build/emu-cups-root" >> "$log" 2>&1) || fail cups "$log"
  chmod -R u+w "$CACHE/build/emu-cups-root" # CUPS installs read-only, which a second build could not replace
  cp -af "$CACHE/build/emu-cups-root$P/." "$STAGE$P/"
  touch "$CACHE/stamp/emu-cups" && echo "emu: cups"
fi

if [ ! -f "$CACHE/stamp/emu-mupdf" ]; then
  b="$CACHE/build/emu-mupdf" log="$CACHE/build/emu-mupdf.log"
  make -C "$CACHE/src/mupdf-$MUPDF-source" -j"$JOBS" build=release OUT="$b" CC="$T-gcc" CXX="$T-g++" AR="$T-ar" LD="$T-ld" \
    RANLIB="$T-ranlib" HAVE_X11=no HAVE_GLUT=no HAVE_LIBCRYPTO=no HAVE_CURL=no HAVE_OBJCOPY=no USE_SYSTEM_LIBS=no \
    barcode=no tesseract=no libs > "$log" 2>&1 || fail mupdf "$log"
  touch "$CACHE/stamp/emu-mupdf" && echo "emu: mupdf"
fi

# the filter: libcups shared, MuPDF inside; the PPD calls are marked
# deprecated for programs that print, a filter has no others
"$T-gcc" -O2 -Wall -Wextra -Werror -Wno-deprecated-declarations -o "$CACHE/build/burrowtoraster" "$ROOT/user/cups/burrowtoraster.c" \
  -I"$STAGE$P/include" -isystem "$CACHE/src/mupdf-$MUPDF-source/include" $LDFLAGS \
  -lcupsimage -lcups "$CACHE/build/emu-mupdf/libmupdf.a" "$CACHE/build/emu-mupdf/libmupdf-third.a" -lm

S="$STAGE$P" R="$CACHE/build/emu-cups-root"
mkdir -p "$OUT/bin" "$OUT/sbin" "$OUT/lib/cups" "$OUT/share/cups/first" "$OUT/share/doc/cups"
for f in bin/{lp,lpstat,cancel,lpoptions,lpr,lpq,lprm,ipptool} sbin/{cupsd,lpadmin,lpinfo,cupsenable,cupsdisable,cupsaccept,cupsreject,cupsctl,cupsfilter}; do
  cp -f "$S/$f" "$OUT/$f"
done
cp -P "$S"/lib/libcups.so* "$S"/lib/libcupsimage.so* "$OUT/lib/"
cp -R "$R$P/lib/cups/." "$OUT/lib/cups/"
cp -R "$R$P/share/cups/." "$OUT/share/cups/"
rm -rf "${OUT:?}/share/cups/drv" "${OUT:?}/share/cups/ppdc" "${OUT:?}/share/cups/examples"
rm -f "${OUT:?}"/lib/cups/filter/{rastertoepson,rastertohp,rastertolabel,commandtops} # printers with a driver
cp "$CACHE/build/burrowtoraster" "$OUT/lib/cups/filter/burrowtoraster"
cp "$ROOT/user/cups/burrow.convs" "$OUT/share/cups/mime/"
cp -R "$R$P/share/doc/cups/." "$OUT/share/doc/cups/" # the web page's
cp "$R"/etc/cups/{cupsd,cups-files,snmp}.conf "$OUT/share/cups/first/"
sed -i '/^IdleExitTimeout/d' "$OUT/share/cups/first/cupsd.conf" # known only to a cupsd that systemd starts
find "$OUT/sbin" "$OUT/lib/cups" "$OUT/bin/lp" "$OUT/bin/lpstat" "$OUT/lib/libcups.so.2" "$OUT/lib/libcupsimage.so.2" -type f |
  while read -r f; do "$T-strip" --strip-unneeded "$f" 2> /dev/null || true; done
H="$OUT/../cups-host" # the smoke's printer, never on Burrow
mkdir -p "$H" && cp -f "$S/bin/ippeveprinter" "$H/"
echo "cups: CUPS $CUPS and MuPDF $MUPDF, $(du -sm "$OUT/lib/cups" "$OUT/share/cups" | awk '{ n += $1 } END { print n }') MiB -> $OUT/sbin/cupsd"
