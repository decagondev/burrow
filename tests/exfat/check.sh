#!/usr/bin/env bash
# check.sh - the cards of make exfat-smoke after the boot (W56-S03): what
# Burrow wrote, read on the host, and fsck.exfat's word on every volume
# where it is installed: clean, and unmounted cleanly.
#
# Usage: tests/exfat/check.sh <mkexfat> <prefix>
set -euo pipefail
mk="$1"
PATH="$PATH:/usr/sbin:/sbin"
fail() { echo "EXFAT DISK FAIL: $*"; exit 1; }
[ "$("$mk" tail "${2}1.img" film.mov 17)" = "$(printf 'the end\nand more')" ] || fail "the end of the film"
[ "$("$mk" cat "${2}1.img" moved)" = 4 ] || fail "the renamed file"
[ "$("$mk" ls "${2}1.img" | wc -l)" -eq 11 ] || { "$mk" ls "${2}1.img"; fail "11 files expected on the first card"; }
[ "$("$mk" cat "${2}2.img" "dcim/été 2026/notes, 日本 😀.txt")" = "in the summer" ] || fail "the copied folder"
judged="no fsck.exfat here"
if command -v fsck.exfat >/dev/null; then
  for n in 1 2 3; do
    out=$(fsck.exfat -n "${2}$n.img" 2>&1) || { echo "$out"; fail "fsck.exfat rejects card $n"; }
    grep -q "clean" <<<"$out" || { echo "$out"; fail "card $n is not clean"; }
  done
  judged="fsck.exfat: clean"
fi
echo "EXFAT DISK PASS ($judged)"
