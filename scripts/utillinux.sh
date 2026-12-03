#!/usr/bin/env bash
# utillinux.sh - fetch, verify and build util-linux's disk tools for Burrow
# (W42-S06): lsblk, blkid and findmnt from util-linux 2.41.6 with its own
# libblkid, libmount and libsmartcols, static for musl with the ports' cross
# toolchain (make ports), into the DEVDATA tree (<out>, mounted at /opt/dev)
# as bin/lsblk, bin/blkid and bin/findmnt. No udev, no systemd, no NLS: they
# read /sys/block, /proc/partitions, /proc/self/mountinfo and the disks'
# own superblocks, which is all the kernel gives. The download goes once
# into $DEV_CACHE (default ~/.cache/burrow-dev) and is refused unless its
# sha256 matches the pin (kernel.org's sha256sums.asc, whose signature by
# kernel.org's checksum autosigner was checked when it was pinned).
# Run after scripts/git.sh, which empties <out>/bin. Never installs anything
# outside <out> and the cache.
# Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S06), PORTING.md.
#
# Usage: scripts/utillinux.sh <out-dir>
set -euo pipefail
OUT="$(mkdir -p "${1:?usage: utillinux.sh <out-dir>}" && cd "$1" && pwd)"
CACHE="${DEV_CACHE:-$HOME/.cache/burrow-dev}"
PORTS="${PORTS_CACHE:-$HOME/.cache/burrow-ports}"
JOBS="${JOBS:-$(nproc)}"
UL_V=2.41.6
UL_SHA256=e596083744e746be7d2823b62b43f4418dd7bf56303b4dc09e6fe8112fe3d7ed
TOOLS="lsblk blkid findmnt"

CROSS="$PORTS/cross/x86_64-linux-musl-cross"
[ -x "$CROSS/bin/x86_64-linux-musl-gcc" ] || { echo "util-linux: no musl cross toolchain (make ports first)"; exit 1; }
CC="$CROSS/bin/x86_64-linux-musl-gcc"
STRIP="$CROSS/bin/x86_64-linux-musl-strip"

TAR="util-linux-$UL_V.tar.xz"
if [ ! -f "$CACHE/dl/$TAR" ]; then
  mkdir -p "$CACHE/dl"
  echo "util-linux: downloading util-linux $UL_V"
  curl -fsSL -o "$CACHE/dl/$TAR.part" "https://www.kernel.org/pub/linux/utils/util-linux/v${UL_V%.*}/$TAR"
  mv "$CACHE/dl/$TAR.part" "$CACHE/dl/$TAR"
fi
echo "$UL_SHA256  $CACHE/dl/$TAR" | sha256sum -c --quiet - || { echo "util-linux: $TAR does not match the pinned sha256"; exit 1; }
[ -d "$CACHE/src/util-linux-$UL_V" ] || { mkdir -p "$CACHE/src" && tar -xf "$CACHE/dl/$TAR" -C "$CACHE/src" --no-same-owner; }

B="$CACHE/build/util-linux"
LOG="$CACHE/build/util-linux.log"
STAMP="$CACHE/stamp/util-linux"
if [ ! -f "$STAMP" ] || [ "$0" -nt "$STAMP" ]; then
  rm -rf "$B" && mkdir -p "$B" "$CACHE/stamp"
  # every program configured (findmnt has no switch of its own: it is built
  # with the others), only $TOOLS built; libtool takes -all-static at link
  # time only: configure's own test programs are linked by plain gcc
  (cd "$B" && CC="$CC" CFLAGS="-O2" "$CACHE/src/util-linux-$UL_V/configure" \
      --host=x86_64-linux-musl --disable-shared --enable-static \
      --enable-libblkid --enable-libmount --enable-libsmartcols --enable-libuuid \
      --disable-makeinstall-chown --disable-makeinstall-setuid \
      --disable-nls --disable-asciidoc --disable-poman --disable-bash-completion \
      --without-udev --without-systemd --without-python --without-readline --without-ncurses \
      --without-tinfo --without-cryptsetup --without-econf --disable-liblastlog2 --without-selinux \
      --without-audit --without-btrfs > "$LOG" 2>&1 &&
    make -j"$JOBS" LDFLAGS=-all-static $TOOLS >> "$LOG" 2>&1) || { echo "util-linux: the build failed; the end of $LOG:"; tail -40 "$LOG"; exit 1; }
  touch "$STAMP"
fi
mkdir -p "$OUT/bin"
for t in $TOOLS; do
  cp "$B/$t" "$OUT/bin/$t"
  "$STRIP" "$OUT/bin/$t"
  file "$OUT/bin/$t" | grep -Eq 'static(ally|-pie) linked' || { echo "util-linux: $OUT/bin/$t is not static"; exit 1; }
done
echo "util-linux: $TOOLS from util-linux $UL_V (static for musl) -> $OUT/bin"
