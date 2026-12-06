#!/usr/bin/env bash
# java.sh - the JAVADATA disk's tree (W45-S01): W44-S02's pinned Temurin
# JDK 25 for musl (make runtimes), whole, into <out>/jdk, with java.env
# beside it; the disk mounts at /opt/java (kernel/cmd/kernel/disks.go) and
# /etc/profile puts /opt/java/jdk/bin in PATH. Every ELF program in
# jdk/bin gets Burrow's .note.burrow.wxneeded (kernel/proc/wx.go): each
# launcher starts HotSpot in its own process, whose code cache is writable
# and executable at once. The JDK needs nothing but musl. Never writes
# outside <out>; the JDK is copied, not changed in place.
# Docs: docs/04-plan/waves/WAVE-45-java.md (S01).
#
# Usage: scripts/java.sh <runtimes-root> <out> <objcopy>
set -euo pipefail
R="${1:?usage: java.sh <runtimes-root> <out> <objcopy>}"
OUT="${2:?usage: java.sh <runtimes-root> <out> <objcopy>}"
OBJCOPY="${3:?usage: java.sh <runtimes-root> <out> <objcopy>}"
[ -x "$R/jdk/bin/java" ] || { echo "java: no $R/jdk (make runtimes)"; exit 1; }
rm -rf "$OUT" && mkdir -p "$OUT"
cp -a "$R/jdk" "$OUT/jdk"
rm -rf "$OUT/jdk/man"
printf 'Burrow\0\0' > "$OUT/wxnote"
n=0
for f in "$OUT"/jdk/bin/*; do
  [ "$(head -c 4 "$f")" = "$(printf '\177ELF')" ] || continue
  "$OBJCOPY" --add-section .note.burrow.wxneeded="$OUT/wxnote" \
    --set-section-flags .note.burrow.wxneeded=noload,readonly "$f"
  n=$((n + 1))
done
rm "$OUT/wxnote"
echo "java: $n programs marked wxneeded"
cat > "$OUT/java.env" <<'EOF'
# java.env - the JAVADATA disk's environment (W45-S01), one KEY=VALUE per
# line; the kernel adds it to every program the console runs when the disk
# mounts at /opt/java (kernel/cmd/kernel/disks.go), and /etc/profile reads
# it at login. No PATH (as net.env): /etc/profile adds /opt/java/jdk/bin.
JAVA_HOME=/opt/java/jdk
EOF
du -sh "$OUT"
