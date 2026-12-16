#!/usr/bin/env bash
# logrotate.sh - logrotate 3.22 over popt 1.19, static for musl with
# musl-gcc, for every ext2 root's /usr/sbin
# (W50-S02): cron runs it daily over syslogd's file and the services' logs
# by /etc/logrotate.conf and /etc/logrotate.d. Sources pinned by sha256
# (logrotate's matches Debian's orig tarball, popt's Fedora's sha512) in
# ~/.cache/burrow-logrotate. No ACL or SELinux support; compression by
# busybox gzip at run time. Never writes outside its cache and <out>.
# Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S02).
#
# Usage: scripts/logrotate.sh <out-binary>
set -euo pipefail
OUT="${1:?usage: logrotate.sh <out>}"
LR=3.22.0
LR_SHA256=93154424e73094d923a54de0d358007457282df7e14ee999a7c10d153e2c347e
POPT=1.19
POPT_SHA256=c25a4838fc8e4c1c8aacb8bd620edb3084a3d63bf8987fdad3ca2758c63240f9
CACHE="${LOGROTATE_CACHE:-$HOME/.cache/burrow-logrotate}"
MUSL_GCC="${MUSL_GCC:-musl-gcc}"
command -v "$MUSL_GCC" >/dev/null || { echo "logrotate: $MUSL_GCC not found (musl-tools)"; exit 1; }

fetch() { # url file sha256
  [ -f "$CACHE/dl/$2" ] || { mkdir -p "$CACHE/dl"; curl -fsSL -o "$CACHE/dl/$2.part" "$1"; mv "$CACHE/dl/$2.part" "$CACHE/dl/$2"; }
  echo "$3  $CACHE/dl/$2" | sha256sum -c --quiet - || { echo "logrotate: $2 does not match its pinned sha256"; exit 1; }
}
fetch "https://ftp.osuosl.org/pub/rpm/popt/releases/popt-1.x/popt-$POPT.tar.gz" "popt-$POPT.tar.gz" "$POPT_SHA256"
fetch "https://github.com/logrotate/logrotate/releases/download/$LR/logrotate-$LR.tar.gz" "logrotate-$LR.tar.gz" "$LR_SHA256"

B="$CACHE/build"
SYS="$B/sysroot"
if [ ! -f "$SYS/lib/libpopt.a" ]; then
  rm -rf "$B/popt-$POPT" && mkdir -p "$B" && tar -xzf "$CACHE/dl/popt-$POPT.tar.gz" -C "$B"
  (cd "$B/popt-$POPT" && CC="$MUSL_GCC" ./configure --prefix="$SYS" --disable-shared --enable-static \
     --disable-nls --disable-rpath >/dev/null && make -s -j4 >/dev/null && make -s install >/dev/null)
fi
if [ ! -x "$B/logrotate-$LR/logrotate" ]; then
  rm -rf "$B/logrotate-$LR" && tar -xzf "$CACHE/dl/logrotate-$LR.tar.gz" -C "$B"
  (cd "$B/logrotate-$LR" && CC="$MUSL_GCC" CPPFLAGS="-I$SYS/include" LDFLAGS="-static -L$SYS/lib" \
     ./configure --without-acl --without-selinux \
       --with-compress-command=/bin/gzip --with-uncompress-command=/bin/gunzip \
       --with-default-mail-command=/bin/false --with-state-file-path=/var/lib/logrotate.status >/dev/null \
     && make -s -j4 >/dev/null)
fi
mkdir -p "$(dirname "$OUT")"
cp "$B/logrotate-$LR/logrotate" "$OUT"
strip "$OUT" 2>/dev/null || true
echo "logrotate: $LR -> $OUT ($(stat -c %s "$OUT") bytes)"
