#!/usr/bin/env bash
# disks.sh - the disks of make ext4-smoke (W57-S01), made by mke2fs -d without
# root: <prefix>1.img is ext4 as Debian makes it, on a partition of a disk,
# <prefix>2.img is ext3, and <prefix>3.img an ext4 volume whose journal has the
# newest hello.txt (W57-S02). "check" fails if a byte of them has changed: Burrow
# only reads ext4.
#
# Usage: tests/ext4/disks.sh make|check <prefix>
set -euo pipefail
prefix="$2"
PATH="$PATH:/usr/sbin:/sbin"
if [ "$1" = check ]; then
  sha256sum -c --quiet "$prefix.sums" || { echo "EXT4 FAIL: Burrow wrote to a disk it may only read"; exit 1; }
  rm -f "$prefix"[123].img "$prefix.sums"
  echo "EXT4 DISKS UNCHANGED"
  exit 0
fi
tree="$(mktemp -d)"
trap 'rm -rf "$tree"' EXIT
mkdir -p "$tree/etc" "$tree/many" "$tree/deep/er"
echo "made by mke2fs, read by Burrow" > "$tree/hello.txt"
ln -s ../../hello.txt "$tree/deep/er/link"
seq 1 200000 > "$tree/numbers"
for i in $(seq 1 700); do echo "$i" > "$tree/many/file number $i"; done
for i in $(seq 0 599); do # a block, a hole, a block: a tree of extents
  printf '%-4096d' "$i" | dd of="$tree/pieces" bs=4096 seek=$((2 * i)) conv=notrunc status=none
done
volume() { # <image> <label> <options>
  rm -f "$1"
  mke2fs -q -F -L "$2" -E root_owner=0:0 -d "$tree" "${@:3}" "$1" 48M
}
volume "$prefix.vol" LINUXDISK -t ext4 -b 4096 -O metadata_csum,64bit,orphan_file
truncate -s 50M "$prefix"1.img
printf 'label: dos\nstart=2048, type=83\n' | sfdisk -q "$prefix"1.img >/dev/null
dd if="$prefix.vol" of="$prefix"1.img bs=1M seek=1 conv=notrunc status=none
rm -f "$prefix.vol"
volume "$prefix"2.img OLDDISK -t ext3
volume "$prefix"3.img CUTOFF -t ext4
block="$(debugfs -R 'blocks /hello.txt' "$prefix"3.img 2>/dev/null | tr -d ' ')"
head -c 4096 < <(echo "kept in the journal alone     "; head -c 4096 /dev/zero) > "$tree/newest"
printf 'jo -c\njw -b %s %s\njc\nq\n' "$block" "$tree/newest" | debugfs -w "$prefix"3.img >/dev/null 2>&1
sha256sum "$prefix"[123].img > "$prefix.sums"
