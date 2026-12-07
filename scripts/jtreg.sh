#!/usr/bin/env bash
# jtreg.sh - OpenJDK's tests for the JDK W45 runs (S01): Adoptium's test
# image for the same Temurin release (the tests' native libraries, built for
# Alpine's musl), the JDK's sources at the same tag (only test/ is kept) and
# jtreg built from its pinned tag with the host's JDK (its build fetches its
# own jars, pinned by sha1 in make/build-support/version-numbers; the
# host's unzip may be missing, so scripts/unzip.py stands in). Everything is
# downloaded once into $JAVA_CACHE/dl and checked against the pinned sha256,
# then laid out in $JAVA_CACHE/suite/{jtreg,test,image,lib}, which <out>
# links to; tests/java/run-jtreg.sh runs from it on the host and on Burrow.
# lib holds W30's musl libstdc++.so.6 and libgcc_s.so.1 (make gcc): many
# of the test image's natives are C++ and Alpine's loader finds its own.
# The image's native programs (sigtest, FPRegs, ...: launchers that start a
# JVM inside themselves) get Burrow's .note.burrow.wxneeded as the JDK's own
# launchers do (scripts/java.sh; kernel/proc/wx.go): HotSpot's code cache is
# writable and executable at once.
# Never writes outside $JAVA_CACHE and <out>.
# Docs: docs/04-plan/waves/WAVE-45-java.md (S01).
#
# Usage: scripts/jtreg.sh <out-link>
set -euo pipefail
OUT="${1:?usage: jtreg.sh <out-link>}"
HERE="$(cd "$(dirname "$0")" && pwd)"
CACHE="${JAVA_CACHE:-$HOME/.cache/burrow-java}"
REL=25.0.5.1_2          # scripts/runtimes.sh's JDK
TAG=jdk-25.0.5.1+2
IMG_SHA256=594be7d6a496d1c9de0c6ccee17f9a5df3683f3609b3284c416cc8590cc540cb
SRC_SHA256=3fb4af3a690f6c0f47462f3f813a8f09dc4a237f0c6ab462a764f15bc15313a7
JTREG=8.3+1
JTREG_SHA256=f54c1772da0123c3a494ece93063fa7067b8a9f5d124db0aff7d13c846362828
SUITE="$CACHE/suite"
mkdir -p "$CACHE/dl" "$SUITE"

# fetch <file> <url> <sha256>: download once, check every time.
fetch() {
  local f="$CACHE/dl/$1"
  if [ ! -f "$f" ]; then
    echo "jtreg: downloading $1"
    curl -fsSL -o "$f.part" "$2"
    mv "$f.part" "$f"
  fi
  echo "$3  $f" | sha256sum -c --quiet - || { echo "jtreg: $f does not match the pinned hash"; exit 1; }
}

B="https://github.com/adoptium/temurin25-binaries/releases/download/${TAG/+/%2B}"
img="OpenJDK25U-testimage_x64_alpine-linux_hotspot_$REL.tar.gz"
src="OpenJDK25U-jdk-sources_$REL.tar.gz"
jt="jtreg-$JTREG.tar.gz"
fetch "$img" "$B/$img" "$IMG_SHA256"
fetch "$src" "$B/$src" "$SRC_SHA256"
fetch "$jt" "https://github.com/openjdk/jtreg/archive/refs/tags/jtreg-$JTREG.tar.gz" "$JTREG_SHA256"

if [ ! -d "$SUITE/image" ]; then
  rm -rf "$SUITE/image.part" && mkdir -p "$SUITE/image.part"
  tar -C "$SUITE/image.part" -xzf "$CACHE/dl/$img" --strip-components=1
  rm -rf "$SUITE/image.part/jdk/demos"
  mv "$SUITE/image.part" "$SUITE/image"
fi
if [ ! -d "$SUITE/test" ]; then
  rm -rf "$SUITE/test.part" && mkdir -p "$SUITE/test.part"
  tar -C "$SUITE/test.part" -xzf "$CACHE/dl/$src" --strip-components=2 --wildcards "$TAG-src/test/*"
  # Only the jdk and hotspot suites and what they name (setup_aot: the AOT tests).
  (cd "$SUITE/test.part" && rm -rf docs failure_handler jaxp langtools make micro jtreg_test_thread_factory)
  mv "$SUITE/test.part" "$SUITE/test"
fi
if [ ! -f "$SUITE/jtreg/lib/jtreg.jar" ]; then
  hostjdk="${JTREG_BUILD_JDK:-$(dirname "$(dirname "$(readlink -f "$(command -v javac)")")")}"
  b="$CACHE/jtreg-build" && log="$CACHE/jtreg-build.log"
  rm -rf "$b" && mkdir -p "$b" && tar -C "$b" -xzf "$CACHE/dl/$jt" --strip-components=1
  # The build's last step zips the image; the image itself is all we need.
  (cd "$b" && UNZIP_CMD="$HERE/unzip.py" bash make/build.sh --jdk "$hostjdk" > "$log" 2>&1) || true
  [ -f "$b/build/images/jtreg/lib/jtreg.jar" ] || { echo "jtreg: build failed; see $log"; exit 1; }
  rm -rf "$SUITE/jtreg" && cp -a "$b/build/images/jtreg" "$SUITE/jtreg" && rm -rf "$b"
fi
GCC_ROOT="${GCC_ROOT:-$HOME/.cache/burrow-gcc/root}"
[ -f "$GCC_ROOT/lib64/libstdc++.so.6" ] || { echo "jtreg: no musl libstdc++ in $GCC_ROOT (make gcc)"; exit 1; }
mkdir -p "$SUITE/lib"
cp -L "$GCC_ROOT/lib64/libstdc++.so.6" "$GCC_ROOT/lib64/libgcc_s.so.1" "$SUITE/lib/"
OBJCOPY="${OBJCOPY:-objcopy}"
printf 'Burrow\0\0' > "$CACHE/wxnote"
find "$SUITE/image" -type f ! -name '*.so' ! -name '*.jar' | while read -r f; do
  [ "$(head -c 4 "$f")" = "$(printf '\177ELF')" ] || continue
  readelf -W -S "$f" | grep -q burrow.wxneeded && continue
  "$OBJCOPY" --add-section .note.burrow.wxneeded="$CACHE/wxnote" \
    --set-section-flags .note.burrow.wxneeded=noload,readonly "$f"
done
rm -f "$CACHE/wxnote"
ln -sfn "$SUITE" "$OUT"
du -sh "$SUITE/image" "$SUITE/test" "$SUITE/jtreg"
