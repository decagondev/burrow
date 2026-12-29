# libcups.sh - CUPS's version and pin, and its client library alone (W56-S08)
# for the programs that print: sourced by scripts/cups.sh (which builds all
# of CUPS), gtk-stack.sh (shared, for GTK's print dialog) and qt-xcb.sh
# (static, for Qt's). The library speaks to cupsd over /run/cups/cups.sock,
# so it is built without TLS. Never run on its own; the caller has made
# <dl>. Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S08).
CUPS=2.4.21
CUPS_SHA256=7ec48cf2a818266a31f8c38cb4c986c689f7776605de83b352a55e7281bea70f
CUPS_URL=https://github.com/OpenPrinting/cups/releases/download/v$CUPS/cups-$CUPS-source.tar.gz

# libcups: build and install it; the caller's CC, CFLAGS and LDFLAGS count.
libcups() { # dl-dir build-dir prefix destdir [configure arguments]
  local dl="$1/cups-$CUPS-source.tar.gz" b="$2" prefix="$3" dest="$4"
  shift 4
  if [ ! -f "$dl" ]; then
    echo "libcups: downloading $CUPS_URL"
    curl -fsSL --retry 3 -o "$dl.part" "$CUPS_URL" && mv "$dl.part" "$dl"
  fi
  echo "$CUPS_SHA256  $dl" | sha256sum -c --quiet - || { echo "libcups: $dl does not match the pinned sha256"; return 1; }
  rm -rf "${b:?}" && mkdir -p "$b" && tar -xf "$dl" -C "$b" --strip-components=1 --no-same-owner # it builds in its source tree
  (cd "$b" && ./configure --host=x86_64-linux-musl --prefix="$prefix" --libdir="$prefix/lib" --sysconfdir=/etc --localstatedir=/var \
      --with-components=libcups --with-rundir=/run/cups --with-domainsocket=/run/cups/cups.sock --with-tls=no --with-dnssd=no \
      --disable-dbus --disable-pam --disable-gssapi --disable-libusb --with-systemd=no --with-rcdir=no --with-languages=none \
      --with-optim=-O2 "$@" > build.log 2>&1 &&
    make -j"${JOBS:-4}" >> build.log 2>&1 && make install BUILDROOT="$b/root" >> build.log 2>&1) || { tail -30 "$b/build.log"; return 1; }
  chmod -R u+w "$b/root" # CUPS installs read-only
  mkdir -p "$dest$prefix" && cp -af "$b/root$prefix/." "$dest$prefix/"
}
