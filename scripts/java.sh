#!/usr/bin/env bash
# java.sh - the JAVADATA disk's tree (W45-S01): W44-S02's pinned Temurin
# JDK 25 for musl (make runtimes), whole, into <out>/jdk, with java.env
# beside it; the disk mounts at /opt/java (kernel/cmd/kernel/disks.go) and
# /etc/profile puts /opt/java/jdk/bin in PATH. Every ELF program in
# jdk/bin needs an exemption from W^X: each launcher starts HotSpot in its
# own process, whose code cache is writable and executable at once. Since
# W45-S04 that is user.pax.flags "m" on the disk (scripts/paxmark.sh, from
# the Makefile; kernel/proc/paxflags.go), not S01's ELF note, which changed
# the launchers' bytes and so made jlink refuse the JDK. The JDK needs
# nothing but musl. W45-S06: Maven
# (scripts/maven-repo.sh's, in $JAVA_CACHE/maven) into <out>/maven when
# it is there; /etc/profile puts /opt/java/maven/bin in PATH. W45-S07:
# AWT's X11 library (scripts/java-xawt.sh's, in $JAVA_CACHE/xawt) into
# jdk/lib when it is there; jlink leaves it out of the images it makes, as
# it is no module's file. Never writes
# outside <out>; the JDK and Maven are copied, not changed in place, and
# whole: jlink checks every file of the image against its SHA-512 sums,
# the man pages too (OpenJDK's ModulesSymLink).
# Docs: docs/04-plan/waves/WAVE-45-java.md (S01).
#
# Usage: scripts/java.sh <runtimes-root> <out>
set -euo pipefail
R="${1:?usage: java.sh <runtimes-root> <out>}"
OUT="${2:?usage: java.sh <runtimes-root> <out>}"
[ -x "$R/jdk/bin/java" ] || { echo "java: no $R/jdk (make runtimes)"; exit 1; }
rm -rf "$OUT" && mkdir -p "$OUT"
cp -a "$R/jdk" "$OUT/jdk"
XAWT="${JAVA_CACHE:-$HOME/.cache/burrow-java}/xawt/libawt_xawt.so"
if [ -f "$XAWT" ]; then
  cp "$XAWT" "$OUT/jdk/lib/"
  echo "java: AWT's X11 library from $XAWT"
fi
MAVEN="${JAVA_CACHE:-$HOME/.cache/burrow-java}/maven"
if [ -x "$MAVEN/bin/mvn" ]; then
  cp -a "$MAVEN" "$OUT/maven"
  echo "java: Maven from $MAVEN"
fi
cat > "$OUT/java.env" <<'EOF'
# java.env - the JAVADATA disk's environment (W45-S01), one KEY=VALUE per
# line; the kernel adds it to every program the console runs when the disk
# mounts at /opt/java (kernel/cmd/kernel/disks.go), and /etc/profile reads
# it at login. No PATH (as net.env): /etc/profile adds /opt/java/jdk/bin.
# W45-S08: dwm does not reparent windows; without this AWT waits for frame
# extents that never come and its windows stay grey.
JAVA_HOME=/opt/java/jdk
_JAVA_AWT_WM_NONREPARENTING=1
EOF
# The launcher is make's target: newer than its inputs, or the disk is not
# made again (cp -a keeps the release's dates).
touch "$OUT/jdk/bin/java"
du -sh "$OUT"
