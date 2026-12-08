#!/usr/bin/env bash
# paxmark.sh - mark every ELF program of a directory, on an ext2 image,
# with user.pax.flags "m" (W45-S04): Burrow exempts such a program from
# W^X (kernel/proc/paxflags.go) as it does one with .note.burrow.wxneeded,
# and the file's bytes stay as they were shipped (jlink checks them).
# debugfs writes the attribute in place on the image; nothing else changes.
# Docs: docs/06-guides/SANDBOXING.md.
#
# Usage: scripts/paxmark.sh <image> <dir-in-image> <the same dir on the host>
set -euo pipefail
IMG="${1:?usage: paxmark.sh <image> <dir-in-image> <host-dir>}"
DIR="${2:?usage: paxmark.sh <image> <dir-in-image> <host-dir>}"
HOST="${3:?usage: paxmark.sh <image> <dir-in-image> <host-dir>}"
export PATH="$PATH:/usr/sbin:/sbin"
cmds=$(mktemp)
trap 'rm -f "$cmds"' EXIT
n=0
for f in "$HOST"/*; do
  [ -f "$f" ] && [ "$(head -c 4 "$f")" = "$(printf '\177ELF')" ] || continue
  echo "ea_set $DIR/$(basename "$f") user.pax.flags m" >> "$cmds"
  n=$((n + 1))
done
debugfs -w -f "$cmds" "$IMG" > /dev/null 2>&1
first=$(head -1 "$cmds" | cut -d' ' -f2)
debugfs -R "ea_list $first" "$IMG" 2>/dev/null | grep -q 'pax.flags' \
  || { echo "paxmark: debugfs set no attribute on $first in $IMG"; exit 1; }
echo "paxmark: $n programs in $DIR marked user.pax.flags=m"
