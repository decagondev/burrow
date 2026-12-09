#!/usr/bin/env bash
# javamin.sh - the JAVAMIN disk's tree for the M44 demo (W44-S06): S02's
# pinned Temurin JDK 25 for musl (make runtimes) trimmed by its own jlink
# to java.base (--strip-debug, no man pages or headers, zip-6) with its
# class-data-sharing archives (HotSpot maps them at a fixed address and
# says "sharing"), about 69 MB, into <out>/jdk, with java.env beside it. bin/java gets Burrow's
# .note.burrow.wxneeded (kernel/proc/wx.go): HotSpot's code cache is
# writable and executable at once, as V8's is. The JDK needs nothing but
# musl (libc.musl-x86_64.so.1 is musl's loader by name). Never writes
# outside <out>. Porting Java is W45; this only proves the ground.
# Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S06).
#
# Usage: scripts/javamin.sh <runtimes-root> <out> <objcopy>
set -euo pipefail
R="${1:?usage: javamin.sh <runtimes-root> <out> <objcopy>}"
OUT="${2:?usage: javamin.sh <runtimes-root> <out> <objcopy>}"
OBJCOPY="${3:?usage: javamin.sh <runtimes-root> <out> <objcopy>}"
[ -x "$R/jdk/bin/jlink" ] || { echo "javamin: no $R/jdk (make runtimes)"; exit 1; }
rm -rf "$OUT" && mkdir -p "$OUT"
"$R/jdk/bin/jlink" --add-modules java.base --strip-debug --no-man-pages --no-header-files \
  --compress=zip-6 --generate-cds-archive --output "$OUT/jdk" 2>&1 | { grep -v "resolve_indy for class" || true; }
printf 'Burrow\0\0' > "$OUT/wxnote"
"$OBJCOPY" --add-section .note.burrow.wxneeded="$OUT/wxnote" \
  --set-section-flags .note.burrow.wxneeded=noload,readonly "$OUT/jdk/bin/java"
rm "$OUT/wxnote"
cat > "$OUT/java.env" <<'EOF'
# java.env - the JAVAMIN disk's environment (W44-S06), one KEY=VALUE per
# line; the kernel adds it to every program the console runs when the disk
# mounts at /opt/java (kernel/cmd/kernel/disks.go). No PATH (as net.env).
JAVA_HOME=/opt/java/jdk
EOF
du -sh "$OUT"
