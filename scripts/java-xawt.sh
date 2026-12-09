#!/usr/bin/env bash
# java-xawt.sh - AWT's X11 library for the musl JDK (W45-S07). Temurin's
# Alpine JDK ships only libawt_headless.so; this builds libawt_xawt.so from
# the same release's sources (the jdk-sources tarball scripts/jtreg.sh pins)
# as the JDK's own make/modules/java.desktop/lib/AwtLibraries.gmk does:
# unix/native/libawt_xawt and the common awt, java2d and font sources but
# medialib and debug, -DXAWT -DXAWT_HACK. Its JNI headers come from
# `javac -h` over java.desktop's classes with native code, compiled against
# the JDK's own java.desktop (--patch-module), so they match the classes
# the JDK runs. W30's cross GCC compiles it against the GTK disk's X
# headers and libraries (scripts/gtk.sh's stage: X11, Xext, Xi, Xrender,
# Xtst; make gtk) and CUPS's headers (pinned; libcups is dlopened at run
# time, as on Linux); rpath $ORIGIN, $ORIGIN/server and /opt/gtk/lib, where
# Burrow's GTK disk mounts. Temurin's Alpine libawt.so is headless-only
# (-DHEADLESS), where the clip rectangles RegionToYXBandedRectangles fills
# are four ints, not X's XRectangle: user/java/xawt-region.c converts them,
# and every source calls it instead. The result goes to $JAVA_CACHE/xawt, which
# scripts/java.sh copies into the JAVADATA disk's jdk/lib.
# Never writes outside $JAVA_CACHE. Docs: docs/04-plan/waves/WAVE-45-java.md (S07).
#
# Usage: scripts/java-xawt.sh <runtimes-root>
set -euo pipefail
R="${1:?usage: java-xawt.sh <runtimes-root>}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
J="$(cd "$R/jdk" && pwd)"
CACHE="${JAVA_CACHE:-$HOME/.cache/burrow-java}"
GCCC="${GCC_CACHE:-$HOME/.cache/burrow-gcc}"
GSTAGE="${GTK_CACHE:-$HOME/.cache/burrow-gtk}/gtk-stage/opt/gtk"
T="$GCCC/build/cross/bin/x86_64-linux-musl"
REL=25.0.5.1_2 TAG=jdk-25.0.5.1+2 # scripts/runtimes.sh's JDK, scripts/jtreg.sh's sources
SRC="OpenJDK25U-jdk-sources_$REL.tar.gz"
SRC_SHA256=3fb4af3a690f6c0f47462f3f813a8f09dc4a237f0c6ab462a764f15bc15313a7
CUPS=2.4.16
CUPS_SHA256=0339587204b4f9428dd0592eb301dec0bf9ea6ea8dce5d9690d56be585aba92d
B="$CACHE/xawt-build" OUTD="$CACHE/xawt"
[ -x "$J/bin/javac" ] || { echo "java-xawt: no $J (make runtimes)"; exit 1; }
[ -x "$T-gcc" ] || { echo "java-xawt: no cross GCC in $GCCC (make gcc)"; exit 1; }
[ -f "$GSTAGE/lib/libXtst.so" ] || { echo "java-xawt: no X libraries in $GSTAGE (make gtk)"; exit 1; }
mkdir -p "$CACHE/dl"

fetch() { # <file> <url> <sha256>: download once, check every time
  local f="$CACHE/dl/$1"
  [ -f "$f" ] || { echo "java-xawt: downloading $1"; curl -fsSL -o "$f.part" "$2" && mv "$f.part" "$f"; }
  echo "$3  $f" | sha256sum -c --quiet - || { echo "java-xawt: $f does not match the pinned hash"; exit 1; }
}
fetch "$SRC" "https://github.com/adoptium/temurin25-binaries/releases/download/${TAG/+/%2B}/$SRC" "$SRC_SHA256"
fetch "cups-$CUPS-source.tar.gz" \
  "https://github.com/OpenPrinting/cups/releases/download/v$CUPS/cups-$CUPS-source.tar.gz" "$CUPS_SHA256"

