#!/usr/bin/env bash
# maven-repo.sh - Maven and the repository W45's demo needs (S06): Maven
# 3.9.16 downloaded once into $JAVA_CACHE/dl and checked against its pinned
# sha512, unpacked into $JAVA_CACHE/maven; then the demo (tests/java/demo,
# every plugin and dependency pinned in its pom.xml) built and tested once
# on the host with W44's Temurin JDK 25 for musl (make runtimes) into a
# fresh local repository, $JAVA_CACHE/m2, which Maven fills from Maven
# Central checking each file's sha1. Maven's own bookkeeping files are
# dropped, and every file left must match tests/java/m2.sha256 (written
# when it does not exist yet: the pin). tests/smoke/java-maven.sh serves
# the repository to Burrow as its only remote. Never writes outside
# $JAVA_CACHE and a temporary copy of the demo.
# Docs: docs/04-plan/waves/WAVE-45-java.md (S06).
#
# Usage: scripts/maven-repo.sh <runtimes-root>
set -euo pipefail
R="${1:?usage: maven-repo.sh <runtimes-root>}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="${JAVA_CACHE:-$HOME/.cache/burrow-java}"
MVN=3.9.16
MVN_SHA512=831a8591fe20c8243b1dbe7d71e3244f31d1665b0804b2e825e38cbbe5ce0cafb8338851f90780735568773e0a6cd07bbec107cda0b896b008b861075358b6f6
PIN="$HERE/tests/java/m2.sha256"
[ -x "$R/jdk/bin/java" ] || { echo "maven-repo: no $R/jdk (make runtimes)"; exit 1; }
R="$(cd "$R" && pwd -P)"
mkdir -p "$CACHE/dl"

tar="apache-maven-$MVN-bin.tar.gz"
if [ ! -f "$CACHE/dl/$tar" ]; then
  echo "maven-repo: downloading $tar"
  curl -fsSL -o "$CACHE/dl/$tar.part" "https://archive.apache.org/dist/maven/maven-3/$MVN/binaries/$tar"
  mv "$CACHE/dl/$tar.part" "$CACHE/dl/$tar"
fi
echo "$MVN_SHA512  $CACHE/dl/$tar" | sha512sum -c --quiet - || { echo "maven-repo: $tar does not match the pinned hash"; exit 1; }
if [ ! -x "$CACHE/maven/bin/mvn" ]; then
  rm -rf "$CACHE/maven" "$CACHE/apache-maven-$MVN"
  tar -C "$CACHE" -xzf "$CACHE/dl/$tar" && mv "$CACHE/apache-maven-$MVN" "$CACHE/maven"
fi

if [ ! -d "$CACHE/m2" ]; then
  work="$(mktemp -d /tmp/burrow-maven-demo.XXXXXX)"
  trap 'rm -rf "$work"' EXIT
  cp -R "$HERE/tests/java/demo/." "$work/"
  rm -rf "$CACHE/m2.part"
  (cd "$work" && JAVA_HOME="$R/jdk" "$CACHE/maven/bin/mvn" -B -q -Dmaven.repo.local="$CACHE/m2.part" clean install) \
    || { echo "maven-repo: the demo failed to build on the host"; exit 1; }
  find "$CACHE/m2.part" \( -name '_remote.repositories' -o -name '*.lastUpdated' -o -name 'resolver-status.properties' \) -delete
  rm -rf "$CACHE/m2.part/burrow"   # the demo itself: Burrow builds its own
  mv "$CACHE/m2.part" "$CACHE/m2"
fi
sums="$(cd "$CACHE/m2" && find . -type f | LC_ALL=C sort | xargs sha256sum)"
if [ ! -f "$PIN" ]; then
  echo "$sums" > "$PIN"
  echo "maven-repo: pinned $(wc -l < "$PIN") files in $PIN"
elif [ "$sums" != "$(cat "$PIN")" ]; then
  diff <(echo "$sums") "$PIN" | head -20
  echo "maven-repo: $CACHE/m2 differs from $PIN"; exit 1
fi
echo "maven-repo: $(echo "$sums" | wc -l) files, $(du -sh "$CACHE/m2" | cut -f1)"
