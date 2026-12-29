#!/usr/bin/env bash
# theirs.sh - Linux's own exFAT driver on a volume the kernel's code wrote
# (part 3 of tests/regression/exfat_interop.sh, W56-S03): mounts it, reads
# what is there, writes files of its own, fragmented ones among them, and
# leaves copies beside the image to compare. Runs as real root, on the host
# or in a VM; its last act is <work>/theirs-done.
#
# Usage: tests/exfat/theirs.sh <image or disk> <work-dir>
set -euo pipefail
disk="$1"
work="$2"
mnt="$(mktemp -d)"
opts=iocharset=utf8
[ -b "$disk" ] || opts="$opts,loop"
modprobe exfat 2>/dev/null || true
mount -t exfat -o "$opts" "$disk" "$mnt" || { touch "$work/theirs-cannot"; exit 0; }
cmp "$mnt/DCIM/Été 2026/a long file name that needs four entries of its own 😀.txt" "$work/big.txt"
cat "$work/small.txt" "$work/big.txt" | cmp "$mnt/a" - # a chain of ours
[ "$(find "$mnt" -type f | wc -l)" -eq 62 ]
mkdir "$mnt/theirs"
for _ in $(seq 1 30); do # two files growing in turns: neither is one run
  head -c 5000 "$work/big.txt" >> "$mnt/theirs/x"
  sync "$mnt/theirs/x"
  head -c 7000 "$work/big.txt" >> "$mnt/theirs/y"
  sync "$mnt/theirs/y"
done
cp "$work/big.txt" "$mnt/theirs/Übergröße und noch viel mehr Text im Namen.txt"
truncate -s 1000000 "$mnt/theirs/x" # written for 150,000 bytes
rm "$mnt/DCIM/file number 9.txt"
mv "$mnt/DCIM/file number 10.txt" "$mnt/theirs/moved"
cp "$mnt/theirs/x" "$work/x"
cp "$mnt/theirs/y" "$work/y"
umount "$mnt"
touch "$work/theirs-done"