rm -rf "$B" && mkdir -p "$B/src" "$B/cups" "$B/hdr" "$B/cls" "$B/obj"
tar -C "$B/src" -xzf "$CACHE/dl/$SRC" --strip-components=2 --wildcards \
  "$TAG-src/src/java.desktop/*" "$TAG-src/src/java.base/*/native/libjava/*" \
  "$TAG-src/src/hotspot/share/include/*" "$TAG-src/src/hotspot/os/posix/include/*"
tar -C "$B/cups" -xzf "$CACHE/dl/cups-$CUPS-source.tar.gz" --strip-components=1 --wildcards "cups-$CUPS/cups/*.h"

# JNI headers: every java.desktop class with a native method or an @Native constant.
D="$B/src/java.desktop"
(cd "$D" && grep -rlE '^\s*(public|private|protected|static|final|synchronized|\s)*native\s|@Native' \
  share/classes unix/classes --include='*.java') > "$B/native-classes.txt"
(cd "$D" && "$J/bin/javac" -nowarn --patch-module java.desktop=share/classes:unix/classes -implicit:none \
  -proc:none -h "$B/hdr" -d "$B/cls" @"$B/native-classes.txt")
echo "java-xawt: $(ls "$B/hdr" | wc -l) JNI headers"

SRCDIRS="$D/unix/native/libawt_xawt $D/unix/native/common/awt $D/unix/native/common/java2d \
$D/unix/native/common/font $D/share/native/common/awt $D/share/native/common/java2d $D/share/native/common/font"
skip='/(medialib|debug)(/|$)'
INC=()
for d in $(find $SRCDIRS -type d | grep -vE "$skip"); do INC+=("-I$d"); done
for h in common/awt/utility common/awt/debug common/awt/systemscale common/font common/java2d/opengl \
    common/java2d/x11 libawt/awt/image libawt/awt/image/cvutils libawt/java2d libawt/java2d/loops \
    libawt/java2d/pipe libawt_xawt/awt include libpipewire/include; do
  for side in share unix; do [ -d "$D/$side/native/$h" ] && INC+=("-I$D/$side/native/$h"); done
done
INC+=("-I$J/include" "-I$J/include/linux" "-I$B/src/java.base/share/native/libjava"
  "-I$B/src/java.base/unix/native/libjava" "-I$B/src/hotspot/share/include"
  "-I$B/src/hotspot/os/posix/include" "-I$B/hdr" "-I$B/cups" "-I$GSTAGE/include")
DEFS=(-D_GNU_SOURCE -D_REENTRANT -D_LARGEFILE64_SOURCE -DLINUX '-DARCH="amd64"' -Damd64 -D_LP64=1
  -D_LITTLE_ENDIAN -DMUSL_LIBC -DNDEBUG -DXAWT -DXAWT_HACK
  -DRegionToYXBandedRectangles=xawt_RegionToYXBandedRectangles)
n=0
for f in $(find $SRCDIRS -name '*.c' | grep -vE "$skip"); do
  "$T-gcc" -O1 -fPIC -fno-strict-aliasing -w "${DEFS[@]}" "${INC[@]}" -c "$f" -o "$B/obj/$(basename "${f%.c}").o"
  n=$((n + 1))
done
"$T-gcc" -O2 -fPIC -Wall -Werror -I"$J/include" -I"$J/include/linux" -I"$GSTAGE/include" \
  -c "$HERE/user/java/xawt-region.c" -o "$B/obj/xawt-region.o"
mkdir -p "$OUTD"
"$T-gcc" -shared -o "$OUTD/libawt_xawt.so.part" "$B"/obj/*.o -Wl,--no-undefined -Wl,-z,noexecstack \
  -L"$J/lib" -L"$J/lib/server" -L"$GSTAGE/lib" -Wl,-rpath-link,"$GSTAGE/lib" -Wl,-rpath-link,"$J/lib" \
  -Wl,-rpath-link,"$J/lib/server" '-Wl,-rpath,$ORIGIN:$ORIGIN/server:/opt/gtk/lib' \
  -lawt -ljava -ljvm -lX11 -lXext -lXi -lXrender -lXtst -lm -lpthread -ldl
"$T-strip" --strip-unneeded "$OUTD/libawt_xawt.so.part"
mv "$OUTD/libawt_xawt.so.part" "$OUTD/libawt_xawt.so"
rm -rf "$B"
echo "java-xawt: $n sources into $OUTD/libawt_xawt.so ($(stat -c %s "$OUTD/libawt_xawt.so") bytes)"
