#!/usr/bin/env bash
# exfat_interop.sh - kernel/fs/exfat against other people's exFAT (W56-S03):
#   1. the package's tests with fsck.exfat judging every volume they leave,
#      the ones cut off in the middle of a write too;
#   2. volumes mkfs.exfat made, in three cluster sizes, changed by the
#      kernel's writer (cmd/mkexfat), then judged by fsck.exfat;
#   3. Linux's driver on such a volume (tests/exfat/theirs.sh): it reads our
#      files, we read and change its own. It needs real root: sudo without a
#      password (CI), else a VM of a stock kernel (virtme-ng's vng and a
#      /boot/vmlinuz-*); without either this part says it did not run.
# Needs exfatprogs (CI installs them); skips without.
#
# Usage: tests/regression/exfat_interop.sh [build-dir]
set -euo pipefail
B="$(realpath "${1:-build}")"
GO="${GO:-go}"
PATH="$PATH:/usr/sbin:/sbin"
if ! command -v mkfs.exfat >/dev/null || ! command -v fsck.exfat >/dev/null; then
  echo "EXFAT INTEROP SKIP (install exfatprogs to run it)"
  exit 0
fi
fail() { echo "EXFAT INTEROP FAIL: $*"; exit 1; }
judge() { local out; out=$(fsck.exfat -n "$1" 2>&1) || { echo "$out"; fail "fsck.exfat rejects $2"; }; }

out=$(cd kernel && BURROW_EXFAT_REQUIRED=1 "$GO" test -count=1 -v ./fs/exfat 2>&1) || { echo "$out"; fail "the package's tests"; }
tests=$(grep -c -- '^--- PASS' <<<"$out")

mkdir -p "$B"
work="$(mktemp -d "$B/exfat-interop.XXXXXX")"
trap 'rm -rf "$work"' EXIT
(cd kernel && "$GO" build -o "$work/mkexfat" ./cmd/mkexfat)
mkexfat() { "$work/mkexfat" "$@"; }
seq 1 60000 > "$work/big.txt"
echo small > "$work/small.txt"
printf 'the end\n' > "$work/end.txt"

for cluster in 4K 32K 128K; do
  img="$work/mkfs-$cluster.img"
  truncate -s 300M "$img"
  mkfs.exfat -c "$cluster" -L CARD "$img" >/dev/null
  judge "$img" "mkfs.exfat's own volume"
  mkexfat mkdir "$img" DCIM
  mkexfat mkdir "$img" "DCIM/Été 2026"
  mkexfat put "$img" "DCIM/Été 2026/a long file name that needs four entries of its own 😀.txt" "$work/big.txt"
  mkexfat put "$img" a "$work/small.txt"
  mkexfat put "$img" b "$work/small.txt"
  mkexfat append "$img" a "$work/big.txt"      # out of its run: b lies behind it
  mkexfat put "$img" gone "$work/big.txt"
  mkexfat rm "$img" gone
  for i in $(seq 1 60); do mkexfat put "$img" "DCIM/file number $i.txt" "$work/small.txt"; done
  mkexfat mv "$img" "DCIM/file number 7.txt" "DCIM/file number 8.txt"
  mkexfat mv "$img" b "DCIM/b, under a longer name than before"
  judge "$img" "what the kernel wrote in clusters of $cluster"
  cmp <(mkexfat cat "$img" "dcim/ÉTÉ 2026/A LONG FILE NAME THAT NEEDS FOUR ENTRIES OF ITS OWN 😀.TXT") "$work/big.txt" ||
    fail "a file read by its name in capitals"
  cmp <(mkexfat cat "$img" a) <(cat "$work/small.txt" "$work/big.txt") || fail "a file grown out of its run"
  [ "$(mkexfat ls "$img" | wc -l)" -eq 62 ] || fail "62 files expected"
done

ours="$work/ours.img" # our own formatting, and a file FAT32 cannot hold
mkexfat -size 6144 -label OURS format "$ours"
mkexfat -size 4608 grow "$ours" film.mov
mkexfat append "$ours" film.mov "$work/end.txt"
judge "$ours" "a volume the kernel's code formatted"
[ "$(mkexfat tail "$ours" film.mov 8)" = "the end" ] || fail "the end of a file past 4 GiB"

img="$work/mkfs-4K.img"
linux="Linux's driver not tried: it needs sudo, or vng and a kernel in /boot"
kernel="$(find /boot -name 'vmlinuz-*' 2>/dev/null | sort | tail -n 1)"
if sudo -n true 2>/dev/null; then
  sudo -n tests/exfat/theirs.sh "$img" "$work" || fail "Linux's driver and our volume"
elif [ -n "$kernel" ] && command -v vng >/dev/null; then
  timeout 120 vng -r "$kernel" --user root --rw --disk "$img" -- \
    bash "$PWD/tests/exfat/theirs.sh" /dev/vda "$work" >"$work/vm.log" 2>&1 </dev/null || true
  [ -e "$work/theirs-done" ] || [ -e "$work/theirs-cannot" ] || { cat "$work/vm.log"; fail "Linux's driver and our volume, in a VM"; }
fi
if [ -e "$work/theirs-done" ]; then
  judge "$img" "Linux's writes"
  for f in x y; do cmp <(mkexfat cat "$img" theirs/$f) "$work/$f" || fail "a fragmented file of Linux's"; done
  cmp <(mkexfat cat "$img" "theirs/übergröße und noch viel mehr text im namen.txt") "$work/big.txt" || fail "a name of Linux's"
  [ "$(mkexfat cat "$img" THEIRS/Moved)" = small ] || fail "a file Linux moved"
  mkexfat append "$img" theirs/x "$work/big.txt"
  cmp <(mkexfat cat "$img" theirs/x) <(cat "$work/x" "$work/big.txt") || fail "Linux's file, written past what it had"
  mkexfat put "$img" "theirs/ÜBER.txt" "$work/small.txt"
  mkexfat rm "$img" theirs/y
  judge "$img" "our changes to Linux's files"
  linux="Linux's driver reads ours, we read and change its files"
elif [ -e "$work/theirs-cannot" ]; then
  linux="Linux's driver not tried: this kernel cannot mount exFAT"
fi
echo "EXFAT INTEROP PASS ($tests tests; kernel writes pass fsck.exfat on 4 volumes; $linux)"
